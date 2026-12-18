package scanners

import (
	"context"
	"errors"
	"fmt"

	"github.com/opencloud-eu/opencloud/services/antivirus/pkg/config"
)

// Backend is what every registered scanner must implement.
type Backend interface {
	Scan(in Input) (Result, error)
}

// Registration describes how to build a scanner and how to check it is reachable.
type Registration struct {
	New   func(cfg config.Scanner) (Backend, error)
	Ready func(ctx context.Context, cfg config.Scanner) error
}

var registry = map[config.ScannerType]Registration{}

// Register makes a scanner type available. Each scanner calls it from its own file.
func Register(t config.ScannerType, r Registration) {
	registry[t] = r
}

// New builds the scanner selected by cfg.Type.
func New(cfg config.Scanner) (Backend, error) {
	r, ok := registry[cfg.Type]
	if !ok {
		return nil, fmt.Errorf("unknown av scanner: '%s'", cfg.Type)
	}
	return r.New(cfg)
}

// Ready checks that the scanner selected by cfg.Type is reachable.
func Ready(ctx context.Context, cfg config.Scanner) error {
	r, ok := registry[cfg.Type]
	if !ok {
		return errors.New("no antivirus configured")
	}
	return r.Ready(ctx, cfg)
}
