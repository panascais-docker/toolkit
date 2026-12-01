package toolkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/google/go-containerregistry/pkg/crane"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

func Fingerprint(values map[string]string) string {
	hash := sha256.New()
	for _, key := range slices.Sorted(maps.Keys(values)) {
		_, _ = fmt.Fprintf(hash, "%s=%s\n", key, values[key])
	}

	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}

// PublishedFingerprint reads the annotation from the index image points to.
func PublishedFingerprint(ctx context.Context, image, annotation string) (string, error) {
	manifest, err := crane.Manifest(image, crane.WithContext(ctx))
	if err != nil {
		return "", err
	}

	index, err := v1.ParseIndexManifest(bytes.NewReader(manifest))
	if err != nil {
		return "", err
	}

	return index.Annotations[annotation], nil
}

func Missing(err error) bool {
	transportError, found := errors.AsType[*transport.Error](err)
	if !found {
		return false
	}

	return transportError.StatusCode == http.StatusNotFound || slices.ContainsFunc(transportError.Errors, func(diagnostic transport.Diagnostic) bool {
		return diagnostic.Code == transport.ManifestUnknownErrorCode
	})
}
