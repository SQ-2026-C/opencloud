package policiesit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	revactx "github.com/opencloud-eu/reva/v3/pkg/ctx"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace/noop"
	"google.golang.org/protobuf/proto"

	"github.com/opencloud-eu/opencloud/pkg/log"
	ocmetrics "github.com/opencloud-eu/opencloud/pkg/metrics"
	"github.com/opencloud-eu/opencloud/pkg/registry"
	ocgrpc "github.com/opencloud-eu/opencloud/pkg/service/grpc"
	policiesPG "github.com/opencloud-eu/opencloud/protogen/gen/opencloud/services/policies/v0"
	"github.com/opencloud-eu/opencloud/services/policies/pkg/config"
	"github.com/opencloud-eu/opencloud/services/policies/pkg/config/defaults"
	"github.com/opencloud-eu/opencloud/services/policies/pkg/engine/opa"
	"github.com/opencloud-eu/opencloud/services/policies/pkg/metrics"
	svcGRPC "github.com/opencloud-eu/opencloud/services/policies/pkg/service/grpc"
	"github.com/opencloud-eu/opencloud/services/proxy/pkg/middleware"
)

// proxyPoliciesService is the name under which the proxy looks the provider up.
// Source: services/proxy/pkg/command/server.go (NewPoliciesProviderService).
const proxyPoliciesService = "eu.opencloud.api.policies"

const (
	// query is the complete rule the proxy asks for (PROXY_POLICIES_QUERY).
	query = "data.proxy.granted"

	regoHeader = "package proxy\nimport future.keywords.if\ndefault granted := false\n"
	regoAllow  = "package proxy\ndefault granted := true\n"
)

func TestMain(m *testing.M) {
	// The registry is a process-wide singleton read on first use: it must be
	// chosen before any test touches it. "memory" keeps everything in this
	// process, so no external NATS is needed.
	if err := os.Setenv("MICRO_REGISTRY", "memory"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// observed is what the provider saw on its side of the connector.
type observed struct {
	Request *policiesPG.EvaluateRequest
	Result  bool
	Err     error
}

// spy wraps the REAL handler of the policies service. It does not replace its
// behavior: it records what crossed the connector (the oracle on the other
// side of it) and can delay the answer (fault injection on the provider).
type spy struct {
	inner policiesPG.PoliciesProviderHandler
	delay atomic.Int64 // nanoseconds
	mu    sync.Mutex
	seen  []observed
}

func (s *spy) Evaluate(ctx context.Context, in *policiesPG.EvaluateRequest, out *policiesPG.EvaluateResponse) error {
	if d := time.Duration(s.delay.Load()); d > 0 {
		time.Sleep(d)
	}
	err := s.inner.Evaluate(ctx, in, out)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, observed{
		Request: proto.Clone(in).(*policiesPG.EvaluateRequest),
		Result:  out.GetResult(),
		Err:     err,
	})
	return err
}

func (s *spy) calls() []observed {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]observed(nil), s.seen...)
}

// policiesEnv is one ephemeral instance of the provider and the client the
// proxy uses to reach it.
type policiesEnv struct {
	Client      policiesPG.PoliciesProviderService // built like the proxy builds it
	Spy         *spy
	ServiceName string // name under which the provider registered itself
	stopOnce    sync.Once
	stopFn      func()
}

// Stop shuts the provider down (fault: a party that fails). It is idempotent.
func (e *policiesEnv) Stop() { e.stopOnce.Do(e.stopFn) }

// startPolicies starts the real policies service with the given rego source
// and engine timeout, on a random port, and waits until it is registered.
func startPolicies(t *testing.T, rego string, engineTimeout time.Duration) *policiesEnv {
	t.Helper()

	// Isolation: own rego files, own metrics registry, own port, own instance.
	file := filepath.Join(t.TempDir(), "proxy.rego")
	require.NoError(t, os.WriteFile(file, []byte(rego), 0o600))

	cfg := defaults.DefaultConfig()
	logger := log.NewLogger(log.Name(cfg.Service.Name), log.Level("error"))

	engine, err := opa.NewOPA(engineTimeout, logger, config.Engine{Policies: []string{file}}, map[string]func() string{})
	require.NoError(t, err)

	m, err := metrics.New(ocmetrics.NewLoggingPrometheusRegisterer(prometheus.NewRegistry(), &logger), &logger)
	require.NoError(t, err)

	provider, err := svcGRPC.New(engine, m)
	require.NoError(t, err)
	probe := &spy{inner: provider}

	traceProvider := noop.NewTracerProvider()
	ctx, cancel := context.WithCancel(context.Background())

	serverClient, err := ocgrpc.NewClient(ocgrpc.WithTraceProvider(traceProvider))
	require.NoError(t, err)
	svc, err := ocgrpc.NewServiceWithClient(
		serverClient,
		ocgrpc.Logger(logger),
		ocgrpc.Name(cfg.Service.Name),
		ocgrpc.Namespace(cfg.GRPC.Namespace),
		ocgrpc.Address("127.0.0.1:0"), // a random free port
		ocgrpc.Context(ctx),
		ocgrpc.TraceProvider(traceProvider),
	)
	require.NoError(t, err)
	require.NoError(t, policiesPG.RegisterPoliciesProviderHandler(svc.Server(), probe))

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = svc.Run()
	}()

	env := &policiesEnv{
		Spy:         probe,
		ServiceName: cfg.GRPC.Namespace + "." + cfg.Service.Name,
		stopFn: func() {
			cancel()
			<-done
		},
	}
	t.Cleanup(env.Stop)

	waitRegistered(t, env.ServiceName)

	// The client of the proxy: same constructor, same registry, same name.
	proxyClient, err := ocgrpc.NewClient(ocgrpc.WithTraceProvider(traceProvider))
	require.NoError(t, err)
	env.Client = policiesPG.NewPoliciesProviderService(proxyPoliciesService, proxyClient)

	return env
}

func waitRegistered(t *testing.T, name string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		services, err := registry.GetRegistry().GetService(name)
		if err == nil && len(services) > 0 && len(services[0].Nodes) > 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%q was not registered within 10s", name)
}

// proxyUnderTest is the real policies middleware of the proxy in front of a
// handler that only records whether it was reached.
type proxyUnderTest struct {
	handler    http.Handler
	nextCalled bool
}

func newProxy(q string, client policiesPG.PoliciesProviderService) *proxyUnderTest {
	p := &proxyUnderTest{}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		p.nextCalled = true
		w.WriteHeader(http.StatusOK)
	})
	p.handler = middleware.Policies(q, middleware.PoliciesProviderService(client))(next)
	return p
}

// do is the driver: it plays the role of the caller above the proxy.
func (p *proxyUnderTest) do(method, target string, user *userpb.User) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	if user != nil {
		req = req.WithContext(revactx.ContextSetUser(req.Context(), user))
	}
	rec := httptest.NewRecorder()
	p.handler.ServeHTTP(rec, req)
	return rec
}
