package scanners

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/opencloud-eu/opencloud/services/antivirus/pkg/config"
)

// Command is a Scanner that pipes the file to an external command.
// Exit code 0 means clean, 1 means infected (stdout is the description),
// any other exit code is a scan failure.
type Command struct {
	path    string
	timeout time.Duration
}

// NewCommand returns a Scanner that runs the executable at path for every file.
func NewCommand(path string, timeout time.Duration) (*Command, error) {
	if path == "" {
		return nil, errors.New("command scanner: path is empty")
	}
	return &Command{path: path, timeout: timeout}, nil
}

// Scan implements the Scanner interface.
func (s Command) Scan(in Input) (Result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, s.path)
	cmd.WaitDelay = time.Second
	cmd.Stdin = in.Body
	var out bytes.Buffer
	cmd.Stdout = &out

	err := cmd.Run()
	res := Result{ScanTime: time.Now()}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return res, ErrScanTimeout
	}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return res, nil
	case errors.As(err, &exitErr) && exitErr.ExitCode() == 1:
		res.Infected = true
		res.Description = strings.TrimSpace(out.String())
		return res, nil
	case errors.As(err, &exitErr):
		return res, fmt.Errorf("%w: exit code %d", ErrScanFailed, exitErr.ExitCode())
	default:
		return res, fmt.Errorf("%w: %v", ErrScannerNotReachable, err)
	}
}

func init() {
	Register(config.ScannerTypeCommand, Registration{
		New: func(cfg config.Scanner) (Backend, error) {
			s, err := NewCommand(cfg.Command.Path, cfg.Command.Timeout)
			if err != nil {
				return nil, err
			}
			return s, nil
		},
		Ready: func(ctx context.Context, cfg config.Scanner) error {
			_, err := exec.LookPath(cfg.Command.Path)
			return err
		},
	})
}
