//go:build integration

package chain

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7/pkg/signer"
)

// contract is contracts/s3-blobstore.json: the executable contract of K-SuM,
// verified on both sides (consumer: IT-GSuM-03, provider: IT-GSuM-14).
type contract struct {
	Consumer     string            `json:"consumer"`
	Provider     string            `json:"provider"`
	Rules        map[string]string `json:"rules"`
	Interactions []interaction     `json:"interactions"`
}

type interaction struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Sides       []string `json:"sides"`
	Request     struct {
		Method  string                  `json:"method"`
		Path    string                  `json:"path"`
		Body    string                  `json:"body"`
		Headers map[string]headerClause `json:"headers"`
	} `json:"request"`
	Response struct {
		Status  int                     `json:"status"`
		Headers map[string]headerClause `json:"headers"`
		Body    map[string]string       `json:"body"`
	} `json:"response"`
}

type headerClause struct {
	Equals  string `json:"equals"`
	Matches string `json:"matches"`
	Value   string `json:"value"`
	Rule    string `json:"rule"`
	Example string `json:"example"`
}

func loadContract(t testing.TB) *contract {
	t.Helper()
	b, err := os.ReadFile("contracts/s3-blobstore.json")
	if err != nil {
		t.Fatalf("read contract: %v", err)
	}
	var c contract
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("decode contract: %v", err)
	}
	return &c
}

func (i interaction) on(side string) bool { return slices.Contains(i.Sides, side) }

// placeholders resolves the markers of the contract for one run.
type placeholders map[string]string

func (p placeholders) resolve(s string) string {
	for k, v := range p {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}

// resolveRegex resolves markers inside a regular expression, quoting their values.
func (p placeholders) resolveRegex(s string) string {
	for k, v := range p {
		s = strings.ReplaceAll(s, "{"+k+"}", regexp.QuoteMeta(v))
	}
	return s
}

// blobKey builds a key with the shape of K-02: <spaceID>/<4 levels of 2>/<rest>.
func blobKey(spaceID, blobID string) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s/%s", spaceID, blobID[0:2], blobID[2:4], blobID[4:6], blobID[6:8], blobID[8:])
}

func md5b64(b []byte) string {
	h := md5.Sum(b)
	return base64.StdEncoding.EncodeToString(h[:])
}

// ---------------------------------------------------------------- consumer side

// programFromContract programs the WireMock stub from the interactions of the
// consumer side. A PUT that breaks the contract (wrong path, missing or
// malformed header) matches nothing and gets WireMock's 404, so storage-users
// fails the upload: the stub cannot drift from the contract that IT-GSuM-14
// verifies against the real MinIO.
func (w *wiremockAdmin) programFromContract(t testing.TB) {
	t.Helper()
	c := loadContract(t)
	p := placeholders{"bucket": s3Bucket, "accessKey": s3AccessKey}
	pathRe := c.Rules["path"]
	for _, it := range c.Interactions {
		if !it.on("consumer") {
			continue
		}
		req := map[string]any{"method": it.Request.Method, "urlPathPattern": pathRe}
		if it.ID == "S3-GET-404" {
			req["urlPathPattern"] = "/.*"
		}
		headers := map[string]any{}
		for name, h := range it.Request.Headers {
			switch {
			case h.Equals != "":
				headers[name] = map[string]any{"equalTo": p.resolve(h.Equals)}
			case h.Matches != "":
				headers[name] = map[string]any{"matches": p.resolveRegex(h.Matches) + ".*"}
			}
		}
		if len(headers) > 0 {
			req["headers"] = headers
		}
		res := map[string]any{"status": it.Response.Status}
		resHeaders := map[string]any{}
		for name, h := range it.Response.Headers {
			resHeaders[name] = h.Example
		}
		if code := it.Response.Body["Code"]; code != "" {
			resHeaders["Content-Type"] = "application/xml"
			res["body"] = s3ErrorXML(code)
		}
		res["headers"] = resHeaders
		w.addMapping(t, map[string]any{"name": it.ID, "priority": 5, "request": req, "response": res})
	}
}

func s3ErrorXML(code string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n<Error><Code>" + code + "</Code><Message>" + code + "</Message></Error>"
}

// checkConsumerPut checks one PUT of the stub journal against S3-PUT: path
// rule, headers and a Content-MD5 that is really the MD5 of the body.
func checkConsumerPut(t testing.TB, c *contract, r loggedRequest) []string {
	t.Helper()
	var problems []string
	var put interaction
	for _, it := range c.Interactions {
		if it.ID == "S3-PUT" {
			put = it
		}
	}
	p := placeholders{"bucket": s3Bucket, "accessKey": s3AccessKey}
	if !regexp.MustCompile(c.Rules["path"]).MatchString(r.path()) {
		problems = append(problems, fmt.Sprintf("path %q does not match rule %q", r.path(), c.Rules["path"]))
	}
	for name, h := range put.Request.Headers {
		got := r.header(name)
		switch {
		case h.Equals != "" && got != p.resolve(h.Equals):
			problems = append(problems, fmt.Sprintf("header %s = %q, want %q", name, got, p.resolve(h.Equals)))
		case h.Matches != "" && !regexp.MustCompile(p.resolveRegex(h.Matches)).MatchString(got):
			problems = append(problems, fmt.Sprintf("header %s = %q, does not match %q", name, got, h.Matches))
		}
	}
	body, err := putPayload(r)
	if err != nil {
		problems = append(problems, err.Error())
	} else if got := r.header("Content-MD5"); got != "" && got != md5b64(body) {
		problems = append(problems, fmt.Sprintf("Content-MD5 %q is not the MD5 of the %d-byte payload (%q)", got, len(body), md5b64(body)))
	}
	return problems
}

// putPayload returns the object bytes of a logged PUT. Over plain HTTP,
// minio-go signs the payload chunk by chunk (x-amz-content-sha256:
// STREAMING-AWS4-HMAC-SHA256-PAYLOAD, Content-Encoding: aws-chunked); the
// body is then "<hex size>;chunk-signature=<sig>\r\n<data>\r\n" repeated until
// a 0-size chunk, and the object is the concatenation of the data parts.
func putPayload(r loggedRequest) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(r.BodyAsBase64)
	if err != nil {
		return nil, fmt.Errorf("body is not valid base64")
	}
	if !strings.HasPrefix(r.header("X-Amz-Content-Sha256"), "STREAMING-") {
		return raw, nil
	}
	var out []byte
	rest := raw
	for {
		line, after, ok := bytes.Cut(rest, []byte("\r\n"))
		if !ok {
			return nil, fmt.Errorf("aws-chunked body: missing chunk header")
		}
		sizeHex, _, _ := strings.Cut(string(line), ";")
		var size int
		if _, err := fmt.Sscanf(sizeHex, "%x", &size); err != nil {
			return nil, fmt.Errorf("aws-chunked body: bad chunk size %q", sizeHex)
		}
		if size == 0 {
			break
		}
		if len(after) < size+2 {
			return nil, fmt.Errorf("aws-chunked body: truncated chunk")
		}
		out = append(out, after[:size]...)
		rest = after[size+2:]
	}
	if decoded := r.header("X-Amz-Decoded-Content-Length"); decoded != "" && decoded != fmt.Sprint(len(out)) {
		return nil, fmt.Errorf("x-amz-decoded-content-length %s, payload has %d bytes", decoded, len(out))
	}
	return out, nil
}

// ---------------------------------------------------------------- provider side

// providerResult is the outcome of one interaction replayed against MinIO.
type providerResult struct {
	ID       string
	Status   int
	Problems []string
}

// verifyProvider replays every provider interaction, in contract order,
// against MinIO with requests signed with SigV4, and compares the answers by
// type and with the rules (as Laboratory 2 does with tasks-api.json).
func verifyProvider(t testing.TB, c *contract, s3Addr string) []providerResult {
	t.Helper()
	blob := make([]byte, 1024)
	other := make([]byte, 1024)
	_, _ = rand.Read(blob)
	_, _ = rand.Read(other)
	space := uuid.NewString()
	p := placeholders{
		"bucket":     s3Bucket,
		"accessKey":  s3AccessKey,
		"key":        blobKey(space, uuid.NewString()),
		"missingKey": blobKey(space, uuid.NewString()),
		"md5(blob)":  md5b64(blob),
		"md5(other)": md5b64(other),
		"len(blob)":  fmt.Sprint(len(blob)),
	}
	var results []providerResult
	for _, it := range c.Interactions {
		if !it.on("provider") {
			continue
		}
		res := providerResult{ID: it.ID}
		path := p.resolve(it.Request.Path)
		if !regexp.MustCompile(c.Rules["path"]).MatchString(path) {
			res.Problems = append(res.Problems, fmt.Sprintf("request path %q breaks rule path", path))
		}
		var body []byte
		if it.Request.Body == "{blob}" {
			body = blob
		}
		req, err := http.NewRequest(it.Request.Method, "http://"+s3Addr+path, bytes.NewReader(body))
		if err != nil {
			t.Fatalf("%s: %v", it.ID, err)
		}
		req.ContentLength = int64(len(body))
		for name, h := range it.Request.Headers {
			switch {
			case h.Value != "":
				req.Header.Set(name, p.resolve(h.Value))
			case h.Equals != "":
				req.Header.Set(name, p.resolve(h.Equals))
			}
		}
		sum := sha256.Sum256(body)
		req.Header.Set("X-Amz-Content-Sha256", hex.EncodeToString(sum[:]))
		signed := signer.SignV4(*req, s3AccessKey, s3SecretKey, "", s3Region)
		hres, err := (&http.Client{Timeout: time.Minute}).Do(signed)
		if err != nil {
			res.Problems = append(res.Problems, "request failed: "+err.Error())
			results = append(results, res)
			continue
		}
		rb, _ := io.ReadAll(hres.Body)
		hres.Body.Close()
		res.Status = hres.StatusCode
		if hres.StatusCode != it.Response.Status {
			res.Problems = append(res.Problems, fmt.Sprintf("status %d, want %d (%s)", hres.StatusCode, it.Response.Status, strings.TrimSpace(string(rb))))
		}
		for name, h := range it.Response.Headers {
			got := hres.Header.Get(name)
			switch {
			case h.Rule != "" && !regexp.MustCompile(c.Rules[h.Rule]).MatchString(got):
				res.Problems = append(res.Problems, fmt.Sprintf("header %s = %q breaks rule %s", name, got, h.Rule))
			case h.Equals != "" && got != p.resolve(h.Equals):
				res.Problems = append(res.Problems, fmt.Sprintf("header %s = %q, want %q", name, got, p.resolve(h.Equals)))
			case h.Matches != "" && !regexp.MustCompile(p.resolveRegex(h.Matches)).MatchString(got):
				res.Problems = append(res.Problems, fmt.Sprintf("header %s = %q, does not match %q", name, got, h.Matches))
			}
		}
		if want := it.Response.Body["Code"]; want != "" {
			var e struct {
				Code string `xml:"Code"`
			}
			if err := xml.Unmarshal(rb, &e); err != nil || e.Code != want {
				res.Problems = append(res.Problems, fmt.Sprintf("error code %q, want %q", e.Code, want))
			}
		}
		results = append(results, res)
	}
	return results
}
