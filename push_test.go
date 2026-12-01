package toolkit

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadBakeDigests(t *testing.T) {
	alpine, trixie := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	metadataFile := filepath.Join(t.TempDir(), "metadata.json")
	if err := os.WriteFile(metadataFile, []byte(`{
		"1_26-alpine": {"buildx.build.ref": "builder/builder0/x", "containerimage.descriptor": {"size": 856}, "containerimage.digest": "`+alpine+`"},
		"1_26-trixie": {"containerimage.digest": "`+trixie+`"},
		"buildx.build.warnings": [{"vertex": "sha256:c", "level": 1}]
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, testCase := range []struct {
		name     string
		targets  []string
		expected Configuration
	}{
		{"every target", []string{"1_26-alpine", "1_26-trixie"}, Configuration{"1_26-alpine": alpine, "1_26-trixie": trixie}},
		{"missing target", []string{"1_26-alpine", "1_25-alpine"}, nil},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			actual, err := ReadBakeDigests(metadataFile, testCase.targets)
			if (err != nil) != (testCase.expected == nil) || !maps.Equal(actual, testCase.expected) {
				t.Errorf("ReadBakeDigests(%q) = %v, %v, expected %v", testCase.targets, actual, err, testCase.expected)
			}
		})
	}
}

func TestDigestsRoundTrip(t *testing.T) {
	directory := t.TempDir()
	expected := map[string]Configuration{
		"amd64": {"24-alpine": "sha256:a", "26-debian": "sha256:b"},
		"arm64": {"24-alpine": "sha256:c"},
	}

	for architecture, digests := range expected {
		for key, digest := range digests {
			if err := WriteDigest(directory, key, architecture, digest); err != nil {
				t.Fatal(err)
			}
		}
	}

	actual, err := ReadDigests(directory)
	if err != nil {
		t.Fatal(err)
	}

	if !maps.EqualFunc(actual, expected, maps.Equal) {
		t.Errorf("ReadDigests = %v, expected %v", actual, expected)
	}
}
