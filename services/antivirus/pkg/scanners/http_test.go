package scanners

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTP(t *testing.T) {
	cases := map[string]struct {
		h       http.HandlerFunc
		timeout time.Duration
		inf     bool
		err     error
	}{
		"clean": {h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"infected":false}`)) }, timeout: time.Second},
		"infected": {h: func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"infected":true,"description":"Eicar"}`))
		}, timeout: time.Second, inf: true},
		"500":     {h: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }, timeout: time.Second, err: ErrScanFailed},
		"badjson": {h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`x`)) }, timeout: time.Second, err: ErrScanFailed},
		"timeout": {h: func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }, timeout: 50 * time.Millisecond, err: ErrScanTimeout},
	}
	for n, c := range cases {
		t.Run(n, func(t *testing.T) {
			srv := httptest.NewServer(c.h)
			defer srv.Close()
			s, err := NewHTTP(srv.URL, c.timeout)
			if err != nil {
				t.Fatal(err)
			}
			res, err := s.Scan(Input{Body: strings.NewReader("data"), Url: "u"})
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("err = %v, want %v", err, c.err)
				}
				return
			}
			if err != nil || res.Infected != c.inf {
				t.Fatalf("res=%v err=%v", res, err)
			}
		})
	}
	if _, err := NewHTTP("ftp://x", time.Second); err == nil {
		t.Fatal("want scheme error")
	}
	s, _ := NewHTTP("http://127.0.0.1:1", time.Second)
	if _, err := s.Scan(Input{Body: strings.NewReader("d")}); !errors.Is(err, ErrScannerNotReachable) {
		t.Fatalf("err=%v", err)
	}
}
