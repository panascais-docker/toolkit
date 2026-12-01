package toolkit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type (
	PushOptions struct {
		// The image is pushed to the first registry only, after signing in to all of them for base image pulls.
		Registries []Registry
		Platform   string
		// Build arguments, such as --build-arg flags.
		Arguments []string
		// The Dockerfile and build context, such as --file Dockerfile directory.
		Source []string
	}

	pushMetadata struct {
		Digest string `json:"containerimage.digest"`
	}
)

var (
	DigestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// Push builds and pushes an image by digest and returns the digest.
func Push(ctx context.Context, options PushOptions) (string, error) {
	for _, registry := range options.Registries {
		if err := registry.Login(); err != nil {
			return "", err
		}
	}

	metadataFile := filepath.Join(os.TempDir(), "metadata.json")
	arguments := slices.Concat(
		[]string{"buildx", "build", "--platform", options.Platform, "--progress=plain", "--metadata-file", metadataFile},
		[]string{"--output", PushOutput(options.Registries[0])},
		options.Arguments,
		options.Source,
	)
	if err := Retry(func() *exec.Cmd { return commandContext(ctx, "docker", arguments...) }); err != nil {
		return "", err
	}

	return readPushedDigest(metadataFile)
}

// PushOutput is the buildx output that pushes an image to registry by digest only.
func PushOutput(registry Registry) string {
	return "type=image,name=" + registry.Image + ",push-by-digest=true,name-canonical=true,push=true"
}

func readPushedDigest(metadataFile string) (string, error) {
	content, err := os.ReadFile(metadataFile)
	if err != nil {
		return "", err
	}

	var metadata pushMetadata
	if err := json.Unmarshal(content, &metadata); err != nil || !DigestPattern.MatchString(metadata.Digest) {
		return "", fmt.Errorf("no pushed digest in %s", metadataFile)
	}

	return metadata.Digest, nil
}

// ReadBakeDigests reads the digest pushed for each target from the --metadata-file of buildx bake, keyed by target.
func ReadBakeDigests(metadataFile string, targets []string) (Configuration, error) {
	content, err := os.ReadFile(metadataFile)
	if err != nil {
		return nil, err
	}

	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(content, &metadata); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", metadataFile, err)
	}

	digests := Configuration{}
	for _, target := range targets {
		var result pushMetadata
		if err := json.Unmarshal(metadata[target], &result); err != nil || !DigestPattern.MatchString(result.Digest) {
			return nil, fmt.Errorf("no pushed digest for %s in %s", target, metadataFile)
		}

		digests[target] = result.Digest
	}

	return digests, nil
}

// WriteDigest stores the digest pushed for key on architecture as directory/<key>-<architecture>.json.
func WriteDigest(directory, key, architecture, digest string) error {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}

	return WriteConfiguration(filepath.Join(directory, key+"-"+architecture+".json"), Configuration{key: digest})
}

// ReadDigests reads the digests WriteDigest stored, by architecture and then key.
func ReadDigests(directory string) (map[string]Configuration, error) {
	files, err := filepath.Glob(filepath.Join(directory, "*.json"))
	if err != nil {
		return nil, err
	}

	pushed := map[string]Configuration{}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")

		separator := strings.LastIndex(name, "-")
		if separator < 0 {
			return nil, fmt.Errorf("no architecture in %s", file)
		}

		key, architecture := name[:separator], name[separator+1:]

		value, err := ReadConfiguration[string](file)
		if err != nil {
			return nil, err
		}

		if pushed[architecture] == nil {
			pushed[architecture] = Configuration{}
		}

		pushed[architecture][key] = value[key]
	}

	return pushed, nil
}
