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
	options := CraneOptions(ctx, source, target)

	var digest string
	err := RetryError(func() error {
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
		return err
	}

	return RetryError(func() error {
		return crane.Copy(source.Image+"@"+digest, target.Image+":"+name, options...)
	})
}
