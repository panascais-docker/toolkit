package toolkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/go-containerregistry/pkg/crane"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

const (
	mirrorTimeout = 30 * time.Minute
)

var uploadStreamPattern = regexp.MustCompile(`^stream error: stream ID [0-9]+; PROTOCOL_ERROR; received from peer$`)

type (
	Publication struct {
		Fingerprint string
		Names       []string
		Manifests   []string
	}
)

func Publish(ctx context.Context, registry Registry, annotation string, publications []Publication, force bool) error {
	slots := make(chan struct{}, registry.Parallelism)
	errs := make([]error, len(publications))

	var group sync.WaitGroup
	for index, publication := range publications {
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			if !force && published(ctx, registry, annotation, publication) {
				_, _ = fmt.Fprintf(os.Stderr, "%s:%s is already published\n", registry.Image, publication.Names[0])

				return
			}

			errs[index] = Retry(func() *exec.Cmd {
				return commandContext(ctx, "docker", indexArguments(registry, annotation, publication)...)
			})
		})
	}
	group.Wait()

	return errors.Join(errs...)
}

func published(ctx context.Context, registry Registry, annotation string, publication Publication) bool {
	fingerprint, err := PublishedFingerprint(ctx, registry, publication.Names[0], annotation)
	if err != nil || fingerprint != publication.Fingerprint {
		return false
	}

	options := CraneOptions(ctx, registry)

	expected, err := crane.Digest(registry.Image+":"+publication.Names[0], options...)
	if err != nil {
		return false
	}

	for _, name := range publication.Names[1:] {
		if digest, err := crane.Digest(registry.Image+":"+name, options...); err != nil || digest != expected {
			return false
		}
	}

	return true
}

func indexArguments(registry Registry, annotation string, publication Publication) []string {
	arguments := []string{"buildx", "imagetools", "create", "--annotation", "index:" + annotation + "=" + publication.Fingerprint}
	for _, name := range publication.Names {
		arguments = append(arguments, "--tag", registry.Image+":"+name)
	}

	for _, manifest := range publication.Manifests {
		arguments = append(arguments, registry.Image+"@"+manifest)
	}

	return arguments
}

func Mirror(ctx context.Context, source Registry, targets []Registry, publications []Publication) error {
	var (
		errs  []error
		mutex sync.Mutex
		group sync.WaitGroup
	)
	for _, target := range targets {
		slots := make(chan struct{}, target.Parallelism)
		for _, publication := range publications {
			for _, name := range publication.Names {
				group.Go(func() {
					slots <- struct{}{}
					defer func() { <-slots }()

					destination := target.Image + ":" + name
					err := trackMirror(ctx, os.Stderr, destination, func(ctx context.Context) error {
						return mirror(ctx, source, target, name)
					})
					if err != nil {
						mutex.Lock()
						errs = append(errs, err)
						mutex.Unlock()
					}
				})
			}
		}
	}
	group.Wait()

	return errors.Join(errs...)
}

func trackMirror(ctx context.Context, output io.Writer, destination string, run func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, mirrorTimeout)
	defer cancel()

	start := time.Now()
	_, _ = fmt.Fprintf(output, "%s: starting mirror\n", destination)
	result := make(chan error)
	go func() { result <- run(ctx) }()

	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			_, _ = fmt.Fprintf(output, "%s: still mirroring after %s\n", destination, time.Since(start).Round(time.Second))
		case err := <-result:
			status := "finished"
			if err != nil {
				status = "failed"
			}

			_, _ = fmt.Fprintf(output, "%s: mirror %s after %s\n", destination, status, time.Since(start).Round(time.Second))

			return err
		}
	}
}

func mirror(ctx context.Context, source, target Registry, name string) error {
	options := CraneOptions(ctx, source, target)
	destination := target.Image + ":" + name

	var digest string
	err := retryError(ctx, destination+": ", func() error {
		head, err := crane.Head(source.Image+":"+name, options...)
		if err == nil {
			digest = head.Digest.String()
		}

		return err
	})
	if Missing(err) {
		_, _ = fmt.Fprintf(os.Stderr, "%s:%s is missing\n", source.Image, name)

		return nil
	}

	if err != nil {
		return fmt.Errorf("unable to resolve source for %s: %w", destination, err)
	}

	return retryCopy(ctx, destination, func() error {
		return crane.Copy(source.Image+"@"+digest, destination, options...)
	})
}

func retryCopy(ctx context.Context, destination string, run func() error) error {
	err := retry(ctx, destination+": ", func() (bool, error) {
		err := run()

		return err != nil && retryableCopy(err), err
	})
	if err == nil {
		return nil
	}

	if request, found := errors.AsType[*url.Error](err); found {
		return fmt.Errorf("unable to copy to %s: %s: %w", destination, request.Op, request.Err)
	}

	return fmt.Errorf("unable to copy to %s: %w", destination, err)
}

func retryableCopy(err error) bool {
	if registryError, found := errors.AsType[*transport.Error](err); found {
		switch registryError.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return false
		}

		return transient(errorOutput(err))
	}

	request, found := errors.AsType[*url.Error](err)
	if found && strings.EqualFold(request.Op, http.MethodPatch) && uploadStreamPattern.MatchString(request.Err.Error()) {
		return !quotaPattern.MatchString(err.Error())
	}

	return transient(err.Error())
}
