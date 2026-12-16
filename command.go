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
	quotaPattern     = regexp.MustCompile(`You have reached your (?:\w+ )?pull rate limit`)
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

func Retry(create func() *exec.Cmd) error {
	return retry(context.Background(), "", func() (bool, error) {
		var stderr bytes.Buffer
		process := create()
		process.Stderr = io.MultiWriter(process.Stderr, &stderr)

		err := process.Run()

		return err != nil && transient(stderr.String()), err
	})
}

func RetryError(run func() error) error {
	return retryError(context.Background(), "", run)
}

func retryError(ctx context.Context, prefix string, run func() error) error {
	return retry(ctx, prefix, func() (bool, error) {
		err := run()

		return transient(errorOutput(err)), err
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

func retry(ctx context.Context, prefix string, run func() (bool, error)) error {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		again, err := run()
		if err == nil || attempt == retries || !again {
			return err
		}

		delay := time.Duration(30<<attempt)*time.Second + rand.N(30*time.Second)
		_, _ = fmt.Fprintf(os.Stderr, "%stransient registry error, retrying in %s\n", prefix, delay.Round(time.Second))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func transient(output string) bool {
	return transientPattern.MatchString(output) && !quotaPattern.MatchString(output)
}
