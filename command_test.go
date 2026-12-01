package toolkit

import (
	"errors"
	"net/http"
	"testing"

	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

func TestTransient(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		output    string
		transient bool
	}{
		{"burst", "failed to push ghcr.io/panascais-docker/node/node: 429 Too Many Requests", true},
		{"server error", "unexpected status from HEAD request to https://ghcr.io/v2/panascais-docker/node/node/blobs/sha256:a: 503 Service Unavailable", true},
		{"gateway", "failed to do request: received unexpected HTTP status: 502 Bad Gateway", true},
		{"timeout", "dial tcp 140.82.121.34:443: i/o timeout", true},
		{"handshake", "net/http: TLS handshake timeout", true},
		{"reset", "read tcp 10.1.0.4:52114->104.16.0.1:443: read: connection reset by peer", true},
		{"eof", "httpReadSeeker: failed open: unexpected EOF", true},
		{"unauthenticated quota", "toomanyrequests: You have reached your unauthenticated pull rate limit. https://www.docker.com/increase-rate-limit", false},
		{"authenticated quota", "429 Too Many Requests: toomanyrequests: You have reached your pull rate limit as 'panascais'", false},
		{"build failure", `process "/bin/sh -c pnpm install" did not complete successfully: exit code: 1`, false},
		{"not found", "npm error 404 Not Found - GET https://registry.npmjs.org/missing", false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if transient := transient(testCase.output); transient != testCase.transient {
				t.Errorf("transient(%q) = %t, expected %t", testCase.output, transient, testCase.transient)
			}
		})
	}
}

func TestErrorOutput(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		err       error
		transient bool
	}{
		{"server error with diagnostic", &transport.Error{StatusCode: http.StatusInternalServerError, Errors: []transport.Diagnostic{{Code: transport.UnknownErrorCode}}}, true},
		{"burst", &transport.Error{StatusCode: http.StatusTooManyRequests}, true},
		{"quota", &transport.Error{StatusCode: http.StatusTooManyRequests, Errors: []transport.Diagnostic{{Code: transport.TooManyRequestsErrorCode, Message: "You have reached your unauthenticated pull rate limit"}}}, false},
		{"unauthorized", &transport.Error{StatusCode: http.StatusUnauthorized}, false},
		{"wrapped timeout", errors.New("Get https://quay.io/v2/: net/http: TLS handshake timeout"), true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if transient := transient(errorOutput(testCase.err)); transient != testCase.transient {
				t.Errorf("transient(errorOutput(%v)) = %t, expected %t", testCase.err, transient, testCase.transient)
			}
		})
	}
}
