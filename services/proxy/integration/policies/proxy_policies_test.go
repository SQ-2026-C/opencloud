package policiesit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pMessage "github.com/opencloud-eu/opencloud/protogen/gen/opencloud/messages/policies/v0"
	"github.com/opencloud-eu/opencloud/services/proxy/pkg/middleware"
)

// jsonString renders s as a string literal that rego understands.
func jsonString(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	require.NoError(t, err)
	return string(b)
}

func alice() *userpb.User {
	return &userpb.User{
		Id:          &userpb.UserId{OpaqueId: "u-1"},
		Username:    "alice",
		Mail:        "alice@example.org",
		DisplayName: "Alice Núñez ✓",
		Groups:      []string{"g1", "g2"},
	}
}

// ---------------------------------------------------------------------------
// P1 - connectivity
// ---------------------------------------------------------------------------

// P1: the proxy reaches the provider through the registry, with no address
// written in the test, and the provider receives exactly one Evaluate.
func TestP1_Connectivity_ProxyReachesPolicies(t *testing.T) {
	env := startPolicies(t, regoAllow, 10*time.Second)

	// attachment: the name the provider registers under is the one the proxy asks for
	require.Equal(t, proxyPoliciesService, env.ServiceName,
		"policies registers itself under a name the proxy does not look up")

	p := newProxy(query, env.Client)
	rec := p.do(http.MethodGet, "/ping.txt", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, p.nextCalled)
	require.Len(t, env.Spy.calls(), 1, "the provider must have received exactly one Evaluate")
}

// ---------------------------------------------------------------------------
// P2 - interface: what the proxy sends is what the policy sees
// ---------------------------------------------------------------------------

func TestP2_Interface_RequestEnvironmentReachesThePolicy(t *testing.T) {
	const target = "/remote.php/dav/spaces/space/a.txt"
	env := startPolicies(t, regoHeader+`
granted if {
	input.stage == "http"
	input.request.method == "PUT"
	input.request.path == "/remote.php/dav/spaces/space/a.txt"
}`, 10*time.Second)

	p := newProxy(query, env.Client)
	rec := p.do(http.MethodPut, target, nil)

	// oracle on the provider side: what crossed the connector
	seen := env.Spy.calls()
	require.Len(t, seen, 1)
	got := seen[0].Request
	assert.Equal(t, query, got.GetQuery())
	assert.Equal(t, pMessage.Stage_STAGE_HTTP, got.GetEnvironment().GetStage())
	assert.Equal(t, http.MethodPut, got.GetEnvironment().GetRequest().GetMethod())
	assert.Equal(t, target, got.GetEnvironment().GetRequest().GetPath())

	// and the decision the policy took with it
	assert.Equal(t, http.StatusOK, rec.Code, "the policy did not see the stage, method and path that were sent")

	// negative: another method must not satisfy the same policy
	other := newProxy(query, env.Client)
	assert.Equal(t, http.StatusForbidden, other.do(http.MethodDelete, target, nil).Code)
}

// ---------------------------------------------------------------------------
// P3 - data: the user crosses the connector intact
// ---------------------------------------------------------------------------

// P3: every field of the user must reach the policy. Two oracles: the message
// that arrived at the provider (wire) and the value the rego sees (engine).
func TestP3_Data_UserCrossesTheConnector(t *testing.T) {
	user := alice()

	t.Run("wire", func(t *testing.T) {
		env := startPolicies(t, regoAllow, 10*time.Second)
		newProxy(query, env.Client).do(http.MethodGet, "/doc.txt", user)

		seen := env.Spy.calls()
		require.Len(t, seen, 1)
		u := seen[0].Request.GetEnvironment().GetUser()
		assert.Equal(t, "u-1", u.GetId().GetOpaqueId())
		assert.Equal(t, "alice", u.GetUsername())
		assert.Equal(t, "alice@example.org", u.GetMail())
		assert.Equal(t, "Alice Núñez ✓", u.GetDisplayName())
		assert.Equal(t, []string{"g1", "g2"}, u.GetGroups())
	})

	// The keys of `input` are those of engine.Environment (services/policies/pkg/engine/engine.go).
	for _, field := range []struct{ name, path, value string }{
		{"username", "input.user.username", "alice"},
		{"mail", "input.user.mail", "alice@example.org"},
		{"display_name", "input.user.display_name", "Alice Núñez ✓"},
		{"id.opaque_id", "input.user.id.opaque_id", "u-1"},
	} {
		t.Run("engine "+field.name, func(t *testing.T) {
			env := startPolicies(t, regoHeader+fmt.Sprintf("granted if { %s == %s }", field.path, jsonString(t, field.value)), 10*time.Second)
			rec := newProxy(query, env.Client).do(http.MethodGet, "/doc.txt", user)
			assert.Equal(t, http.StatusOK, rec.Code, "%s arrived at the provider but not at the policy", field.path)
		})
	}

	t.Run("engine groups", func(t *testing.T) {
		env := startPolicies(t, regoHeader+`granted if { input.user.groups == ["g1", "g2"] }`, 10*time.Second)
		rec := newProxy(query, env.Client).do(http.MethodGet, "/doc.txt", user)
		assert.Equal(t, http.StatusOK, rec.Code)
	})
}

// ---------------------------------------------------------------------------
// P4 - data: boundary values for the resource name
// ---------------------------------------------------------------------------

// P4: the file name derived by the proxy crosses the connector unchanged,
// whatever its length or encoding.
func TestP4_Data_ResourceNameBoundaries(t *testing.T) {
	for _, tc := range []struct{ id, name string }{
		{"shortest", "a.b"},
		{"255 characters", strings.Repeat("a", 251) + ".txt"},
		{"1024 characters", strings.Repeat("b", 1020) + ".txt"},
		{"8192 characters", strings.Repeat("c", 8188) + ".txt"},
		{"non ASCII", "Revisión de diseño ✓.txt"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			env := startPolicies(t, regoHeader+fmt.Sprintf("granted if { input.resource.name == %s }", jsonString(t, tc.name)), 10*time.Second)

			p := newProxy(query, env.Client)
			rec := p.do(http.MethodPut, "/remote.php/dav/spaces/space/"+url.PathEscape(tc.name), nil)

			seen := env.Spy.calls()
			require.Len(t, seen, 1)
			assert.Equal(t, tc.name, seen[0].Request.GetEnvironment().GetResource().GetName(), "the name was altered on the wire")
			assert.Equal(t, http.StatusOK, rec.Code, "the policy did not see the name that was sent")
		})
	}
}

// ---------------------------------------------------------------------------
// P5 / P7 - decisions and error handling
// ---------------------------------------------------------------------------

// P5: the proxy turns the decision of the provider into the HTTP answer.
func TestP5_Interface_DecisionBecomesHTTPAnswer(t *testing.T) {
	env := startPolicies(t, regoHeader+`granted if { input.request.method == "GET" }`, 10*time.Second)

	t.Run("allow", func(t *testing.T) {
		p := newProxy(query, env.Client)
		rec := p.do(http.MethodGet, "/doc.txt", nil)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.True(t, p.nextCalled)
	})

	t.Run("deny", func(t *testing.T) {
		p := newProxy(query, env.Client)
		rec := p.do(http.MethodDelete, "/doc.txt", nil)

		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.False(t, p.nextCalled, "a denied request must not reach the next handler")

		var body middleware.RequestDenied
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "deniedByPolicy", body.Error.Code)
		assert.Equal(t, middleware.DeniedMessage, body.Error.Message)
		assert.Equal(t, http.MethodDelete, body.Error.Innererror["method"])
	})

	// the provider recorded one allow and one deny, in order
	seen := env.Spy.calls()
	require.Len(t, seen, 2)
	assert.True(t, seen[0].Result)
	assert.False(t, seen[1].Result)
}

// P6: with no query configured the proxy must not call the provider at all.
func TestP6_Negative_NoQueryNoCall(t *testing.T) {
	env := startPolicies(t, regoAllow, 10*time.Second)

	p := newProxy("", env.Client)
	rec := p.do(http.MethodGet, "/doc.txt", nil)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, p.nextCalled)
	assert.Empty(t, env.Spy.calls(), "the provider was called although no query is configured")
}

// P7: a query naming a rule that does not exist denies (README of policies).
func TestP7_ErrorHandling_UnknownQueryDenies(t *testing.T) {
	env := startPolicies(t, regoAllow, 10*time.Second)

	p := newProxy("data.proxy.mistyped", env.Client)
	rec := p.do(http.MethodGet, "/doc.txt", nil)

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.False(t, p.nextCalled)

	seen := env.Spy.calls()
	require.Len(t, seen, 1)
	assert.NoError(t, seen[0].Err)
	assert.False(t, seen[0].Result)
}

// ---------------------------------------------------------------------------
// P8 / P9 / P10 - faults
// ---------------------------------------------------------------------------

// P8: fault on a party. The provider is down: the proxy must fail closed.
// The README says nothing about it: 500 and "never reach the next handler"
// are assumptions taken from the code (middleware/policies.go).
func TestP8_Fault_PolicyServiceIsDown(t *testing.T) {
	env := startPolicies(t, regoAllow, 10*time.Second)
	p := newProxy(query, env.Client)
	require.Equal(t, http.StatusOK, p.do(http.MethodGet, "/before.txt", nil).Code, "precondition: the provider answers")

	env.Stop()

	p = newProxy(query, env.Client)
	rec := p.do(http.MethodGet, "/after.txt", nil)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.False(t, p.nextCalled, "the request went through although the policy could not be evaluated")
}

// P9: fault that makes the engine exceed its timeout. README of policies:
// "Rules default to deny if the timeout was reached".
func TestP9_Fault_EngineTimeoutDenies(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer slow.Close()

	env := startPolicies(t, regoHeader+fmt.Sprintf(`
granted if {
	response := http.send({"method": "get", "url": %q, "timeout": "10s"})
	response.status_code == 200
}`, slow.URL), 200*time.Millisecond)

	p := newProxy(query, env.Client)
	rec := p.do(http.MethodGet, "/doc.txt", nil)

	seen := env.Spy.calls()
	require.Len(t, seen, 1)
	assert.False(t, seen[0].Result, "the engine must not grant after its timeout")
	assert.False(t, p.nextCalled, "the request must not pass")
	assert.Equal(t, http.StatusForbidden, rec.Code,
		"documented: deny on timeout; provider returned err=%v", seen[0].Err)
}

// P10a: a slow but timely provider does not break the interaction.
func TestP10a_Timing_SlowProviderWithinTheLimit(t *testing.T) {
	env := startPolicies(t, regoAllow, 10*time.Second)
	env.Spy.delay.Store(int64(2 * time.Second))

	p := newProxy(query, env.Client)
	started := time.Now()
	rec := p.do(http.MethodGet, "/doc.txt", nil)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.GreaterOrEqual(t, time.Since(started), 2*time.Second)
}

// P10b: a provider slower than the client timeout. The limit (30 s) is the
// default of the go-micro client (an assumption: the proxy sets none).
// It takes more than 30 s, so it only runs with SQ_SLOW_TESTS=1.
func TestP10b_Timing_ProviderBeyondTheLimit(t *testing.T) {
	if os.Getenv("SQ_SLOW_TESTS") == "" {
		t.Skip("slow test: set SQ_SLOW_TESTS=1")
	}
	env := startPolicies(t, regoAllow, 10*time.Second)
	env.Spy.delay.Store(int64(35 * time.Second))

	p := newProxy(query, env.Client)
	started := time.Now()
	rec := p.do(http.MethodGet, "/doc.txt", nil)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.False(t, p.nextCalled)
	assert.Less(t, time.Since(started), 33*time.Second, "the proxy waited longer than the client timeout")
}
