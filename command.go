package toolkit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

const (
	retries = 5
)

var (
	transientPattern = regexp.MustCompile(`429 Too Many Requests|(?i:toomanyrequests)|(?:status(?: code)?:? |: )(?:429|[56]\d\d)\b|i/o timeout|TLS handshake timeout|connection reset|unexpected EOF`)
	// The Docker Hub pull quota only refills over 6 hours, longer than any backoff.
	quotaPattern = regexp.MustCompile(`You have reached your (?:\w+ )?pull rate limit`)
)

func Command(name string, arguments ...string) *exec.Cmd {
	return commandContext(context.Background(), name, arguments...)
}

func commandContext(ctx context.Context, name string, arguments ...string) *exec.Cmd {
	process := exec.CommandContext(ctx, name, arguments...)
	process.Stdout, process.Stderr = os.Stdout, os.Stderr

	return process
}

func Output(name string, arguments ...string) (string, error) {
	process := exec.Command(name, arguments...)
	process.Stderr = os.Stderr

	result, err := process.Output()

	return strings.TrimSpace(string(result)), err
}

// Retry reruns the command create returns while it fails with a transient registry error.
func Retry(create func() *exec.Cmd) error {
	return retry(func() (string, error) {
		var stderr bytes.Buffer
		process := create()
		process.Stderr = io.MultiWriter(process.Stderr, &stderr)

		err := process.Run()

		return stderr.String(), err
	})
}

// RetryError reruns run while it fails with a transient registry error.
func RetryError(run func() error) error {
	return retry(func() (string, error) {
		err := run()

		return errorOutput(err), err
	})
}

func errorOutput(err error) string {
	if err == nil {
		return ""
	}

	if transportError, found := errors.AsType[*transport.Error](err); found {
		return fmt.Sprintf("status code %d: %s", transportError.StatusCode, err)
	}

	return err.Error()
}

func retry(run func() (string, error)) error {
	for attempt := 0; ; attempt++ {
		output, err := run()
		if err == nil || attempt == retries || !transient(output) {
			return err
		}

		delay := time.Duration(30<<attempt)*time.Second + rand.N(30*time.Second)
		_, _ = fmt.Fprintf(os.Stderr, "transient registry error, retrying in %s\n", delay.Round(time.Second))
		time.Sleep(delay)
	}
}

func transient(output string) bool {
	return transientPattern.MatchString(output) && !quotaPattern.MatchString(output)
}
