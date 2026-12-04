//go:build integration

package svc_test

import (
	"context"
	"encoding/json"
	"net/http"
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

func TestGraphSettingsLanguageContract(t *testing.T) {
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
		ID string `json:"id"`
	}
	if err := json.Unmarshal(initialBody, &initialUser); err != nil {
		t.Fatalf("decode initial Graph /me response: %v", err)
	}
	if initialUser.ID == "" {
		t.Fatal("Graph /me response has no user ID")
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
	saveResponseBody := requestOpenCloudAPI(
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

	var saveResponse settingssvc.SaveValueResponse
	if err := protojson.Unmarshal(saveResponseBody, &saveResponse); err != nil {
		t.Fatalf("decode Settings save response: %v", err)
	}
	savedValue := saveResponse.GetValue().GetValue()
	if savedValue.GetAccountUuid() != initialUser.ID {
		t.Fatalf("saved value account UUID = %q; want %q", savedValue.GetAccountUuid(), initialUser.ID)
	}
	if savedValue.GetBundleId() != settingsdefaults.BundleUUIDProfile {
		t.Fatalf("saved value bundle ID = %q; want %q", savedValue.GetBundleId(), settingsdefaults.BundleUUIDProfile)
	}
	if savedValue.GetSettingId() != settingsdefaults.SettingUUIDProfileLanguage {
		t.Fatalf("saved value setting ID = %q; want %q", savedValue.GetSettingId(), settingsdefaults.SettingUUIDProfileLanguage)
	}
	languageValues := savedValue.GetListValue().GetValues()
	if len(languageValues) != 1 || languageValues[0].GetStringValue() != "es" {
		t.Fatalf("saved language value = %v; want a single string value %q", languageValues, "es")
	}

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
