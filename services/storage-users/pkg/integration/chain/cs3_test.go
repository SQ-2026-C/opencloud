//go:build integration

package chain

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	types "github.com/cs3org/go-cs3apis/cs3/types/v1beta1"
	"github.com/google/uuid"
	"github.com/opencloud-eu/reva/v3/pkg/auth/scope"
	ctxpkg "github.com/opencloud-eu/reva/v3/pkg/ctx"
	"github.com/opencloud-eu/reva/v3/pkg/token/manager/jwt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// client plays the role of frontend/ocdav: it talks CS3 to the gateway with
// a token signed by the test (in place of the authentication services) and
// moves bytes through the data server URL that the gateway hands out (the data server of storage-users).
type client struct {
	t     testing.TB
	ch    *chain
	gw    gateway.GatewayAPIClient
	conn  *grpc.ClientConn
	user  *userpb.User
	token string
	space *provider.StorageSpace
}

// newClient creates a fictitious user with a random id and signs its token
// with OC_JWT_SECRET. Every test uses its own user, hence its own personal
// space and its own key prefix in the bucket (data isolation).
func (s *suite) newClient(t testing.TB, ch *chain) *client {
	t.Helper()
	id := uuid.NewString()
	u := &userpb.User{
		Id:          &userpb.UserId{Idp: "https://idp.it-gsum.test", OpaqueId: id, Type: userpb.UserType_USER_TYPE_PRIMARY},
		Username:    "it-" + id[:8],
		Mail:        "it-" + id[:8] + "@it-gsum.test",
		DisplayName: "IT GSuM " + id[:8],
	}
	mgr, err := jwt.New(map[string]any{"secret": s.secrets["OC_JWT_SECRET"], "expires": int64(3600)})
	if err != nil {
		t.Fatalf("token manager: %v", err)
	}
	scopes, err := scope.AddOwnerScope(nil)
	if err != nil {
		t.Fatalf("owner scope: %v", err)
	}
	tkn, err := mgr.MintToken(context.Background(), u, scopes)
	if err != nil {
		t.Fatalf("mint token: %v", err)
	}
	conn, err := grpc.NewClient(ch.gwAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc client: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return &client{t: t, ch: ch, gw: gateway.NewGatewayAPIClient(conn), conn: conn, user: u, token: tkn}
}

// ctx returns a context with the user's token and a deadline.
func (c *client) ctx(timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	return metadata.AppendToOutgoingContext(ctx, ctxpkg.TokenHeader, c.token), cancel
}

// createPersonalSpace creates the user's personal space through the gateway.
func (c *client) createPersonalSpace() (*provider.CreateStorageSpaceResponse, error) {
	ctx, cancel := c.ctx(time.Minute)
	defer cancel()
	res, err := c.gw.CreateStorageSpace(ctx, &provider.CreateStorageSpaceRequest{
		Type:  "personal",
		Owner: c.user,
		Name:  c.user.DisplayName,
	})
	if err == nil && res.GetStatus().GetCode() == rpc.Code_CODE_OK {
		c.space = res.GetStorageSpace()
	}
	return res, err
}

// mustSpace creates the personal space or fails the test.
// on returns the same client bound to t, so that its must* helpers fail the
// subtest that calls them. Failing the parent from a subtest stops the
// remaining subtests (that hid IT-GSuM-11/16MiB+1 when DI-6 was injected).
func (c *client) on(t testing.TB) *client {
	cc := *c
	cc.t = t
	return &cc
}

func (c *client) mustSpace() *provider.StorageSpace {
	c.t.Helper()
	res, err := c.createPersonalSpace()
	if err != nil || res.GetStatus().GetCode() != rpc.Code_CODE_OK {
		c.t.Fatalf("CreateStorageSpace: err=%v status=%v", err, res.GetStatus())
	}
	return c.space
}

func (c *client) rootRef() *provider.Reference {
	return &provider.Reference{ResourceId: c.space.GetRoot(), Path: "."}
}

func (c *client) fileRef(name string) *provider.Reference {
	return &provider.Reference{ResourceId: c.space.GetRoot(), Path: "./" + name}
}

// spaceID is the id of the space as the gateway returned it.
func (c *client) spaceID() string { return c.space.GetRoot().GetSpaceId() }

func (c *client) stat(ref *provider.Reference) (*provider.StatResponse, error) {
	ctx, cancel := c.ctx(time.Minute)
	defer cancel()
	return c.gw.Stat(ctx, &provider.StatRequest{Ref: ref})
}

func (c *client) delete(ref *provider.Reference) (*provider.DeleteResponse, error) {
	ctx, cancel := c.ctx(time.Minute)
	defer cancel()
	return c.gw.Delete(ctx, &provider.DeleteRequest{Ref: ref})
}

func (c *client) listContainer() (*provider.ListContainerResponse, error) {
	ctx, cancel := c.ctx(time.Minute)
	defer cancel()
	return c.gw.ListContainer(ctx, &provider.ListContainerRequest{Ref: c.rootRef()})
}

func (c *client) listRecycle() (*provider.ListRecycleResponse, error) {
	ctx, cancel := c.ctx(time.Minute)
	defer cancel()
	// An empty key lists the root of the space's trash.
	return c.gw.ListRecycle(ctx, &provider.ListRecycleRequest{Ref: c.rootRef()})
}

func (c *client) purgeRecycle(key string) (*provider.PurgeRecycleResponse, error) {
	ctx, cancel := c.ctx(time.Minute)
	defer cancel()
	return c.gw.PurgeRecycle(ctx, &provider.PurgeRecycleRequest{Ref: c.rootRef(), Key: key})
}

func (c *client) listVersions(name string) (*provider.ListFileVersionsResponse, error) {
	ctx, cancel := c.ctx(time.Minute)
	defer cancel()
	return c.gw.ListFileVersions(ctx, &provider.ListFileVersionsRequest{Ref: c.fileRef(name)})
}

// uploadResult is what a client sees of an upload: the gateway's answer to
// InitiateFileUpload and the data server's answer to the PUT.
type uploadResult struct {
	Initiate   *gateway.InitiateFileUploadResponse
	Endpoint   string // upload endpoint as the gateway returned it
	HTTPStatus int
	Body       string
}

// Err summarizes the result as an error from the client's point of view.
func (r uploadResult) Err() error {
	if r.Initiate == nil {
		return fmt.Errorf("no InitiateFileUpload response")
	}
	if code := r.Initiate.GetStatus().GetCode(); code != rpc.Code_CODE_OK {
		return fmt.Errorf("InitiateFileUpload: %s %s", code, r.Initiate.GetStatus().GetMessage())
	}
	if r.HTTPStatus != 0 && (r.HTTPStatus < 200 || r.HTTPStatus > 299) {
		return fmt.Errorf("PUT data server: HTTP %d %s", r.HTTPStatus, strings.TrimSpace(r.Body))
	}
	return nil
}

// upload uploads data as a file of the personal space: InitiateFileUpload by
// the gateway, then a PUT to the URL it returns (the "simple" protocol).
func (c *client) upload(name string, data []byte, timeout time.Duration) (uploadResult, error) {
	var r uploadResult
	ctx, cancel := c.ctx(timeout)
	defer cancel()
	res, err := c.gw.InitiateFileUpload(ctx, &provider.InitiateFileUploadRequest{
		Ref: c.fileRef(name),
		Opaque: &types.Opaque{Map: map[string]*types.OpaqueEntry{
			"Upload-Length": {Decoder: "plain", Value: []byte(strconv.Itoa(len(data)))},
		}},
	})
	if err != nil {
		return r, fmt.Errorf("InitiateFileUpload: %w", err)
	}
	r.Initiate = res
	if res.GetStatus().GetCode() != rpc.Code_CODE_OK {
		return r, nil
	}
	var endpoint, token string
	for _, p := range res.GetProtocols() {
		if p.GetProtocol() == "simple" {
			endpoint, token = p.GetUploadEndpoint(), p.GetToken()
		}
	}
	if endpoint == "" {
		return r, fmt.Errorf("no simple upload protocol in %v", res.GetProtocols())
	}
	r.Endpoint = endpoint
	if len(data) == 0 {
		// A 0-byte upload is finished by InitiateFileUpload; the data server rejects empty PUTs.
		return r, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.dataURL(endpoint), bytes.NewReader(data))
	if err != nil {
		return r, err
	}
	req.ContentLength = int64(len(data))
	req.Header.Set(ctxpkg.TokenHeader, c.token)
	if token != "" {
		req.Header.Set("X-Reva-Transfer", token)
	}
	hres, err := http.DefaultClient.Do(req)
	if err != nil {
		return r, fmt.Errorf("PUT data server: %w", err)
	}
	defer hres.Body.Close()
	body, _ := io.ReadAll(hres.Body)
	r.HTTPStatus, r.Body = hres.StatusCode, string(body)
	return r, nil
}

// mustUpload uploads or fails the test.
func (c *client) mustUpload(name string, data []byte) uploadResult {
	c.t.Helper()
	r, err := c.upload(name, data, 5*time.Minute)
	if err == nil {
		err = r.Err()
	}
	if err != nil {
		c.t.Fatalf("upload %s (%d bytes): %v", name, len(data), err)
	}
	return r
}

// download reads a file through InitiateFileDownload and the data server.
// It returns the body, the HTTP status and any transport error (for example a
// connection cut before Content-Length bytes arrived).
func (c *client) download(name string, timeout time.Duration) ([]byte, int, error) {
	ctx, cancel := c.ctx(timeout)
	defer cancel()
	res, err := c.gw.InitiateFileDownload(ctx, &provider.InitiateFileDownloadRequest{Ref: c.fileRef(name)})
	if err != nil {
		return nil, 0, fmt.Errorf("InitiateFileDownload: %w", err)
	}
	if res.GetStatus().GetCode() != rpc.Code_CODE_OK {
		return nil, 0, fmt.Errorf("InitiateFileDownload: %s %s", res.GetStatus().GetCode(), res.GetStatus().GetMessage())
	}
	if len(res.GetProtocols()) == 0 {
		return nil, 0, fmt.Errorf("no download protocol")
	}
	p := res.GetProtocols()[0]
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.dataURL(p.GetDownloadEndpoint()), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set(ctxpkg.TokenHeader, c.token)
	if p.GetToken() != "" {
		req.Header.Set("X-Reva-Transfer", p.GetToken())
	}
	hres, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("GET data server: %w", err)
	}
	defer hres.Body.Close()
	body, err := io.ReadAll(hres.Body)
	if err != nil {
		return body, hres.StatusCode, fmt.Errorf("GET data server: reading body: %w", err)
	}
	if hres.StatusCode != http.StatusOK {
		return body, hres.StatusCode, fmt.Errorf("GET data server: HTTP %d %s", hres.StatusCode, strings.TrimSpace(string(body)))
	}
	if hres.ContentLength >= 0 && int64(len(body)) != hres.ContentLength {
		return body, hres.StatusCode, fmt.Errorf("GET data server: %d bytes received, Content-Length %d", len(body), hres.ContentLength)
	}
	return body, hres.StatusCode, nil
}

// dataURL is the data URL adapter: the gateway hands out
// http://storage-users:9158/data/..., which only resolves inside the network.
// The client keeps the path and replaces host and port with the mapped port
// (the same role as the adapter of Laboratory 2, §7.1).
func (c *client) dataURL(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	u.Host = c.ch.dataAddr
	return u.String()
}
