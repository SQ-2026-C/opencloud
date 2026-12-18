package scanners

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/opencloud-eu/opencloud/pkg/checks"
	"github.com/opencloud-eu/opencloud/services/antivirus/pkg/config"
	"net"
	"net/http"
	"net/url"
	"time"
)

// NewHTTP returns a Scanner that sends the files to an HTTP scanning service
func NewHTTP(rawURL string, timeout time.Duration) (*HTTP, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported scheme %q: use http or https", u.Scheme)
	}

	return &HTTP{
		url:    u.String(),
		client: &http.Client{Timeout: timeout},
	}, nil
}

// HTTP is a Scanner based on an HTTP scanning service
type HTTP struct {
	url    string
	client *http.Client
}

type httpVerdict struct {
	Infected    bool   `json:"infected"`
	Description string `json:"description"`
}

// Scan to fulfill Scanner interface
func (s HTTP) Scan(in Input) (Result, error) {
	req, err := http.NewRequest(http.MethodPost, s.url, in.Body)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := s.client.Do(req)
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return Result{}, fmt.Errorf("%w: %s", ErrScanTimeout, in.Url)
		}
		return Result{}, fmt.Errorf("%w: %w", ErrScannerNotReachable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("%w: unexpected status %d", ErrScanFailed, resp.StatusCode)
	}

	var v httpVerdict
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return Result{}, fmt.Errorf("%w: invalid response: %w", ErrScanFailed, err)
	}

	return Result{
		Infected:    v.Infected,
		Description: v.Description,
		ScanTime:    time.Now(),
	}, nil
}

func init() {
	Register(config.ScannerTypeHTTP, Registration{
		New: func(cfg config.Scanner) (Backend, error) {
			s, err := NewHTTP(cfg.HTTP.URL, cfg.ICAP.Timeout)
			if err != nil {
				return nil, err
			}
			return s, nil
		},
		Ready: func(ctx context.Context, cfg config.Scanner) error {
			u, err := url.Parse(cfg.HTTP.URL)
			if err != nil {
				return err
			}
			return checks.NewTCPCheck(u.Host)(ctx)
		},
	})
}
