//go:build integration

package svc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	settingsmsg "github.com/opencloud-eu/opencloud/protogen/gen/opencloud/messages/settings/v0"
	settingssvc "github.com/opencloud-eu/opencloud/protogen/gen/opencloud/services/settings/v0"
	settingsdefaults "github.com/opencloud-eu/opencloud/services/settings/pkg/store/defaults"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestGraphSettingsLanguageData(t *testing.T) {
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
	client := &http.Client{Timeout: 15 * time.Second}

	initialBody := requestOpenCloudAPI(
		t,
		ctx,
		client,
		endpoint,
		domain,
		adminPassword,
		http.MethodGet,
		http.StatusOK,
		"/graph/v1.0/me",
		nil,
	)
	var initialUser struct {
		ID                string `json:"id"`
		PreferredLanguage string `json:"preferredLanguage"`
	}
	if err := json.Unmarshal(initialBody, &initialUser); err != nil {
		t.Fatalf("decode initial Graph /me response: %v", err)
	}
	if initialUser.ID == "" {
		t.Fatal("Graph /me response has no user ID")
	}
	if initialUser.PreferredLanguage != "en" {
		t.Fatalf("initial preferredLanguage = %q; want %q", initialUser.PreferredLanguage, "en")
	}

	saveRequest := &settingssvc.SaveValueRequest{
		Value: &settingsmsg.Value{
			BundleId:    settingsdefaults.BundleUUIDProfile,
			SettingId:   settingsdefaults.SettingUUIDProfileLanguage,
			AccountUuid: "me",
			Resource:    &settingsmsg.Resource{Type: settingsmsg.Resource_TYPE_USER},
			Value: &settingsmsg.Value_ListValue{
				ListValue: &settingsmsg.ListValue{
					Values: []*settingsmsg.ListOptionValue{
						{
							Option: &settingsmsg.ListOptionValue_StringValue{
								StringValue: "es",
							},
						},
					},
				},
			},
		},
	}
	saveBody, err := protojson.Marshal(saveRequest)
	if err != nil {
		t.Fatalf("marshal Settings save request: %v", err)
	}
	requestOpenCloudAPI(
		t,
		ctx,
		client,
		endpoint,
		domain,
		adminPassword,
		http.MethodPost,
		http.StatusCreated,
		"/api/v0/settings/values-save",
		saveBody,
	)

	graphBody := requestOpenCloudAPI(
		t,
		ctx,
		client,
		endpoint,
		domain,
		adminPassword,
		http.MethodGet,
		http.StatusOK,
		"/graph/v1.0/me",
		nil,
	)
	var graphUser struct {
		ID                string `json:"id"`
		PreferredLanguage string `json:"preferredLanguage"`
	}
	if err := json.Unmarshal(graphBody, &graphUser); err != nil {
		t.Fatalf("decode Graph /me response after saving Settings value: %v", err)
	}
	if graphUser.ID != initialUser.ID {
		t.Fatalf("Graph user ID = %q after saving; want unchanged ID %q", graphUser.ID, initialUser.ID)
	}
	if graphUser.PreferredLanguage != "es" {
		t.Fatalf("preferredLanguage = %q after saving Settings value; want %q", graphUser.PreferredLanguage, "es")
	}
}

func requestOpenCloudAPI(
	t *testing.T,
	ctx context.Context,
	client *http.Client,
	endpoint string,
	domain string,
	adminPassword string,
	method string,
	expectedStatus int,
	path string,
	body []byte,
) []byte {
	t.Helper()

	request, err := http.NewRequestWithContext(
		ctx,
		method,
		strings.TrimRight(endpoint, "/")+path,
		bytes.NewReader(body),
	)
	if err != nil {
		t.Fatalf("create %s request to %s: %v", method, path, err)
	}
	request.Host = domain
	request.SetBasicAuth("admin", adminPassword)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s response: %v", path, err)
	}
	if response.StatusCode != expectedStatus {
		t.Fatalf("%s %s returned %d; want %d: %s", method, path, response.StatusCode, expectedStatus, responseBody)
	}

	return responseBody
}
