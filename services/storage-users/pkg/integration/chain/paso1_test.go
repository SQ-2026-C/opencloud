//go:build integration

package chain

import (
	"crypto/rand"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
)

// TestPaso1 verifies the sub-structure S-GW = gateway + storage-users (K-GSu)
// with an S3 stub (WireMock) behind the alias "minio". The stub is below and
// outside the verified sub-structure (top-down, step 1).
func TestPaso1(t *testing.T) {
	s := newSuite(t, "paso1")
	wm := s.wiremock()
	c := loadContract(t)

	t.Run("IT-GSuM-01", func(t *testing.T) {
		t.Log("Conectividad de K-GSu · smoke: ListStorageSpaces al gateway con un token válido · G-01")
		cl := s.newClient(t, s.main)
		cl.mustSpace() // precondition: the user has a personal space to list
		ctx, cancel := cl.ctx(time.Minute)
		defer cancel()
		res, err := cl.gw.ListStorageSpaces(ctx, &provider.ListStorageSpacesRequest{})
		if err != nil {
			t.Fatalf("ListStorageSpaces: %v", err)
		}
		if res.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("ListStorageSpaces: status %v, want OK", res.GetStatus())
		}
		found := false
		for _, sp := range res.GetStorageSpaces() {
			if sp.GetRoot().GetStorageId() != s.main.mountID {
				t.Errorf("space %s has storage id %q, want the mount id of storage-users %q", sp.GetId().GetOpaqueId(), sp.GetRoot().GetStorageId(), s.main.mountID)
			}
			if sp.GetRoot().GetSpaceId() == cl.spaceID() {
				found = true
			}
		}
		if !found {
			t.Errorf("the personal space %s is not among the %d spaces listed by the gateway", cl.spaceID(), len(res.GetStorageSpaces()))
		}
	})

	t.Run("IT-GSuM-02", func(t *testing.T) {
		t.Log("Interfaz de K-GSu · valores definidos en un lado y usados en el otro · G-01, G-03")
		cl := s.newClient(t, s.main)
		res, err := cl.createPersonalSpace()
		if err != nil || res.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("CreateStorageSpace: err=%v status=%v", err, res.GetStatus())
		}
		created := res.GetStorageSpace().GetRoot()
		st, err := cl.stat(cl.rootRef())
		if err != nil || st.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("Stat root: err=%v status=%v", err, st.GetStatus())
		}
		info := st.GetInfo()
		if info.GetType() != provider.ResourceType_RESOURCE_TYPE_CONTAINER {
			t.Errorf("root type %v, want a container", info.GetType())
		}
		if info.GetId().GetSpaceId() != created.GetSpaceId() {
			t.Errorf("Stat returns space id %q, CreateStorageSpace returned %q", info.GetId().GetSpaceId(), created.GetSpaceId())
		}
		if info.GetId().GetStorageId() != s.main.mountID {
			t.Errorf("Stat returns storage id %q, want the mount id %q", info.GetId().GetStorageId(), s.main.mountID)
		}
	})

	t.Run("IT-GSuM-03", func(t *testing.T) {
		t.Log("Contrato de K-SuM (consumidor) y datos de K-GSu · stub generado desde el contrato · G-02, G-03, K-01 a K-04, K-08")
		t.Run("a", func(t *testing.T) {
			cl := s.newClient(t, s.main)
			cl.mustSpace()
			wm.resetJournal(t)
			data := randomBytes(1024)
			r := cl.mustUpload("contrato.bin", data)

			// G-02: the URL points to the data server of storage-users.
			u, err := url.Parse(r.Endpoint)
			if err != nil || u.Host != s.main.suAlias+":9158" || !strings.HasPrefix(u.Path, "/data/") {
				t.Errorf("upload endpoint %q does not point to the data server http://%s:9158/data", r.Endpoint, s.main.suAlias)
			}
			// G-03: the gateway reports the exact size.
			st, err := cl.stat(cl.fileRef("contrato.bin"))
			if err != nil || st.GetStatus().GetCode() != rpc.Code_CODE_OK {
				t.Fatalf("Stat: err=%v status=%v", err, st.GetStatus())
			}
			if st.GetInfo().GetSize() != 1024 {
				t.Errorf("Stat size %d, want 1024", st.GetInfo().GetSize())
			}
			// Other side of K-SuM: exactly one PUT that fulfils the contract.
			puts := requestsByMethod(wm.journal(t), http.MethodPut)
			if len(puts) != 1 {
				t.Fatalf("stub journal: %d PUT requests, want 1", len(puts))
			}
			for _, p := range checkConsumerPut(t, c, puts[0]) {
				t.Errorf("S3-PUT: %s", p)
			}
			if payload, err := putPayload(puts[0]); err == nil && len(payload) != 1024 {
				t.Errorf("S3-PUT carries %d bytes of object, want 1024", len(payload))
			}
			if want := "/" + s3Bucket + "/" + cl.spaceID() + "/"; !strings.HasPrefix(puts[0].path(), want) {
				t.Errorf("PUT path %q does not start with %q (K-01, K-02)", puts[0].path(), want)
			}
		})
		t.Run("b", func(t *testing.T) {
			// Variant: ..._DISABLE_CONTENT_SHA256=true on a chain of its own.
			v := s.startChain("sha", map[string]string{"STORAGE_USERS_DECOMPOSEDS3_PUT_OBJECT_DISABLE_CONTENT_SHA256": "true"}, nil)
			defer s.stopChain(v)
			cl := s.newClient(t, v)
			cl.mustSpace()
			wm.resetJournal(t)
			cl.mustUpload("sin-sha.bin", randomBytes(1024))
			puts := requestsByMethod(wm.journal(t), http.MethodPut)
			if len(puts) != 1 {
				t.Fatalf("stub journal: %d PUT requests, want 1", len(puts))
			}
			if got := puts[0].header("X-Amz-Content-Sha256"); got != "UNSIGNED-PAYLOAD" {
				t.Errorf("x-amz-content-sha256 = %q, want UNSIGNED-PAYLOAD (H-3: the option travels as s3.disable_content_sha254)", got)
			}
		})
	})

	t.Run("IT-GSuM-04", func(t *testing.T) {
		t.Log("Errores de K-GSu · caso negativo: Stat y Delete de una ruta que no existe · G-04")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		ref := cl.fileRef("no-existe.txt")
		st, err := cl.stat(ref)
		if err != nil {
			t.Fatalf("Stat: %v", err)
		}
		if code := st.GetStatus().GetCode(); code != rpc.Code_CODE_NOT_FOUND {
			t.Errorf("Stat of a missing path: %v, want NOT_FOUND", code)
		}
		del, err := cl.delete(ref)
		if err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if code := del.GetStatus().GetCode(); code != rpc.Code_CODE_NOT_FOUND {
			t.Errorf("Delete of a missing path: %v, want NOT_FOUND", code)
		}
	})

	t.Run("IT-GSuM-05", func(t *testing.T) {
		t.Log("Errores a través de dos conectores · el stub responde 500 a todo PUT · G-04, K-11, K-12")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		id := wm.addMapping(t, map[string]any{
			"priority": 1,
			"request":  map[string]any{"method": "PUT", "urlPathPattern": "/.*"},
			"response": map[string]any{"status": 500, "headers": map[string]any{"Content-Type": "application/xml"}, "body": s3ErrorXML("InternalError")},
		})
		defer wm.removeMapping(id)
		wm.resetJournal(t)

		r, err := cl.upload("falla.bin", randomBytes(1024), 5*time.Minute)
		if err == nil {
			err = r.Err()
		}
		if err == nil {
			t.Fatalf("the upload succeeded although every PUT to S3 answers 500")
		}
		t.Logf("error seen by the client: %v", err)

		st, serr := cl.stat(cl.fileRef("falla.bin"))
		if serr != nil {
			t.Fatalf("Stat: %v", serr)
		}
		if code := st.GetStatus().GetCode(); code != rpc.Code_CODE_NOT_FOUND {
			t.Errorf("Stat after the failed upload: %v, want NOT_FOUND (no node may point to a missing blob, K-11)", code)
		}
		journal := wm.journal(t)
		puts := requestsByMethod(journal, http.MethodPut)
		if len(puts) < 2 {
			t.Errorf("stub journal: %d PUT attempts, want several (retries, K-12)", len(puts))
		}
		if len(puts) > 0 {
			key := puts[0].path()
			lastPut := puts[len(puts)-1].LoggedDate
			cleaned := false
			for _, r := range requestsByMethod(journal, http.MethodDelete) {
				if r.path() == key && r.LoggedDate >= lastPut {
					cleaned = true
				}
			}
			if !cleaned {
				t.Errorf("stub journal: no DELETE of %s after the failed PUTs (cleanup of the partial blob, K-11)", key)
			}
			t.Logf("journal: %d PUT to %s", len(puts), key)
		}
	})

	t.Run("IT-GSuM-06", func(t *testing.T) {
		t.Log("Fallo en K-GSu · storage-users caído: Stat por el gateway · G-05")
		cl := s.newClient(t, s.main)
		cl.mustSpace()

		s.stopContainer(s.main.su)
		start := time.Now()
		st, err := cl.stat(cl.rootRef())
		elapsed := time.Since(start)
		code := statusCode(st.GetStatus(), err)
		t.Logf("Stat with storage-users down: %s after %s", code, elapsed.Round(time.Millisecond))
		if code != "UNAVAILABLE" && code != "INTERNAL" {
			t.Errorf("Stat with storage-users down: %s, want UNAVAILABLE or INTERNAL (G-04, G-05). "+
				"The spaces registry of the gateway ignores the provider's error and reports the space as missing "+
				"(reva pkg/storage/registry/spaces: findStorageSpaceOnProvider, \"ignore errors\")", code)
		}
		if elapsed > 30*time.Second {
			t.Errorf("the gateway took %s to answer, want a bounded time (≤ 30 s)", elapsed)
		}

		s.startContainer(s.main.su)
		s.main.dataAddr = s.hostPort(s.main.su, "9158/tcp")
		if err := waitHTTP("http://"+s.hostPort(s.main.su, "9159/tcp")+"/readyz", 2*time.Minute); err != nil {
			t.Fatalf("storage-users did not come back: %v", err)
		}
		deadline := time.Now().Add(time.Minute)
		for {
			st, err := cl.stat(cl.rootRef())
			if err == nil && st.GetStatus().GetCode() == rpc.Code_CODE_OK {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the gateway does not answer again after storage-users came back: %s", statusCode(st.GetStatus(), err))
			}
			time.Sleep(time.Second)
		}
	})
}

// ---------------------------------------------------------------- helpers

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func requestsByMethod(journal []loggedRequest, method string) []loggedRequest {
	var out []loggedRequest
	for _, r := range journal {
		if r.Method == method {
			out = append(out, r)
		}
	}
	return out
}

// statusCode names the outcome of a gateway call: the CS3 status code, or the
// gRPC code when the call itself failed.
func statusCode(st *rpc.Status, err error) string {
	if err != nil {
		if s, ok := grpcstatus.FromError(err); ok {
			switch s.Code() {
			case codes.Unavailable:
				return "UNAVAILABLE"
			case codes.Internal, codes.Unknown:
				return "INTERNAL"
			case codes.DeadlineExceeded:
				return "DEADLINE_EXCEEDED"
			}
			return "grpc " + s.Code().String()
		}
		return "error " + err.Error()
	}
	return strings.TrimPrefix(st.GetCode().String(), "CODE_")
}
