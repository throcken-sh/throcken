// SPDX-License-Identifier: Apache-2.0

package readings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/route"
)

// DefaultTimeout bounds one reader run.
const DefaultTimeout = 30 * time.Second

// killWait is how long Run waits for the output pipe after the reader was
// killed, in case a child of the reader still holds it.
const killWait = 2 * time.Second

// capture keeps the first maxOutput bytes written to it and counts the rest.
type capture struct {
	buf  []byte
	over bool
}

func (c *capture) Write(p []byte) (int, error) {
	if room := maxOutput - len(c.buf); room >= len(p) {
		c.buf = append(c.buf, p...)
	} else {
		c.buf = append(c.buf, p[:room]...)
		c.over = true
	}
	return len(p), nil
}

// command resolves the first reader argument to a program. It takes an
// absolute path, a path under the home directory written as ~/..., or a bare
// command name found on PATH. A relative path is refused, because it would
// mean a different program in every directory the caller stands in.
func command(arg string) (string, error) {
	if rest, ok := strings.CutPrefix(arg, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("the reader path starts with ~/ and there is no home directory: %v", err)
		}
		return filepath.Join(home, rest), nil
	}
	if filepath.IsAbs(arg) {
		return arg, nil
	}
	if strings.ContainsAny(arg, `/\`) {
		return "", errors.New("the reader path must be absolute, start with ~/ or be a command name on PATH")
	}
	path, err := exec.LookPath(arg)
	if err != nil {
		return "", errors.New("the reader command is not on PATH")
	}
	return path, nil
}

// Run runs one reader and returns the reading it printed for plan. argv is
// the plan's reader: a program and its arguments, run without a shell. The
// reader gets no stdin and the caller's environment with nothing added. Its
// stderr is dropped. It is killed, with the processes it started where the
// system allows, when timeout passes or ctx ends.
//
// An error never carries reader output, except an *InvalidError, which
// quotes at most MaxExcerpt bytes of one line.
func Run(ctx context.Context, argv []string, plan string, timeout time.Duration, now func() int64) (route.Reading, error) {
	if len(argv) == 0 {
		return route.Reading{}, errors.New("the plan has no reader")
	}
	name, err := command(argv[0])
	if err != nil {
		return route.Reading{}, err
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out capture
	cmd := exec.CommandContext(ctx, name, argv[1:]...)
	cmd.Stdout = &out
	cmd.WaitDelay = killWait
	ownGroup(cmd)
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return route.Reading{}, fmt.Errorf("the reader timed out after %s", timeout)
	case ctx.Err() != nil:
		return route.Reading{}, errors.New("the reader was interrupted")
	case errors.As(err, &exit):
		return route.Reading{}, fmt.Errorf("the reader failed: %s", exit.ProcessState.String())
	case errors.Is(err, exec.ErrWaitDelay):
		return route.Reading{}, errors.New("the reader left a process holding its output")
	case err != nil:
		return route.Reading{}, fmt.Errorf("the reader did not start: %v", err)
	case out.over:
		return route.Reading{}, &InvalidError{Reason: "the reader printed too much", Excerpt: excerpt(firstLine(out.buf))}
	}
	return Parse(out.buf, plan, now())
}

// firstLine is the first line of b that is not blank.
func firstLine(b []byte) []byte {
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return []byte(l)
		}
	}
	return nil
}
