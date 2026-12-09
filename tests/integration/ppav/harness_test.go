//go:build integration

// Package ppav holds the integration tests of the sub-structure
//
//	postprocessing <-> NATS (JetStream + KV) <-> antivirus <-> ClamAV
//
// The services under test run in-process with their real code. NATS and ClamAV are real
// servers started by the CI job (.github/workflows/integration-ppav.yml); their addresses
// arrive through environment variables, nothing is hard-coded. The only substituted parties
// are outside the sub-structure: the storage the antivirus downloads from (stubStorage) and,
// for fault injection, a TCP proxy between antivirus and ClamAV (clamProxy).
package ppav

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/opencloud-eu/reva/v3/pkg/events"
	"github.com/opencloud-eu/reva/v3/pkg/events/stream"
	"github.com/opencloud-eu/reva/v3/pkg/store"
	microevents "go-micro.dev/v4/events"
	microstore "go-micro.dev/v4/store"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/opencloud-eu/opencloud/pkg/log"
	avdefaults "github.com/opencloud-eu/opencloud/services/antivirus/pkg/config/defaults"
	avservice "github.com/opencloud-eu/opencloud/services/antivirus/pkg/service"
	ppdefaults "github.com/opencloud-eu/opencloud/services/postprocessing/pkg/config/defaults"
	ppservice "github.com/opencloud-eu/opencloud/services/postprocessing/pkg/service"
)

const (
	// envNATS is the address (host:port) of the NATS server with JetStream enabled.
	envNATS = "PPAV_NATS_ADDR"
	// envClamAV is the address (host:port) of the clamd TCP socket.
	envClamAV = "PPAV_CLAMAV_ADDR"

	eventTimeout = 30 * time.Second
	// clamavScanTimeout is the antivirus scan timeout used in the tests, short so the
	// "ClamAV does not answer" fault finishes quickly.
	clamavScanTimeout = 3 * time.Second
	// maxScanSize is the antivirus max scan size used in the tests (partial mode).
	maxScanSize = 1024
	// ppRetryBackoff is the base of the postprocessing retry backoff used in the tests.
	ppRetryBackoff = 500 * time.Millisecond
	ppMaxRetries   = 3
	ppStoreDB      = "postprocessing"
)

// eicar is the standard antivirus test file. Every scanner reports it as infected.
var eicar = []byte(`X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*`)

// Event type names as they travel in the "eventtype" metadata of a message.
var (
	typeBytesReceived  = typeName(events.BytesReceived{})
	typeStartStep      = typeName(events.StartPostprocessingStep{})
	typeStepFinished   = typeName(events.PostprocessingStepFinished{})
	typePPFinished     = typeName(events.PostprocessingFinished{})
	typePPRetry        = typeName(events.PostprocessingRetry{})
	typeUploadReady    = typeName(events.UploadReady{})
	quietPeriod        = 4 * time.Second // how long "nothing happens" is observed
	testLogger         = log.NewLogger(log.Level(logLevel()), log.Name("ppav"))
	tracer             = noop.NewTracerProvider()
	errNoMatchingEvent = fmt.Errorf("no matching event")
)

func typeName(v any) string { return reflect.TypeOf(v).String() }

func logLevel() string {
	if l := os.Getenv("PPAV_LOG_LEVEL"); l != "" {
		return l
	}
	return "error"
}

func requireEnv(t testing.TB, key string) string {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Fatalf("%s is not set: the integration tests need the environment created by the CI job", key)
	}
	return v
}

// ---------------------------------------------------------------------------------------
// bus: the spy that records every message on the NATS main queue, and the driver that
// publishes into it.
// ---------------------------------------------------------------------------------------

// busEvent is one message seen on the bus, with its raw JSON payload.
type busEvent struct {
	Type string
	Raw  []byte
	At   time.Time
}

// uploadID returns the UploadID field of the payload, "" when it has none.
func (e busEvent) uploadID() string {
	var v struct{ UploadID string }
	_ = json.Unmarshal(e.Raw, &v)
	return v.UploadID
}

// decode unmarshals the payload into out.
func (e busEvent) decode(t testing.TB, out any) {
	t.Helper()
	if err := json.Unmarshal(e.Raw, out); err != nil {
		t.Fatalf("cannot decode %s payload %s: %v", e.Type, e.Raw, err)
	}
}

type bus struct {
	stream events.Stream
	mu     sync.Mutex
	seen   []busEvent
}

// newBus connects to NATS as an independent party. It consumes the main queue with its own
// durable consumer, so it sees every message published after it started without taking it
// away from the services.
func newBus(t testing.TB, natsAddr string) *bus {
	t.Helper()
	name := "ppav-spy-" + uuid.NewString()
	s, err := stream.NatsFromConfig(name, false, stream.NatsConfig{Endpoint: natsAddr, Cluster: "opencloud-cluster"})
	if err != nil {
		t.Fatalf("connectivity: the spy cannot connect to NATS at %s: %v", natsAddr, err)
	}
	ch, err := events.ConsumeAllWithOptions(s, events.ConsumeOptions{Group: name, AutoAck: true})
	if err != nil {
		t.Fatalf("connectivity: the spy cannot consume the main queue: %v", err)
	}
	b := &bus{stream: s}
	go func() {
		for e := range ch {
			raw, _ := e.Event.([]byte)
			b.mu.Lock()
			b.seen = append(b.seen, busEvent{Type: e.Type, Raw: raw, At: time.Now()})
			b.mu.Unlock()
		}
	}()
	return b
}

// publish sends an event exactly the way the services do (events.Publish).
func (b *bus) publish(t testing.TB, ev any) {
	t.Helper()
	if err := events.Publish(context.Background(), b.stream, ev); err != nil {
		t.Fatalf("cannot publish %T: %v", ev, err)
	}
}

// publishRaw sends a hand-written JSON payload as an event of the given type, bypassing the
// Go structs. It is used by the consumer side of the contract test.
func (b *bus) publishRaw(t testing.TB, eventType string, payload []byte) {
	t.Helper()
	err := b.stream.Publish(events.MainQueueName, json.RawMessage(payload), microevents.WithMetadata(map[string]string{
		events.MetadatakeyEventType: eventType,
		events.MetadatakeyEventID:   uuid.NewString(),
	}))
	if err != nil {
		t.Fatalf("cannot publish raw %s: %v", eventType, err)
	}
}

func (b *bus) snapshot() []busEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]busEvent(nil), b.seen...)
}

// find returns the first event of the given type for the given upload that satisfies match
// (match may be nil).
func (b *bus) find(eventType, uploadID string, match func(busEvent) bool) (busEvent, error) {
	for _, e := range b.snapshot() {
		if e.Type == eventType && e.uploadID() == uploadID && (match == nil || match(e)) {
			return e, nil
		}
	}
	return busEvent{}, errNoMatchingEvent
}

// waitFor waits until an event of the given type for the given upload is seen.
func (b *bus) waitFor(t testing.TB, eventType, uploadID string, match func(busEvent) bool) busEvent {
	t.Helper()
	deadline := time.Now().Add(eventTimeout)
	for time.Now().Before(deadline) {
		if e, err := b.find(eventType, uploadID, match); err == nil {
			return e
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("no %s for upload %s within %s; events of that upload: %s", eventType, uploadID, eventTimeout, b.describe(uploadID))
	return busEvent{}
}

// expectNone asserts that no event of the given type for the upload shows up during the
// quiet period.
func (b *bus) expectNone(t testing.TB, eventType, uploadID string) {
	t.Helper()
	time.Sleep(quietPeriod)
	if e, err := b.find(eventType, uploadID, nil); err == nil {
		t.Fatalf("unexpected %s for upload %s: %s", eventType, uploadID, e.Raw)
	}
}

// count returns how many events of the given type the upload has.
func (b *bus) count(eventType, uploadID string) int {
	n := 0
	for _, e := range b.snapshot() {
		if e.Type == eventType && e.uploadID() == uploadID {
			n++
		}
	}
	return n
}

// trail returns the sequence of event types seen for an upload.
func (b *bus) trail(uploadID string) []string {
	var out []string
	for _, e := range b.snapshot() {
		if e.uploadID() == uploadID {
			out = append(out, e.Type)
		}
	}
	return out
}

func (b *bus) describe(uploadID string) string {
	return "[" + strings.Join(b.trail(uploadID), " -> ") + "]"
}

// ---------------------------------------------------------------------------------------
// stubStorage: the data gateway the antivirus downloads the file from. It is outside the
// sub-structure, so it is substituted; it also records every request it gets (spy).
// ---------------------------------------------------------------------------------------

type storageRequest struct {
	Method string
	Path   string
	Range  string
}

type stubFile struct {
	content   []byte
	failFirst int // answer 500 to the first failFirst requests
}

type stubStorage struct {
	srv      *httptest.Server
	mu       sync.Mutex
	files    map[string]*stubFile
	requests []storageRequest
}

func newStubStorage(t testing.TB) *stubStorage {
	s := &stubStorage{files: map[string]*stubFile{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

// put registers a file and returns the URL it can be downloaded from.
func (s *stubStorage) put(uploadID string, content []byte, failFirst int) string {
	path := "/data/" + uploadID
	s.mu.Lock()
	s.files[path] = &stubFile{content: content, failFirst: failFirst}
	s.mu.Unlock()
	return s.srv.URL + path
}

func (s *stubStorage) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, storageRequest{Method: r.Method, Path: r.URL.Path, Range: r.Header.Get("Range")})
	f, ok := s.files[r.URL.Path]
	fail := ok && f.failFirst > 0
	if fail {
		f.failFirst--
	}
	s.mu.Unlock()

	switch {
	case !ok:
		http.NotFound(w, r)
		return
	case fail:
		http.Error(w, "injected storage failure", http.StatusInternalServerError)
		return
	}

	content := f.content
	if rng := r.Header.Get("Range"); rng != "" {
		// only "bytes=0-N" is used by the antivirus
		end, err := strconv.Atoi(strings.TrimPrefix(rng, "bytes=0-"))
		if err == nil && end+1 < len(content) {
			content = content[:end+1]
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(content)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	_, _ = w.Write(content)
}

// requestsFor returns the requests received for an upload.
func (s *stubStorage) requestsFor(uploadID string) []storageRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []storageRequest
	for _, r := range s.requests {
		if r.Path == "/data/"+uploadID {
			out = append(out, r)
		}
	}
	return out
}

// ---------------------------------------------------------------------------------------
// clamProxy: a TCP proxy between antivirus and the real ClamAV, used to inject faults on
// that connector (in the spirit of Toxiproxy).
// ---------------------------------------------------------------------------------------

type proxyMode int32

const (
	modePass      proxyMode = iota // forward to the real ClamAV
	modeBlackhole                  // accept and read, never answer (a party that does not answer)
	modeDrop                       // close the connection right away (a dropped connection)
)

type clamProxy struct {
	ln     net.Listener
	target string
	mode   atomic.Int32
	conns  atomic.Int64
}

func newClamProxy(t testing.TB, target string) *clamProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("cannot start clamav proxy: %v", err)
	}
	p := &clamProxy{ln: ln, target: target}
	t.Cleanup(func() { _ = ln.Close() })
	go p.accept()
	return p
}

// socket is the value for ANTIVIRUS_CLAMAV_SOCKET.
func (p *clamProxy) socket() string { return "tcp://" + p.ln.Addr().String() }

func (p *clamProxy) set(m proxyMode) { p.mode.Store(int32(m)) }

func (p *clamProxy) accept() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.conns.Add(1)
		go p.handle(c)
	}
}

func (p *clamProxy) handle(c net.Conn) {
	switch proxyMode(p.mode.Load()) {
	case modeDrop:
		_ = c.Close()
	case modeBlackhole:
		_, _ = io.Copy(io.Discard, c)
		_ = c.Close()
	default:
		up, err := net.DialTimeout("tcp", p.target, 5*time.Second)
		if err != nil {
			_ = c.Close()
			return
		}
		go func() {
			_, _ = io.Copy(up, c)
			if tc, ok := up.(*net.TCPConn); ok {
				_ = tc.CloseWrite()
			}
		}()
		_, _ = io.Copy(c, up)
		_ = up.Close()
		_ = c.Close()
	}
}

// ---------------------------------------------------------------------------------------
// The real components.
// ---------------------------------------------------------------------------------------

// newPPStore opens the nats-js-kv store with the same settings the postprocessing service
// uses. The tests open their own client to observe the data store side of the connector.
func newPPStore(natsAddr string) microstore.Store {
	return store.Create(
		store.Store(store.TypeNatsJSKV),
		store.TTL(time.Hour),
		microstore.Nodes(natsAddr),
		microstore.Database(ppStoreDB),
		microstore.Table(""),
	)
}

// startPostprocessing starts the real postprocessing service against the real NATS.
func startPostprocessing(t testing.TB, natsAddr string, steps ...string) {
	t.Helper()
	cfg := ppdefaults.FullDefaultConfig()
	cfg.Postprocessing.Events.Endpoint = natsAddr
	cfg.Postprocessing.Steps = steps
	cfg.Postprocessing.RetryBackoffDuration = ppRetryBackoff
	cfg.Postprocessing.MaxRetries = ppMaxRetries
	cfg.Store.Nodes = []string{natsAddr}

	ctx, cancel := context.WithCancel(context.Background())
	svc, err := ppservice.NewPostprocessingService(ctx, testLogger, newPPStore(natsAddr), tracer, cfg)
	if err != nil {
		cancel()
		t.Fatalf("connectivity: postprocessing cannot connect to NATS at %s: %v", natsAddr, err)
	}
	go func() { _ = svc.Run() }()
	t.Cleanup(func() { svc.Close(); cancel() })
}

// startAntivirus starts the real antivirus service against the real NATS, talking to ClamAV
// through the given socket. clamd needs a while to load its signatures, so the start is
// retried until clamd answers the PING antivirus sends on start.
func startAntivirus(t testing.TB, natsAddr, clamSocket string) {
	t.Helper()
	cfg := avdefaults.FullDefaultConfig()
	cfg.Events.Endpoint = natsAddr
	cfg.Workers = 2
	cfg.InfectedFileHandling = string(events.PPOutcomeDelete)
	cfg.MaxScanSize = strconv.Itoa(maxScanSize)
	cfg.Scanner.ClamAV.Socket = clamSocket
	cfg.Scanner.ClamAV.Timeout = clamavScanTimeout

	var (
		av  avservice.Antivirus
		err error
	)
	deadline := time.Now().Add(5 * time.Minute)
	for {
		av, err = avservice.NewAntivirus(cfg, testLogger, tracer)
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		t.Fatalf("connectivity: antivirus cannot reach ClamAV at %s: %v", clamSocket, err)
	}
	go func() { _ = av.Run() }()
	t.Cleanup(av.Close)
	// give the antivirus consumer time to attach to the main queue (it only gets new messages)
	time.Sleep(time.Second)
}

// newUploadID gives each test case its own upload, which is how test data are isolated:
// every oracle filters the bus, the store and the stub storage by this id.
func newUploadID(tc string) string { return tc + "-" + uuid.NewString() }

// waitUntil polls cond until it holds or eventTimeout passes.
func waitUntil(t testing.TB, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(eventTimeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for: %s", eventTimeout, what)
}

// asVirusscanResult converts the generic Result of a PostprocessingStepFinished, decoded
// from JSON as a map, into a VirusscanResult.
func asVirusscanResult(v any) (events.VirusscanResult, bool) {
	if r, ok := v.(events.VirusscanResult); ok {
		return r, true
	}
	b, err := json.Marshal(v)
	if err != nil {
		return events.VirusscanResult{}, false
	}
	var r events.VirusscanResult
	return r, json.Unmarshal(b, &r) == nil
}
