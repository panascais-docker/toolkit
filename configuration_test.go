package toolkit

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSortedKeys(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		record   map[string]string
		expected []string
	}{
		{"lines", map[string]string{"10.0": "", "9.0": "", "4.4": ""}, []string{"4.4", "9.0", "10.0"}},
		{"minor lines", map[string]string{"2.100": "", "2.15": "", "2.14": ""}, []string{"2.14", "2.15", "2.100"}},
		{"prefixed numbers", map[string]string{"ubi10": "", "ubi9": "", "ubi8": ""}, []string{"ubi8", "ubi9", "ubi10"}},
		{"targets", map[string]string{"26-debian": "", "24-alpine": "", "26-alpine": "", "8-alpine": ""}, []string{"8-alpine", "24-alpine", "26-alpine", "26-debian"}},
		{"names before numbers", map[string]string{"26": "", "lts": "", "latest": "", "alpine:3.21": ""}, []string{"alpine:3.21", "latest", "lts", "26"}},
		{"names with numbers", map[string]string{"version": "", "arm64": "", "amd64": ""}, []string{"amd64", "arm64", "version"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if actual := SortedKeys(testCase.record); !slices.Equal(actual, testCase.expected) {
				t.Errorf("SortedKeys(%v) = %q, expected %q", testCase.record, actual, testCase.expected)
			}
		})
	}
}

func TestConfigurationRoundTrip(t *testing.T) {
	directory := t.TempDir()

	flat := Configuration{"26": "26.13.0", "lts": "26", "24": "24.22.2"}
	flatPath := filepath.Join(directory, "flat.json")
	if err := WriteConfiguration(flatPath, flat); err != nil {
		t.Fatal(err)
	}

	nested := map[string]Configuration{"ubi10": {"8.0": "b", "7.0": "a"}, "ubi9": {"6.0": "c"}}
	nestedPath := filepath.Join(directory, "nested.json")
	if err := WriteConfiguration(nestedPath, nested); err != nil {
		t.Fatal(err)
	}

	for path, expected := range map[string]string{
		flatPath:   "{\n    \"lts\": \"26\",\n    \"24\": \"24.22.2\",\n    \"26\": \"26.13.0\"\n}\n",
		nestedPath: "{\n    \"ubi9\": {\n        \"6.0\": \"c\"\n    },\n    \"ubi10\": {\n        \"7.0\": \"a\",\n        \"8.0\": \"b\"\n    }\n}\n",
	} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		if string(content) != expected {
			t.Errorf("%s = %q, expected %q", filepath.Base(path), content, expected)
		}
	}

	if actual, err := ReadConfiguration[string](flatPath); err != nil || !maps.Equal(actual, flat) {
		t.Errorf("ReadConfiguration(flat) = %v, %v, expected %v", actual, err, flat)
	}

	if actual, err := ReadConfiguration[Configuration](nestedPath); err != nil || !maps.EqualFunc(actual, nested, maps.Equal) {
		t.Errorf("ReadConfiguration(nested) = %v, %v, expected %v", actual, err, nested)
	}
}
