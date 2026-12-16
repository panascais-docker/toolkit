package toolkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/crane"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

func TestMirrorProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var output strings.Builder
		const destination = "quay.io/example/image:24"

		err := trackMirror(t.Context(), &output, destination, func(context.Context) error {
			time.Sleep(125 * time.Second)

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		for _, message := range []string{"starting mirror", "still mirroring after 1m0s", "still mirroring after 2m0s", "mirror finished after 2m5s"} {
			if !strings.Contains(output.String(), destination+": "+message) {
				t.Errorf("missing %q in %q", message, output.String())
			}
		}
	})
}

func TestMirrorDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var output strings.Builder
		start := time.Now()
		err := trackMirror(t.Context(), &output, "example/image:24", func(ctx context.Context) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Hour):
				return nil
			}
		})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 30*time.Minute || !strings.Contains(output.String(), "example/image:24: mirror failed") {
			t.Fatalf("mirror returned %v after %s with output %q", err, time.Since(start), output.String())
		}
	})
}

func TestMirrorBackoffCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		start := time.Now()
		err := retryCopy(ctx, "example/image:24", func() error {
			return &transport.Error{StatusCode: http.StatusServiceUnavailable}
		})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
			t.Fatalf("retry returned %v after %s", err, time.Since(start))
		}
	})
}

func TestRetryCopy(t *testing.T) {
	stream := errors.New("stream error: stream ID 77; PROTOCOL_ERROR; received from peer")
	upload := &url.Error{Op: "Patch", URL: "https://quay.io/v2/example/image/blobs/uploads/id?token=private", Err: stream}
	dockerUpload := &url.Error{
		Op:  "Patch",
		URL: "https://index.docker.io/v2/example/image/blobs/uploads/id",
		Err: errors.New("stream error: stream ID 3; PROTOCOL_ERROR; received from peer"),
	}

	for _, testCase := range []struct {
		name     string
		failure  error
		attempts int
		recovers bool
	}{
		{"wrapped upload recovers", fmt.Errorf("upload: %w", upload), 2, true},
		{"docker hub upload recovers", dockerUpload, 2, true},
		{"upload exhausts retries", upload, retries + 1, false},
		{"other method", &url.Error{Op: "Get", URL: upload.URL, Err: stream}, 1, false},
		{"other protocol error", &url.Error{Op: "Patch", Err: errors.New("PROTOCOL_ERROR")}, 1, false},
		{"quota", &transport.Error{StatusCode: http.StatusTooManyRequests, Errors: []transport.Diagnostic{{Message: "You have reached your pull rate limit"}}}, 1, false},
		{"unauthorized", &transport.Error{StatusCode: http.StatusUnauthorized}, 1, false},
		{"forbidden", &transport.Error{StatusCode: http.StatusForbidden, Errors: []transport.Diagnostic{{Message: "connection reset"}}}, 1, false},
		{"server error recovers", &transport.Error{StatusCode: http.StatusServiceUnavailable}, 2, true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const destination = "quay.io/example/image:24"
				attempts := 0
				err := retryCopy(t.Context(), destination, func() error {
					attempts++
					if testCase.recovers && attempts > 1 {
						return nil
					}

					return testCase.failure
				})
				if attempts != testCase.attempts || (err == nil) != testCase.recovers {
					t.Fatalf("got %d attempts, error %v", attempts, err)
				}
				if err != nil && (!strings.Contains(err.Error(), destination) || strings.Contains(err.Error(), "private")) {
					t.Errorf("unexpected copy diagnostic: %v", err)
				}
			})
		})
	}
}

func TestIndexArguments(t *testing.T) {
	ghcr := Registry{Host: "ghcr.io", Image: "ghcr.io/panascais-docker/node/node"}
	publication := Publication{Fingerprint: "sha256:f", Names: []string{"24", "24-alpine"}, Manifests: []string{"sha256:a", "sha256:b"}}
	expected := []string{
		"buildx", "imagetools", "create", "--annotation", "index:net.panascais.docker.node.fingerprint=sha256:f",
		"--tag", "ghcr.io/panascais-docker/node/node:24", "--tag", "ghcr.io/panascais-docker/node/node:24-alpine",
		"ghcr.io/panascais-docker/node/node@sha256:a", "ghcr.io/panascais-docker/node/node@sha256:b",
	}

	if actual := indexArguments(ghcr, "net.panascais.docker.node.fingerprint", publication); !slices.Equal(actual, expected) {
		t.Errorf("indexArguments = %q, expected %q", actual, expected)
	}
}

func TestMirror(t *testing.T) {
	var tagPushes, targetReads atomic.Int32

	credentials := &authn.Basic{Username: "mirror", Password: "token"}
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("MIRROR_REGISTRY_USERNAME", credentials.Username)
	t.Setenv("MIRROR_REGISTRY_TOKEN", credentials.Password)

	handler := registry.New(registry.Logger(log.New(io.Discard, "", 0)))
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if username, password, found := request.BasicAuth(); !found || username != credentials.Username || password != credentials.Password {
			writer.Header().Set("WWW-Authenticate", `Basic realm="registry"`)
			writer.WriteHeader(http.StatusUnauthorized)

			return
		}

		if request.Method == http.MethodGet && strings.HasPrefix(request.URL.Path, "/v2/target/") {
			targetReads.Add(1)
		}

		reference, found := strings.CutPrefix(request.URL.Path, "/v2/target/manifests/")
		if found && request.Method == http.MethodPut && !strings.HasPrefix(reference, "sha256:") {
			tagPushes.Add(1)
		}

		handler.ServeHTTP(writer, request)
	}))
	t.Cleanup(server.Close)

	host := strings.TrimPrefix(server.URL, "http://")
	source := Registry{Host: host, Image: host + "/source", Secrets: "MIRROR", Parallelism: 4}
	target := Registry{Host: host, Image: host + "/target", Secrets: "MIRROR", Parallelism: 1}

	index, err := random.Index(64, 1, 2)
	if err != nil {
		t.Fatal(err)
	}

	for _, tag := range []string{"24", "24-alpine"} {
		reference, err := name.ParseReference(source.Image + ":" + tag)
		if err != nil {
			t.Fatal(err)
		}

		if err := remote.WriteIndex(reference, index, remote.WithAuth(credentials)); err != nil {
			t.Fatal(err)
		}
	}

	expected, err := index.Digest()
	if err != nil {
		t.Fatal(err)
	}

	publications := []Publication{{Names: []string{"24", "24-alpine", "missing"}}}
	for _, step := range []string{"copies every tag", "skips current tags"} {
		if err := Mirror(t.Context(), source, []Registry{target}, publications); err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		if pushes := tagPushes.Load(); pushes != 2 {
			t.Errorf("%s: %d tag pushes, expected 2", step, pushes)
		}
	}

	for _, tag := range []string{"24", "24-alpine"} {
		if digest, err := crane.Digest(target.Image+":"+tag, crane.WithAuth(credentials)); err != nil || digest != expected.String() {
			t.Errorf("%s:%s = %s, %v, expected %s", target.Image, tag, digest, err, expected)
		}
	}

	if reads := targetReads.Load(); reads != 0 {
		t.Errorf("%d manifest reads from the target, expected none", reads)
	}
}
