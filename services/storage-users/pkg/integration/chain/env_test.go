//go:build integration

package chain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Images. The image under test is built from this repository
// (make -C opencloud dev-docker, or run-it.sh); MinIO is built from its
// official source (testdata/minio/Dockerfile) because its published images can
// no longer be pulled.
var (
	imageUnderTest = envOr("OC_IT_IMAGE", "opencloudeu/opencloud:dev")
	minioImage     = envOr("OC_IT_MINIO_IMAGE", "opencloud-it/minio:7aac2a2")
	wiremockImage  = envOr("OC_IT_WIREMOCK_IMAGE", "docker.io/wiremock/wiremock:3.13.1")
	toxiproxyImage = envOr("OC_IT_TOXIPROXY_IMAGE", "ghcr.io/shopify/toxiproxy:2.12.0")
)

// K-SuM settings, the same in both steps: only the container behind the alias
// "minio" changes (U3 top-down: the stub and the real part share the alias).
const (
	s3AccessKey = "opencloud"
	s3SecretKey = "opencloud-secret-key"
	s3Region    = "default"
	s3Bucket    = "opencloud-bucket"

	natsAddr        = "nats:9233"
	settingsAddr    = "dns:///settings:9191"
	s3ProxyEndpoint = "http://s3proxy:8666" // Toxiproxy -> minio:9000
	startupTimeout  = 3 * time.Minute
)

// chain is one gateway + storage-users pair (the sub-structure under test).
// The suite has a main chain; some cases start a variant with a different
// configuration (IT-GSuM-03b, IT-GSuM-08). A variant uses its own service name,
// network aliases and mount id, so it never mixes with the main chain.
type chain struct {
	name        string // "" for the main chain
	suAlias     string // network alias of storage-users
	gwAlias     string // network alias of the gateway
	suService   string // registry name of storage-users
	mountID     string
	su, gw      *testcontainers.DockerContainer
	gwAddr      string // host:port of the gateway gRPC port, as seen from the test
	dataAddr    string // host:port of the storage-users data server, as seen from the test
	suGRPCAlias string // alias:port of storage-users gRPC, as seen inside the network
}

// suite is the ephemeral environment of one step (TestPaso1 or TestPaso2).
type suite struct {
	t        *testing.T
	ctx      context.Context
	step     string // "paso1" | "paso2"
	netName  string
	network  testcontainers.Network
	secrets  map[string]string
	mu       sync.Mutex
	started  []namedContainer
	nats     *testcontainers.DockerContainer
	settings *testcontainers.DockerContainer
	s3       *testcontainers.DockerContainer // WireMock (paso1) or MinIO (paso2), alias "minio"
	toxi     *testcontainers.DockerContainer
	s3Addr   string // host:port of the container behind "minio"
	toxiAPI  string // http://host:port of the Toxiproxy API
	main     *chain
}

type namedContainer struct {
	name string
	c    *testcontainers.DockerContainer
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// newSuite starts the infrastructure (network, NATS, settings stub), the part
// behind the alias "minio" (WireMock in paso1, MinIO in paso2), Toxiproxy and
// the main chain. Everything is removed when the test ends; if it failed, the
// logs of every container are saved first (evidence/<step>/).
func newSuite(t *testing.T, step string) *suite {
	t.Helper()
	ctx := context.Background()
	s := &suite{t: t, ctx: ctx, step: step}
	s.secrets = map[string]string{
		"OC_JWT_SECRET":             randomSecret(),
		"REVA_TRANSFER_SECRET":      randomSecret(),
		"OC_MACHINE_AUTH_API_KEY":   randomSecret(),
		"OC_SERVICE_ACCOUNT_ID":     uuid.NewString(),
		"OC_SERVICE_ACCOUNT_SECRET": randomSecret(),
	}
	requireImages(t, imageUnderTest, step)

	nw, err := testcontainers.GenericNetwork(ctx, testcontainers.GenericNetworkRequest{
		NetworkRequest: testcontainers.NetworkRequest{Name: "it-gsum-" + step + "-" + uuid.NewString()[:8], Driver: "bridge"},
	})
	if err != nil {
		t.Fatalf("create network: %v", err)
	}
	s.network = nw
	s.netName = nw.(*testcontainers.DockerNetwork).Name
	t.Cleanup(s.teardown)

	s.nats = s.start("nats", testcontainers.ContainerRequest{
		Image: imageUnderTest,
		Cmd:   []string{"nats", "server"},
		Env: map[string]string{
			"NATS_NATS_HOST": "0.0.0.0",
			"NATS_NATS_PORT": "9233",
			"OC_LOG_LEVEL":   "info",
		},
		WaitingFor: wait.ForLog("Server is ready").WithStartupTimeout(startupTimeout),
	}, "nats")

	s.settings = s.start("settings", testcontainers.ContainerRequest{
		Image:      imageUnderTest,
		Entrypoint: []string{"/usr/local/bin/permstub"},
		Files: []testcontainers.ContainerFile{{
			HostFilePath: permstubBinary(t), ContainerFilePath: "/usr/local/bin/permstub", FileMode: 0o755,
		}},
		WaitingFor: wait.ForLog("permstub listening").WithStartupTimeout(startupTimeout),
	}, "settings")

	switch step {
	case "paso1":
		s.s3 = s.start("wiremock", testcontainers.ContainerRequest{
			Image:        wiremockImage,
			Cmd:          []string{"--port", "9000", "--disable-banner"},
			ExposedPorts: []string{"9000/tcp"},
			WaitingFor:   wait.ForHTTP("/__admin/health").WithPort("9000/tcp").WithStartupTimeout(startupTimeout),
		}, "minio")
	default:
		s.s3 = s.start("minio", testcontainers.ContainerRequest{
			Image:        minioImage,
			Cmd:          []string{"server", "/data"},
			ExposedPorts: []string{"9000/tcp"},
			Env:          map[string]string{"MINIO_ROOT_USER": s3AccessKey, "MINIO_ROOT_PASSWORD": s3SecretKey},
			WaitingFor:   wait.ForHTTP("/minio/health/live").WithPort("9000/tcp").WithStartupTimeout(startupTimeout),
		}, "minio")
	}
	s.s3Addr = s.hostPort(s.s3, "9000/tcp")

	s.toxi = s.start("toxiproxy", testcontainers.ContainerRequest{
		Image:        toxiproxyImage,
		ExposedPorts: []string{"8474/tcp"},
		WaitingFor:   wait.ForHTTP("/version").WithPort("8474/tcp").WithStartupTimeout(startupTimeout),
	}, "s3proxy")
	s.toxiAPI = "http://" + s.hostPort(s.toxi, "8474/tcp")
	s.toxiproxy().createProxy(t, "s3", "0.0.0.0:8666", "minio:9000")

	if step == "paso1" {
		s.wiremock().programFromContract(t)
	} else {
		// K-10: the bucket must exist beforehand; storage-users does not create it.
		s.oracle().makeBucket(t, s3Bucket)
	}

	s.main = s.startChain("", nil, nil)
	return s
}

func randomSecret() string { return strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "") }

// requireImages fails early, with the command that fixes it, when an image is missing.
func requireImages(t *testing.T, image, step string) {
	t.Helper()
	provider, err := testcontainers.NewDockerProvider()
	if err != nil {
		t.Fatalf("container engine not reachable (set DOCKER_HOST, see run-it.sh): %v", err)
	}
	defer provider.Close()
	need := []string{image}
	if step == "paso2" {
		need = append(need, minioImage)
	}
	for _, img := range need {
		if _, err := provider.Client().ImageInspect(context.Background(), img); err != nil {
			t.Fatalf("image %s is not available locally: build it first with services/storage-users/pkg/integration/chain/run-it.sh images (%v)", img, err)
		}
	}
}

var (
	permstubOnce sync.Once
	permstubPath string
	permstubErr  error
)

// permstubBinary builds the settings stub for linux once per test binary.
func permstubBinary(t *testing.T) string {
	t.Helper()
	permstubOnce.Do(func() {
		dir, err := os.MkdirTemp("", "it-gsum-permstub-")
		if err != nil {
			permstubErr = err
			return
		}
		permstubPath = filepath.Join(dir, "permstub")
		cmd := exec.Command("go", "build", "-tags", "integration", "-o", permstubPath, "./permstub")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
		out, err := cmd.CombinedOutput()
		if err != nil {
			permstubErr = fmt.Errorf("build permstub: %v\n%s", err, out)
		}
	})
	if permstubErr != nil {
		t.Fatal(permstubErr)
	}
	return permstubPath
}

// start creates and starts a container attached to the suite network with the given aliases.
func (s *suite) start(name string, req testcontainers.ContainerRequest, aliases ...string) *testcontainers.DockerContainer {
	s.t.Helper()
	c, err := s.create(name, req, true, aliases...)
	if err != nil {
		s.t.Fatalf("start %s: %v", name, err)
	}
	return c
}

func (s *suite) create(name string, req testcontainers.ContainerRequest, started bool, aliases ...string) (*testcontainers.DockerContainer, error) {
	req.Networks = []string{s.netName}
	if len(aliases) > 0 {
		req.NetworkAliases = map[string][]string{s.netName: aliases}
	}
	gc, err := testcontainers.GenericContainer(s.ctx, testcontainers.GenericContainerRequest{ContainerRequest: req, Started: started})
	var c *testcontainers.DockerContainer
	if gc != nil {
		c = gc.(*testcontainers.DockerContainer)
		s.mu.Lock()
		s.started = append(s.started, namedContainer{name: name, c: c})
		s.mu.Unlock()
	}
	return c, err
}

func (s *suite) hostPort(c *testcontainers.DockerContainer, port string) string {
	s.t.Helper()
	host, err := c.Host(s.ctx)
	if err != nil {
		s.t.Fatalf("host: %v", err)
	}
	p, err := c.MappedPort(s.ctx, port)
	if err != nil {
		s.t.Fatalf("mapped port %s: %v", port, err)
	}
	return fmt.Sprintf("%s:%s", host, p.Port())
}

// commonEnv is shared by gateway and storage-users: secrets, registry and
// events in NATS (infrastructure) and synchronous uploads (OC_ASYNC_UPLOADS=false,
// postprocessing is out of scope).
func (s *suite) commonEnv(gwAlias string) map[string]string {
	env := map[string]string{
		"OC_LOG_LEVEL":           envOr("OC_IT_LOG_LEVEL", "info"),
		"OC_INSECURE":            "true",
		"OC_ASYNC_UPLOADS":       "false",
		"MICRO_REGISTRY":         "nats-js-kv",
		"MICRO_REGISTRY_ADDRESS": natsAddr,
		"OC_EVENTS_ENDPOINT":     natsAddr,
		"OC_CACHE_STORE_NODES":   natsAddr,
		// The gateway is always addressed directly, so a variant gateway never
		// answers for the main chain.
		"OC_REVA_GATEWAY":      "dns:///" + gwAlias + ":9142",
		"OC_GATEWAY_GRPC_ADDR": "dns:///" + gwAlias + ":9142",
	}
	for k, v := range s.secrets {
		env[k] = v
	}
	return env
}

// storageUsersEnv is the configuration of storage-users with the decomposeds3 driver.
func (s *suite) storageUsersEnv(ch *chain, overrides map[string]string) map[string]string {
	env := s.commonEnv(ch.gwAlias)
	for k, v := range map[string]string{
		"STORAGE_USERS_GRPC_ADDR":               "0.0.0.0:9157",
		"STORAGE_USERS_HTTP_ADDR":               "0.0.0.0:9158",
		"STORAGE_USERS_DEBUG_ADDR":              "0.0.0.0:9159",
		"STORAGE_USERS_DATA_SERVER_URL":         "http://" + ch.suAlias + ":9158/data",
		"STORAGE_USERS_MOUNT_ID":                ch.mountID,
		"STORAGE_USERS_PERMISSION_ENDPOINT":     settingsAddr,
		"STORAGE_USERS_DRIVER":                  "decomposeds3",
		"STORAGE_USERS_DECOMPOSEDS3_ENDPOINT":   s3ProxyEndpoint,
		"STORAGE_USERS_DECOMPOSEDS3_REGION":     s3Region,
		"STORAGE_USERS_DECOMPOSEDS3_BUCKET":     s3Bucket,
		"STORAGE_USERS_DECOMPOSEDS3_ACCESS_KEY": s3AccessKey,
		"STORAGE_USERS_DECOMPOSEDS3_SECRET_KEY": s3SecretKey,
		"STORAGE_USERS_EVENTS_NUM_CONSUMERS":    "1",
	} {
		env[k] = v
	}
	if ch.name != "" {
		env["STORAGE_USERS_SERVICE_NAME"] = "storage-users-" + ch.name
	}
	for k, v := range overrides {
		env[k] = v
	}
	return env
}

// storageRegistryJSON is the rule of the gateway's storage registry: personal
// and project spaces belong to storage-users (G-01).
func storageRegistryJSON(suService, mountID string) []byte {
	b, _ := json.Marshal(map[string]any{
		suService: map[string]any{
			"providerid": mountID,
			"spaces": map[string]any{
				"personal": map[string]any{"mount_point": "/users", "path_template": "/users/{{.Space.Owner.Id.OpaqueId}}"},
				"project":  map[string]any{"mount_point": "/projects", "path_template": "/projects/{{.Space.Name}}"},
			},
		},
	})
	return b
}

// startChain starts storage-users and then the gateway. name "" is the main chain.
// suOverrides change storage-users variables; registryRule, if not nil,
// replaces the gateway's storage registry rule.
func (s *suite) startChain(name string, suOverrides map[string]string, registryRule []byte) *chain {
	s.t.Helper()
	ch, err := s.tryStartChain(name, suOverrides, registryRule)
	if err != nil {
		s.t.Fatalf("start chain %q: %v", name, err)
	}
	return ch
}

func (s *suite) tryStartChain(name string, suOverrides map[string]string, registryRule []byte) (*chain, error) {
	ch := &chain{name: name, suAlias: "storage-users", gwAlias: "gateway", suService: "eu.opencloud.api.storage-users", mountID: uuid.NewString()}
	if name != "" {
		ch.suAlias += "-" + name
		ch.gwAlias += "-" + name
		ch.suService += "-" + name
	}
	ch.suGRPCAlias = ch.suAlias + ":9157"

	su, err := s.create(ch.suAlias, testcontainers.ContainerRequest{
		Image:        imageUnderTest,
		Cmd:          []string{"storage-users", "server"},
		Env:          s.storageUsersEnv(ch, suOverrides),
		ExposedPorts: []string{"9157/tcp", "9158/tcp", "9159/tcp"},
		WaitingFor:   wait.ForHTTP("/readyz").WithPort("9159/tcp").WithStartupTimeout(startupTimeout),
	}, true, ch.suAlias)
	ch.su = su
	if err != nil {
		return ch, fmt.Errorf("storage-users: %w", err)
	}
	ch.dataAddr = s.hostPort(su, "9158/tcp")

	if registryRule == nil {
		registryRule = storageRegistryJSON(ch.suService, ch.mountID)
	}
	gwEnv := s.commonEnv(ch.gwAlias)
	for k, v := range map[string]string{
		"GATEWAY_GRPC_ADDR":                    "0.0.0.0:9142",
		"GATEWAY_DEBUG_ADDR":                   "0.0.0.0:9143",
		"GATEWAY_STORAGE_USERS_MOUNT_ID":       ch.mountID,
		"GATEWAY_STORAGE_REGISTRY_CONFIG_JSON": "/tmp/it-storage-registry.json",
		"GATEWAY_PERMISSIONS_ENDPOINT":         settingsAddr,
	} {
		gwEnv[k] = v
	}
	gw, err := s.create(ch.gwAlias, testcontainers.ContainerRequest{
		Image:        imageUnderTest,
		Cmd:          []string{"gateway", "server"},
		Env:          gwEnv,
		ExposedPorts: []string{"9142/tcp", "9143/tcp"},
		Files: []testcontainers.ContainerFile{{
			Reader: bytes.NewReader(registryRule), ContainerFilePath: "/tmp/it-storage-registry.json", FileMode: 0o644,
		}},
		WaitingFor: wait.ForHTTP("/readyz").WithPort("9143/tcp").WithStartupTimeout(startupTimeout),
	}, true, ch.gwAlias)
	ch.gw = gw
	if err != nil {
		return ch, fmt.Errorf("gateway: %w", err)
	}
	ch.gwAddr = s.hostPort(gw, "9142/tcp")
	return ch, nil
}

// stopChain removes a variant chain.
func (s *suite) stopChain(ch *chain) {
	for _, c := range []*testcontainers.DockerContainer{ch.gw, ch.su} {
		if c != nil {
			_ = c.Terminate(s.ctx)
		}
	}
}

// execIn runs a command inside a container and returns its exit code and output.
func (s *suite) execIn(c *testcontainers.DockerContainer, cmd ...string) (int, string, error) {
	code, r, err := c.Exec(s.ctx, cmd, tcexec.Multiplexed())
	if err != nil {
		return code, "", err
	}
	out, _ := io.ReadAll(r)
	return code, string(out), nil
}

// logsOf returns the full log of a container.
func (s *suite) logsOf(c *testcontainers.DockerContainer) string {
	rc, err := c.Logs(s.ctx)
	if err != nil {
		return fmt.Sprintf("<no logs: %v>", err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	return string(b)
}

// stopContainer stops a part of the environment (fault injection: a party that fails).
func (s *suite) stopContainer(c *testcontainers.DockerContainer) {
	s.t.Helper()
	timeout := 10 * time.Second
	if err := c.Stop(s.ctx, &timeout); err != nil {
		s.t.Fatalf("stop container: %v", err)
	}
}

// startContainer starts a stopped part again and waits for its wait strategy.
func (s *suite) startContainer(c *testcontainers.DockerContainer) {
	s.t.Helper()
	if err := c.Start(s.ctx); err != nil {
		s.t.Fatalf("start container: %v", err)
	}
}

// waitHTTP polls an URL until it answers 200 or the timeout expires.
func waitHTTP(url string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		res, err := http.Get(url)
		if err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("%s not ready after %s", url, timeout)
}

// teardown saves evidence if the step failed (or OC_IT_KEEP_LOGS=1) and removes everything.
func (s *suite) teardown() {
	s.mu.Lock()
	started := append([]namedContainer(nil), s.started...)
	s.mu.Unlock()

	if s.t.Failed() || os.Getenv("OC_IT_KEEP_LOGS") == "1" {
		dir := filepath.Join("evidence", s.step)
		if err := os.MkdirAll(dir, 0o755); err == nil {
			for _, nc := range started {
				_ = os.WriteFile(filepath.Join(dir, nc.name+".log"), []byte(s.logsOf(nc.c)), 0o644)
			}
			if s.step == "paso1" && s.s3 != nil {
				if j, err := s.wiremock().rawJournal(); err == nil {
					_ = os.WriteFile(filepath.Join(dir, "wiremock-journal.json"), j, 0o644)
				}
			}
			s.t.Logf("evidence saved in %s", dir)
		}
	}
	for i := len(started) - 1; i >= 0; i-- {
		_ = started[i].c.Terminate(s.ctx)
	}
	if s.network != nil {
		_ = s.network.Remove(s.ctx)
	}
}
