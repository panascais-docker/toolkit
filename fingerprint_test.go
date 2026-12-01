package toolkit

import (
	"testing"
)

func TestFingerprint(t *testing.T) {
	values := map[string]string{"version": "24.22.2", "names": "24 24-alpine", "image": "docker.io/library/node:24.22.2-alpine@sha256:a"}
	expected := "sha256:ec37dfcade08a3749537ca5ecd0f7283b6808ed7e97e54d1ece72b91ad8e2dba"

	if actual := Fingerprint(values); actual != expected {
		t.Errorf("Fingerprint(%v) = %s, expected %s, which every published image is annotated with", values, actual, expected)
	}
}
