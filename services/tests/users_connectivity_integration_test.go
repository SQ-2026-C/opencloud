//go:build integration

package svc_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	openCloudImage = "opencloudeu/opencloud-rolling:9.2.0"
	openCloudPort  = "9200/tcp"
)

func TestGraphSettingsConnectivity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	domain := "oc-" + uuid.NewString() + ".test"
	adminPassword := "A!9" + uuid.NewString() + "z"
	container, err := testcontainers.Run(
		ctx,
		openCloudImage,
		testcontainers.WithExposedPorts(openCloudPort),
		testcontainers.WithEntrypoint("/bin/sh"),
		testcontainers.WithCmd("-c", "opencloud init || true; opencloud server"),
		testcontainers.WithEnv(map[string]string{
			"OC_URL":                     "https://" + domain,
			"OC_DEFAULT_LANGUAGE":        "en",
			"OC_LOG_LEVEL":               "error",
			"OC_INSECURE":                "true",
			"PROXY_TLS":                  "false",
			"PROXY_ENABLE_BASIC_AUTH":    "true",
			"IDM_ADMIN_PASSWORD":         adminPassword,
			"IDM_CREATE_DEMO_USERS":      "false",
			"FRONTEND_CHECK_FOR_UPDATES": "false",
		}),
		testcontainers.WithWaitStrategy(
			wait.ForHTTP("/graph/v1.0/me").
				WithPort(openCloudPort).
				WithHeaders(map[string]string{"Host": domain}).
				WithBasicAuth("admin", adminPassword).
				WithStartupTimeout(8*time.Minute),
		),
	)
	if container != nil {
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Minute)
			defer cleanupCancel()
			if err := container.Terminate(cleanupCtx); err != nil {
				t.Errorf("terminate OpenCloud test container: %v", err)
			}
		})
	}
	if err != nil {
		t.Fatalf("start OpenCloud test container: %v", err)
	}

	endpoint, err := container.PortEndpoint(ctx, openCloudPort, "http")
	if err != nil {
		t.Fatalf("get OpenCloud endpoint: %v", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/graph/v1.0/me", nil)
	if err != nil {
		t.Fatalf("create Graph request: %v", err)
	}
	req.Host = domain
	req.SetBasicAuth("admin", adminPassword)

	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		t.Fatalf("request Graph /me: %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET /graph/v1.0/me returned %d; want %d", response.StatusCode, http.StatusOK)
	}

	var user struct {
		ID                string `json:"id"`
		PreferredLanguage string `json:"preferredLanguage"`
	}
	if err := json.NewDecoder(response.Body).Decode(&user); err != nil {
		t.Fatalf("decode Graph /me response: %v", err)
	}
	if user.ID == "" {
		t.Fatal("Graph /me response has no user ID")
	}
	if user.PreferredLanguage == "" {
		t.Fatal("Graph /me response has no preferredLanguage; expected Settings to supply it")
	}
}
