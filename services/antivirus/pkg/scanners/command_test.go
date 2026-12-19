package scanners

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeScript(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "scan.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCommand(t *testing.T) {
	cases := map[string]struct {
		script  string
		timeout time.Duration
		inf     bool
		desc    string
		err     error
	}{
		"clean":    {script: "cat >/dev/null", timeout: time.Second},
		"infected": {script: "cat >/dev/null; echo Eicar; exit 1", timeout: time.Second, inf: true, desc: "Eicar"},
		"failed":   {script: "exit 2", timeout: time.Second, err: ErrScanFailed},
		"timeout":  {script: "exec sleep 5", timeout: 100 * time.Millisecond, err: ErrScanTimeout},
	}
	for n, c := range cases {
		t.Run(n, func(t *testing.T) {
			s, err := NewCommand(writeScript(t, c.script), c.timeout)
			if err != nil {
				t.Fatal(err)
			}
			res, err := s.Scan(Input{Body: strings.NewReader("data")})
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("err = %v, want %v", err, c.err)
				}
				return
			}
			if err != nil || res.Infected != c.inf || res.Description != c.desc {
				t.Fatalf("res=%v err=%v", res, err)
			}
		})
	}
	if _, err := NewCommand("", time.Second); err == nil {
		t.Fatal("want error for empty path")
	}
	s, _ := NewCommand("/no/such/binary", time.Second)
	if _, err := s.Scan(Input{Body: strings.NewReader("d")}); !errors.Is(err, ErrScannerNotReachable) {
		t.Fatalf("err=%v", err)
	}
}
