//go:build integration

package chain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// ---------------------------------------------------------------- S3 oracle

// s3Oracle is an independent S3 client with its own connection to MinIO (it
// does not go through Toxiproxy), like the independent db connection of
// Laboratory 2. The blobstore of storage-users is never used as an oracle.
type s3Oracle struct {
	c *minio.Client
}

func (s *suite) oracle() *s3Oracle {
	s.t.Helper()
	c, err := minio.New(s.s3Addr, &minio.Options{
		Creds:  credentials.NewStaticV4(s3AccessKey, s3SecretKey, ""),
		Region: s3Region,
		Secure: false,
	})
	if err != nil {
		s.t.Fatalf("oracle client: %v", err)
	}
	return &s3Oracle{c: c}
}

func (o *s3Oracle) makeBucket(t testing.TB, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := o.c.MakeBucket(ctx, name, minio.MakeBucketOptions{Region: s3Region}); err != nil {
		t.Fatalf("make bucket %s: %v", name, err)
	}
}

// objects lists the objects under a prefix (the space id), sorted by key.
func (o *s3Oracle) objects(t testing.TB, prefix string) []minio.ObjectInfo {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var out []minio.ObjectInfo
	for oi := range o.c.ListObjects(ctx, s3Bucket, minio.ListObjectsOptions{Prefix: prefix + "/", Recursive: true}) {
		if oi.Err != nil {
			t.Fatalf("oracle: list %s: %v", prefix, oi.Err)
		}
		out = append(out, oi)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// get reads an object and returns its bytes.
func (o *s3Oracle) get(t testing.TB, key string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	obj, err := o.c.GetObject(ctx, s3Bucket, key, minio.GetObjectOptions{})
	if err != nil {
		t.Fatalf("oracle: get %s: %v", key, err)
	}
	defer obj.Close()
	b, err := io.ReadAll(obj)
	if err != nil {
		t.Fatalf("oracle: read %s: %v", key, err)
	}
	return b
}

// statErr returns the S3 error code of a StatObject ("" if the object exists).
func (o *s3Oracle) statErr(key string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, err := o.c.StatObject(ctx, s3Bucket, key, minio.StatObjectOptions{})
	if err == nil {
		return ""
	}
	return minio.ToErrorResponse(err).Code
}

// put overwrites an object (used to provoke an inconsistent state).
func (o *s3Oracle) put(t testing.TB, key string, data []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := o.c.PutObject(ctx, s3Bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{}); err != nil {
		t.Fatalf("oracle: put %s: %v", key, err)
	}
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// ---------------------------------------------------------------- WireMock

// wiremockAdmin talks to the admin API of the S3 stub of paso1. Its request
// journal is the oracle on the far side of K-SuM in paso1.
type wiremockAdmin struct {
	base string
}

func (s *suite) wiremock() *wiremockAdmin {
	return &wiremockAdmin{base: "http://" + s.s3Addr + "/__admin"}
}

func (w *wiremockAdmin) do(method, path string, body any) ([]byte, int, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, w.base+path, r)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return b, res.StatusCode, nil
}

// addMapping registers a stub mapping and returns its id.
func (w *wiremockAdmin) addMapping(t testing.TB, m map[string]any) string {
	t.Helper()
	b, code, err := w.do(http.MethodPost, "/mappings", m)
	if err != nil || code != http.StatusCreated {
		t.Fatalf("wiremock: add mapping: code=%d err=%v %s", code, err, b)
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b, &out)
	return out.ID
}

func (w *wiremockAdmin) removeMapping(id string) {
	_, _, _ = w.do(http.MethodDelete, "/mappings/"+id, nil)
}

// resetJournal empties the request journal.
func (w *wiremockAdmin) resetJournal(t testing.TB) {
	t.Helper()
	if _, code, err := w.do(http.MethodDelete, "/requests", nil); err != nil || code != http.StatusOK {
		t.Fatalf("wiremock: reset journal: code=%d err=%v", code, err)
	}
}

func (w *wiremockAdmin) rawJournal() ([]byte, error) {
	b, _, err := w.do(http.MethodGet, "/requests", nil)
	return b, err
}

// loggedRequest is one entry of the WireMock journal.
type loggedRequest struct {
	Method       string            `json:"method"`
	URL          string            `json:"url"`
	Headers      map[string]string `json:"-"`
	BodyAsBase64 string            `json:"bodyAsBase64"`
	LoggedDate   int64             `json:"loggedDate"`
	RawHeaders   map[string]any    `json:"headers"`
}

func (r loggedRequest) header(name string) string {
	for k, v := range r.RawHeaders {
		if strings.EqualFold(k, name) {
			switch vv := v.(type) {
			case string:
				return vv
			case []any:
				if len(vv) > 0 {
					return fmt.Sprint(vv[0])
				}
			}
		}
	}
	return ""
}

// path returns the URL without the query string.
func (r loggedRequest) path() string {
	p, _, _ := strings.Cut(r.URL, "?")
	return p
}

// journal returns the requests received by the stub, oldest first.
func (w *wiremockAdmin) journal(t testing.TB) []loggedRequest {
	t.Helper()
	b, err := w.rawJournal()
	if err != nil {
		t.Fatalf("wiremock: journal: %v", err)
	}
	var out struct {
		Requests []struct {
			Request loggedRequest `json:"request"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("wiremock: decode journal: %v", err)
	}
	reqs := make([]loggedRequest, 0, len(out.Requests))
	for _, r := range out.Requests {
		reqs = append(reqs, r.Request)
	}
	sort.SliceStable(reqs, func(i, j int) bool { return reqs[i].LoggedDate < reqs[j].LoggedDate })
	return reqs
}

// ---------------------------------------------------------------- Toxiproxy

// toxiproxyAPI injects faults into K-SuM. Without toxics the proxy is
// transparent: it substitutes nobody, it only forwards the TCP traffic.
type toxiproxyAPI struct {
	base string
}

func (s *suite) toxiproxy() *toxiproxyAPI { return &toxiproxyAPI{base: s.toxiAPI} }

func (x *toxiproxyAPI) post(t testing.TB, path string, body any) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(x.base+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("toxiproxy: POST %s: %v", path, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(res.Body)
		t.Fatalf("toxiproxy: POST %s: HTTP %d %s", path, res.StatusCode, msg)
	}
}

func (x *toxiproxyAPI) createProxy(t testing.TB, name, listen, upstream string) {
	x.post(t, "/proxies", map[string]any{"name": name, "listen": listen, "upstream": upstream, "enabled": true})
}

// addToxic adds a toxic to the proxy "s3" and removes it when the test ends.
// stream is "upstream" (storage-users -> MinIO) or "downstream" (MinIO -> storage-users).
func (x *toxiproxyAPI) addToxic(t testing.TB, name, typ, stream string, attrs map[string]any) {
	t.Helper()
	x.post(t, "/proxies/s3/toxics", map[string]any{"name": name, "type": typ, "stream": stream, "toxicity": 1.0, "attributes": attrs})
	t.Cleanup(func() { x.removeToxic(name) })
}

func (x *toxiproxyAPI) removeToxic(name string) {
	req, _ := http.NewRequest(http.MethodDelete, x.base+"/proxies/s3/toxics/"+name, nil)
	if res, err := http.DefaultClient.Do(req); err == nil {
		res.Body.Close()
	}
}
