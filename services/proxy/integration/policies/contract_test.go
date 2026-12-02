package policiesit

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go-micro.dev/v4/client"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	policiesPG "github.com/opencloud-eu/opencloud/protogen/gen/opencloud/services/policies/v0"
)

// The contract is consumer driven: the proxy states the interactions it
// depends on, and each side is verified without the other.
//
//	Consumer (P11a): the provider is a stub that answers what the contract says;
//	                 the proxy must send exactly the request in the contract.
//	Provider (P11b): the request in the contract is replayed against the real
//	                 provider, after building the state it requires.

type contractFile struct {
	Interactions []interaction `json:"interactions"`
}

type interaction struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	State       string `json:"state"`
	Trigger     struct {
		Method string `json:"method"`
		Path   string `json:"path"`
		User   *struct {
			ID          string   `json:"id"`
			Username    string   `json:"username"`
			Mail        string   `json:"mail"`
			DisplayName string   `json:"display_name"`
			Groups      []string `json:"groups"`
		} `json:"user"`
	} `json:"trigger"`
	Request  json.RawMessage `json:"request"` // an EvaluateRequest, in protojson
	Response struct {
		Result bool `json:"result"`
	} `json:"response"`
}

// states: each provider state of the contract, built as the rego the provider loads.
var states = map[string]string{
	"policy grants GET": regoHeader + `granted if { input.request.method == "GET" }`,
}

func loadContract(t *testing.T) []interaction {
	t.Helper()
	data, err := os.ReadFile("contracts/policies-evaluate.json")
	require.NoError(t, err)
	var c contractFile
	require.NoError(t, json.Unmarshal(data, &c))
	require.NotEmpty(t, c.Interactions)
	return c.Interactions
}

func (i interaction) evaluateRequest(t *testing.T) *policiesPG.EvaluateRequest {
	t.Helper()
	req := &policiesPG.EvaluateRequest{}
	require.NoError(t, protojson.Unmarshal(i.Request, req))
	return req
}

// stubProvider is the provider as the consumer side of the contract sees it.
type stubProvider struct {
	result bool
	got    *policiesPG.EvaluateRequest
}

func (s *stubProvider) Evaluate(_ context.Context, in *policiesPG.EvaluateRequest, _ ...client.CallOption) (*policiesPG.EvaluateResponse, error) {
	s.got = proto.Clone(in).(*policiesPG.EvaluateRequest)
	return &policiesPG.EvaluateResponse{Result: s.result}, nil
}

// P11a: consumer side. No real provider is involved.
func TestP11a_Contract_ConsumerSide(t *testing.T) {
	for _, it := range loadContract(t) {
		t.Run(it.ID, func(t *testing.T) {
			want := it.evaluateRequest(t)
			stub := &stubProvider{result: it.Response.Result}
			p := newProxy(query, stub)

			var user *userpb.User
			if u := it.Trigger.User; u != nil {
				user = &userpb.User{
					Id: &userpb.UserId{OpaqueId: u.ID}, Username: u.Username, Mail: u.Mail,
					DisplayName: u.DisplayName, Groups: u.Groups,
				}
			}
			rec := p.do(it.Trigger.Method, it.Trigger.Path, user)

			require.NotNil(t, stub.got, "%s: the proxy did not call the provider", it.Description)
			assert.True(t, proto.Equal(want, stub.got), "%s\nwant: %s\n got: %s",
				it.Description, protojson.Format(want), protojson.Format(stub.got))

			if it.Response.Result {
				assert.Equal(t, http.StatusOK, rec.Code)
				assert.True(t, p.nextCalled)
			} else {
				assert.Equal(t, http.StatusForbidden, rec.Code)
				assert.False(t, p.nextCalled)
			}
		})
	}
}

// P11b: provider side. No proxy is involved: the request of the contract is
// sent with the same client the proxy uses.
func TestP11b_Contract_ProviderSide(t *testing.T) {
	for _, it := range loadContract(t) {
		t.Run(it.ID, func(t *testing.T) {
			rego, ok := states[it.State]
			require.True(t, ok, "unknown provider state %q", it.State)

			env := startPolicies(t, rego, 10*time.Second)
			rsp, err := env.Client.Evaluate(context.Background(), it.evaluateRequest(t))

			require.NoError(t, err, it.Description)
			assert.Equal(t, it.Response.Result, rsp.GetResult(), it.Description)
		})
	}
}
