package scanners

import (
	"context"
	"testing"

	"github.com/opencloud-eu/opencloud/services/antivirus/pkg/config"
)

func TestRegistry(t *testing.T) {
	if _, err := New(config.Scanner{Type: "nope"}); err == nil {
		t.Fatal("want error for unknown type")
	}
	if err := Ready(context.Background(), config.Scanner{Type: "nope"}); err == nil {
		t.Fatal("want error for unknown type")
	}
	for _, tt := range []config.ScannerType{config.ScannerTypeClamAV, config.ScannerTypeICap, config.ScannerTypeHTTP} {
		if _, ok := registry[tt]; !ok {
			t.Fatalf("%s not registered", tt)
		}
	}
	s, err := New(config.Scanner{Type: config.ScannerTypeHTTP, HTTP: config.HTTP{URL: "http://127.0.0.1:1/scan"}})
	if err != nil || s == nil {
		t.Fatalf("s=%v err=%v", s, err)
	}
}
