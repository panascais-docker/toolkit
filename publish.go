package toolkit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"

	"github.com/google/go-containerregistry/pkg/crane"
)

type (
	// Publication is a multi-platform index tagged with every name and annotated with the fingerprint.
	Publication struct {
		Fingerprint string
		Names       []string
		// The digests of the platform images, pushed to the registry the index is created on.
		Manifests []string
	}
)

// Publish creates the index of every publication on registry, skipping one whose fingerprint and tags are current unless force is set.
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
	fingerprint, err := PublishedFingerprint(ctx, registry.Image+":"+publication.Names[0], annotation)
	if err != nil || fingerprint != publication.Fingerprint {
		return false
	}

	expected, err := crane.Digest(registry.Image+":"+publication.Names[0], crane.WithContext(ctx))
	if err != nil {
		return false
	}

	for _, name := range publication.Names[1:] {
		if digest, err := crane.Digest(registry.Image+":"+name, crane.WithContext(ctx)); err != nil || digest != expected {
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

// Mirror copies every tag of the publications from source to the targets by digest. It only reads manifests from source, and
// crane.Copy skips a target tag whose HEAD digest already matches. A tag missing on source is left out.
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

					if err := mirror(ctx, source, target, name); err != nil {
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

func mirror(ctx context.Context, source, target Registry, name string) error {
	var digest string
	err := RetryError(func() error {
		head, err := crane.Head(source.Image+":"+name, crane.WithContext(ctx))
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
		return err
	}

	return RetryError(func() error {
		return crane.Copy(source.Image+"@"+digest, target.Image+":"+name, crane.WithContext(ctx))
	})
}
