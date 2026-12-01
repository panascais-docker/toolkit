package toolkit

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/crane"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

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
