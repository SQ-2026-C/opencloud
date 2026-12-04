//go:build integration

package chain

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/minio/minio-go/v7"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/testcontainers/testcontainers-go"
)

const mib = 1024 * 1024

var (
	plainETag     = regexp.MustCompile(`^"?[0-9a-f]{32}"?$`)
	multipartETag = regexp.MustCompile(`^"?[0-9a-f]{32}-[0-9]+"?$`)
)

// TestPaso2 verifies the sub-structure S-GWM = gateway + storage-users + MinIO
// (K-GSu, K-SuM): the stub of paso1 is replaced by the real MinIO, with a
// transparent Toxiproxy on K-SuM for fault injection. The oracle is an
// independent S3 client on the bucket.
//
// The cases that stop or slow something down (IT-GSuM-15 to 17 and 20)
// restore the environment when they end.
func TestPaso2(t *testing.T) {
	s := newSuite(t, "paso2")
	or := s.oracle()
	c := loadContract(t)

	t.Run("IT-GSuM-07", func(t *testing.T) {
		t.Log("Conectividad de K-SuM · smoke: subida de 64 B por el gateway y blobstore check · K-01")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		cl.mustUpload("smoke.bin", randomBytes(64))
		objs := or.objects(t, cl.spaceID())
		if len(objs) != 1 || objs[0].Size != 64 {
			t.Errorf("oracle: %s, want exactly one object of 64 B", describe(objs))
		}
		code, out, err := s.execIn(s.main.su, "opencloud", "storage-users", "blobstore", "check")
		if err != nil {
			t.Fatalf("exec blobstore check: %v", err)
		}
		if code != 0 {
			t.Errorf("opencloud storage-users blobstore check exited with code %d, want 0:\n%s", code, out)
		}
	})

	t.Run("IT-GSuM-08", func(t *testing.T) {
		t.Log("Enlace y configuración · partición de la configuración · K-08 a K-10")
		t.Run("a", func(t *testing.T) {
			for _, v := range []string{"ENDPOINT", "REGION", "BUCKET", "ACCESS_KEY", "SECRET_KEY"} {
				t.Run(v, func(t *testing.T) {
					name := "cfg-" + strings.ToLower(strings.ReplaceAll(v, "_", ""))
					ch := &chain{name: name, suAlias: "storage-users-" + name, gwAlias: "gateway-" + name, mountID: "it-" + name}
					env := s.storageUsersEnv(ch, map[string]string{"STORAGE_USERS_DECOMPOSEDS3_" + v: ""})
					su, err := s.create(ch.suAlias, testcontainers.ContainerRequest{
						Image:      imageUnderTest,
						Cmd:        []string{"storage-users", "server"},
						Env:        env,
						WaitingFor: wait.ForExit().WithExitTimeout(90 * time.Second),
					}, true, ch.suAlias)
					if su != nil {
						defer su.Terminate(context.Background())
					}
					if err != nil {
						t.Fatalf("storage-users with an empty %s did not stop within 90 s: %v", v, err)
					}
					logs := s.logsOf(su)
					if !strings.Contains(logs, "S3 configuration incomplete") {
						t.Errorf("storage-users stopped but its log does not say \"S3 configuration incomplete\":\n%s", tail(logs, 15))
					}
				})
			}
		})
		t.Run("b", func(t *testing.T) {
			bucket := "no-existe-" + strings.ToLower(randomSecret()[:8])
			v := s.startChain("nobucket", map[string]string{"STORAGE_USERS_DECOMPOSEDS3_BUCKET": bucket}, nil)
			defer s.stopChain(v)
			cl := s.newClient(t, v)
			cl.mustSpace()
			r, err := cl.upload("a.bin", randomBytes(1024), 3*time.Minute)
			if err == nil {
				err = r.Err()
			}
			if err == nil {
				t.Errorf("the upload succeeded with a bucket that does not exist")
			} else {
				t.Logf("error seen by the client: %v", err)
			}
			exists, berr := or.c.BucketExists(context.Background(), bucket)
			if berr != nil || exists {
				t.Errorf("bucket %s exists=%v err=%v: storage-users must not create it (K-10)", bucket, exists, berr)
			}
			if objs := or.objects(t, cl.spaceID()); len(objs) != 0 {
				t.Errorf("oracle: %s, want no object", describe(objs))
			}
		})
		t.Run("c", func(t *testing.T) {
			v := s.startChain("badcreds", map[string]string{"STORAGE_USERS_DECOMPOSEDS3_SECRET_KEY": "clave-incorrecta"}, nil)
			defer s.stopChain(v)
			cl := s.newClient(t, v)
			cl.mustSpace()
			r, err := cl.upload("a.bin", randomBytes(1024), 3*time.Minute)
			if err == nil {
				err = r.Err()
			}
			if err == nil {
				t.Errorf("the upload succeeded with invalid credentials (K-08)")
			} else {
				t.Logf("error seen by the client: %v", err)
			}
			if objs := or.objects(t, cl.spaceID()); len(objs) != 0 {
				t.Errorf("oracle: %s, want no object", describe(objs))
			}
		})
	})

	t.Run("IT-GSuM-09", func(t *testing.T) {
		t.Log("Datos que cruzan dos conectores · acoplamiento: el id de espacio define la clave · G-03, K-02")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		cl.mustUpload("clave.bin", randomBytes(2048))
		objs := or.objects(t, cl.spaceID())
		if len(objs) != 1 {
			t.Fatalf("oracle: %s, want exactly one object", describe(objs))
		}
		key := objs[0].Key
		if !strings.HasPrefix(key, cl.spaceID()+"/") {
			t.Errorf("key %q does not start with the space id %q returned by the gateway", key, cl.spaceID())
		}
		if path := "/" + s3Bucket + "/" + key; !regexp.MustCompile(c.Rules["path"]).MatchString(path) {
			t.Errorf("key %q does not have the shape of K-02 (rule %s)", key, c.Rules["path"])
		}
		st, err := cl.stat(cl.fileRef("clave.bin"))
		if err != nil || st.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("Stat: err=%v status=%v", err, st.GetStatus())
		}
		if st.GetInfo().GetId().GetSpaceId() != cl.spaceID() {
			t.Errorf("Stat space id %q, want %q", st.GetInfo().GetId().GetSpaceId(), cl.spaceID())
		}
	})

	t.Run("IT-GSuM-10", func(t *testing.T) {
		t.Log("Datos · ida y vuelta de 1 MiB con los 256 valores de byte · K-03, K-05")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		data := randomBytes(mib)
		for i := 0; i < 256; i++ {
			data[i] = byte(i)
		}
		cl.mustUpload("ida-y-vuelta.bin", data)
		got, _, err := cl.download("ida-y-vuelta.bin", 2*time.Minute)
		if err != nil {
			t.Fatalf("download: %v", err)
		}
		if sha(got) != sha(data) {
			t.Errorf("client download: SHA-256 %s, want %s (%d bytes)", sha(got), sha(data), len(got))
		}
		objs := or.objects(t, cl.spaceID())
		if len(objs) != 1 {
			t.Fatalf("oracle: %s, want exactly one object", describe(objs))
		}
		if blob := or.get(t, objs[0].Key); sha(blob) != sha(data) {
			t.Errorf("oracle GET: SHA-256 %s, want %s", sha(blob), sha(data))
		}
	})

	t.Run("IT-GSuM-11", func(t *testing.T) {
		t.Log("Datos · valores límite a través del conector: 0 B, 1 B, 16 MiB, 16 MiB + 1 B · K-03, K-06, G-03")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		for _, tc := range []struct {
			name      string
			size      int
			multipart bool
		}{
			{"0B", 0, false},
			{"1B", 1, false},
			{"16MiB", 16 * mib, false},
			{"16MiB+1", 16*mib + 1, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cl := cl.on(t)
				before := keySet(or.objects(t, cl.spaceID()))
				data := randomBytes(tc.size)
				file := "limite-" + tc.name + ".bin"
				cl.mustUpload(file, data)

				st, err := cl.stat(cl.fileRef(file))
				if err != nil || st.GetStatus().GetCode() != rpc.Code_CODE_OK {
					t.Fatalf("Stat: err=%v status=%v", err, st.GetStatus())
				}
				if st.GetInfo().GetSize() != uint64(tc.size) {
					t.Errorf("Stat size %d, want %d", st.GetInfo().GetSize(), tc.size)
				}
				var added []minio.ObjectInfo
				for _, o := range or.objects(t, cl.spaceID()) {
					if !before[o.Key] {
						added = append(added, o)
					}
				}
				got, _, err := cl.download(file, 3*time.Minute)
				if err != nil {
					t.Errorf("download: %v", err)
				} else if !bytes.Equal(got, data) {
					t.Errorf("download: %d bytes with SHA-256 %s, want %d bytes with %s", len(got), sha(got), len(data), sha(data))
				}
				if tc.size == 0 {
					if len(added) != 0 {
						t.Errorf("a 0-byte file created %s in the bucket, want none (K-06)", describe(added))
					}
					return
				}
				if len(added) != 1 {
					t.Fatalf("oracle: %s new, want exactly one object", describe(added))
				}
				etag := added[0].ETag
				switch {
				case tc.multipart && !multipartETag.MatchString(etag):
					t.Errorf("ETag %q has no -N suffix: the object was not uploaded with multipart (K-03)", etag)
				case !tc.multipart && !plainETag.MatchString(etag):
					t.Errorf("ETag %q is not the ETag of a simple PUT (K-03)", etag)
				}
				t.Logf("%s: object %s, ETag %s", tc.name, added[0].Key, etag)
			})
		}
	})

	t.Run("IT-GSuM-12", func(t *testing.T) {
		t.Log("Datos y errores · estado inconsistente provocado: el objeto pierde 1 byte · K-05")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		data := randomBytes(4096)
		cl.mustUpload("truncado.bin", data)
		objs := or.objects(t, cl.spaceID())
		if len(objs) != 1 {
			t.Fatalf("oracle: %s, want exactly one object", describe(objs))
		}
		or.put(t, objs[0].Key, data[:len(data)-1])
		got, code, err := cl.download("truncado.bin", 2*time.Minute)
		switch {
		case err == nil:
			t.Errorf("the download succeeded with %d bytes (HTTP %d): truncated content delivered as complete", len(got), code)
		case code > 0 && code < 400:
			// Reinforced after DI-4: an error found only while reading the body means the data server
			// answered with a success status and promised the full size before checking the blob (K-05).
			// code 0 means the download was refused before any HTTP request, which is fine.
			t.Errorf("HTTP %d and then %v: the data server started a successful response for a blob of the wrong size; "+
				"it must refuse the download with an error status before sending data (K-05)", code, err)
		default:
			t.Logf("error seen by the client: %v", err)
		}
	})

	t.Run("IT-GSuM-13", func(t *testing.T) {
		t.Log("Protocolo: borrar y purgar · secuencia de estados · K-07")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		cl.mustUpload("papelera.bin", randomBytes(1024))
		objs := or.objects(t, cl.spaceID())
		if len(objs) != 1 {
			t.Fatalf("oracle: %s, want exactly one object", describe(objs))
		}
		key := objs[0].Key
		if res, err := cl.delete(cl.fileRef("papelera.bin")); err != nil || res.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("Delete: err=%v status=%v", err, res.GetStatus())
		}
		if code := or.statErr(key); code != "" {
			t.Errorf("after Delete the object is gone (%s): the blob must stay while the file is in the trash", code)
		}
		item := mustRecycleItem(t, cl, "papelera.bin")
		if res, err := cl.purgeRecycle(item.GetKey()); err != nil || res.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("PurgeRecycle: err=%v status=%v", err, res.GetStatus())
		}
		if code := eventually(15*time.Second, func() string { return or.statErr(key) }, "NoSuchKey"); code != "NoSuchKey" {
			t.Errorf("after PurgeRecycle the oracle gets %q for %s, want NoSuchKey", code, key)
		}
	})

	t.Run("IT-GSuM-14", func(t *testing.T) {
		t.Log("Contrato de K-SuM (proveedor) · cada interacción de s3-blobstore.json contra MinIO · K-04, K-07")
		for _, r := range verifyProvider(t, c, s.s3Addr) {
			if len(r.Problems) == 0 {
				t.Logf("%s: HTTP %d, cumple el contrato", r.ID, r.Status)
			}
			for _, p := range r.Problems {
				t.Errorf("%s: %s", r.ID, p)
			}
		}
	})

	t.Run("IT-GSuM-15", func(t *testing.T) {
		t.Log("Fallo: la parte falla · se detiene MinIO, se sube, se arranca y se repite · K-11, G-04")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		data := randomBytes(1024)

		s.stopContainer(s.s3)
		restarted := false
		defer func() {
			if !restarted {
				s.restartMinio(t)
			}
		}()
		r, err := cl.upload("minio-caido.bin", data, 5*time.Minute)
		if err == nil {
			err = r.Err()
		}
		if err == nil {
			t.Errorf("the upload succeeded with MinIO stopped")
		} else {
			t.Logf("error seen by the client: %v", err)
		}
		st, serr := cl.stat(cl.fileRef("minio-caido.bin"))
		if serr != nil {
			t.Fatalf("Stat: %v", serr)
		}
		if code := st.GetStatus().GetCode(); code != rpc.Code_CODE_NOT_FOUND {
			t.Errorf("Stat after the failed upload: %v, want NOT_FOUND (no node without blob, K-11)", code)
		}

		s.restartMinio(t)
		restarted = true
		r, err = cl.upload("minio-caido.bin", data, 5*time.Minute)
		if err == nil {
			err = r.Err()
		}
		if err != nil {
			t.Fatalf("the upload fails after MinIO came back, without restarting storage-users: %v", err)
		}
		objs := or.objects(t, cl.spaceID())
		if !hasSHA(t, or, objs, sha(data)) {
			t.Errorf("oracle: %s, the uploaded content is not in the bucket", describe(objs))
		}
	})

	t.Run("IT-GSuM-16", func(t *testing.T) {
		t.Log("Fallo: la parte no responde · Toxiproxy deja de reenviar las respuestas de MinIO · K-13, K-13′")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		s.toxiproxy().addToxic(t, "sin-respuesta", "timeout", "downstream", map[string]any{"timeout": 0})

		const bound, watchdog = 2 * time.Minute, 150 * time.Second
		start := time.Now()
		r, err := cl.upload("sin-respuesta.bin", randomBytes(1024), watchdog)
		elapsed := time.Since(start)
		if err == nil {
			err = r.Err()
		}
		switch {
		case err == nil:
			t.Errorf("the upload succeeded although MinIO does not answer")
		case elapsed > bound:
			t.Errorf("no answer after %s (watchdog %s): K-13′ asks for an error in ≤ %s. "+
				"Confirms H-1: there is no deadline towards MinIO (context.Background() in the blobstore). Client error: %v",
				elapsed.Round(time.Second), watchdog, bound, err)
		default:
			t.Logf("error after %s: %v", elapsed.Round(time.Second), err)
		}
	})

	t.Run("IT-GSuM-17", func(t *testing.T) {
		t.Log("Fallo: conexión cortada · Toxiproxy limit_data y reset_peer · K-05, K-11")
		t.Run("a", func(t *testing.T) {
			cl := s.newClient(t, s.main)
			cl.mustSpace()
			data := randomBytes(mib)
			cl.mustUpload("cortado.bin", data)
			s.toxiproxy().addToxic(t, "corte-512k", "limit_data", "downstream", map[string]any{"bytes": 512 * 1024})
			got, code, err := cl.download("cortado.bin", 3*time.Minute)
			if err == nil {
				t.Errorf("the download succeeded (HTTP %d, %d bytes) although the connection to MinIO was cut at 512 KiB", code, len(got))
				if len(got) != len(data) || sha(got) != sha(data) {
					t.Errorf("and the content is not the uploaded one: truncated content delivered as complete")
				}
			} else {
				t.Logf("error seen by the client after %d bytes: %v", len(got), err)
			}
		})
		t.Run("b", func(t *testing.T) {
			cl := s.newClient(t, s.main)
			cl.mustSpace()
			s.toxiproxy().addToxic(t, "reinicio", "reset_peer", "upstream", map[string]any{"timeout": 0})
			r, err := cl.upload("reiniciado.bin", randomBytes(mib), 5*time.Minute)
			if err == nil {
				err = r.Err()
			}
			if err == nil {
				t.Errorf("the upload succeeded although every connection to MinIO is reset")
			} else {
				t.Logf("error seen by the client: %v", err)
			}
			st, serr := cl.stat(cl.fileRef("reiniciado.bin"))
			if serr != nil {
				t.Fatalf("Stat: %v", serr)
			}
			if code := st.GetStatus().GetCode(); code != rpc.Code_CODE_NOT_FOUND {
				t.Errorf("Stat after the failed upload: %v, want NOT_FOUND (no node without blob, K-11)", code)
			}
		})
	})

	t.Run("IT-GSuM-18", func(t *testing.T) {
		t.Log("Concurrencia · intercalado forzado · K-03")
		t.Run("20-distintos", func(t *testing.T) {
			cl := s.newClient(t, s.main)
			cl.mustSpace()
			files := make([][]byte, 20)
			errs := make([]error, 20)
			var wg sync.WaitGroup
			for i := range files {
				files[i] = randomBytes(256 * 1024)
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					r, err := cl.upload(fmt.Sprintf("paralelo-%02d.bin", i), files[i], 5*time.Minute)
					if err == nil {
						err = r.Err()
					}
					errs[i] = err
				}(i)
			}
			wg.Wait()
			for i, err := range errs {
				if err != nil {
					t.Errorf("upload paralelo-%02d.bin: %v", i, err)
				}
			}
			objs := or.objects(t, cl.spaceID())
			if len(objs) != 20 {
				t.Errorf("oracle: %d objects, want 20", len(objs))
			}
			for i, f := range files {
				if !hasSHA(t, or, objs, sha(f)) {
					t.Errorf("the content of paralelo-%02d.bin is not in the bucket", i)
				}
			}
		})
		t.Run("mismo-archivo", func(t *testing.T) {
			cl := s.newClient(t, s.main)
			cl.mustSpace()
			a, b := randomBytes(256*1024), randomBytes(256*1024)
			var wg sync.WaitGroup
			var errA, errB error
			start := make(chan struct{})
			for _, x := range []struct {
				data []byte
				err  *error
			}{{a, &errA}, {b, &errB}} {
				wg.Add(1)
				go func(data []byte, out *error) {
					defer wg.Done()
					<-start
					r, err := cl.upload("compartido.bin", data, 5*time.Minute)
					if err == nil {
						err = r.Err()
					}
					*out = err
				}(x.data, x.err)
			}
			close(start)
			wg.Wait()
			if errA != nil || errB != nil {
				t.Errorf("concurrent uploads to the same file: errA=%v errB=%v", errA, errB)
			}
			cur, _, err := cl.download("compartido.bin", 2*time.Minute)
			if err != nil {
				t.Fatalf("download: %v", err)
			}
			if !bytes.Equal(cur, a) && !bytes.Equal(cur, b) {
				t.Errorf("the current version (%d bytes) is neither of the two complete contents", len(cur))
			}
			vres, err := cl.listVersions("compartido.bin")
			if err != nil || vres.GetStatus().GetCode() != rpc.Code_CODE_OK {
				t.Fatalf("ListFileVersions: err=%v status=%v", err, vres.GetStatus())
			}
			if n := len(vres.GetVersions()); n != 1 {
				t.Errorf("%d versions, want 1 (the other upload)", n)
			}
			objs := or.objects(t, cl.spaceID())
			if len(objs) != 2 {
				t.Errorf("oracle: %s, want exactly two objects", describe(objs))
			}
			if !hasSHA(t, or, objs, sha(a)) || !hasSHA(t, or, objs, sha(b)) {
				t.Errorf("the bucket does not hold both complete contents")
			}
		})
	})

	t.Run("IT-GSuM-19", func(t *testing.T) {
		t.Log("Flujo de negocio principal · ciclo de vida de un archivo: cliente → gateway → storage-users → MinIO")
		cl := s.newClient(t, s.main)
		res, err := cl.createPersonalSpace()
		if err != nil || res.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("1. crear el espacio personal: err=%v status=%v", err, res.GetStatus())
		}
		informe := randomBytes(20 * mib)
		copy(informe, "%PDF-1.7\n")
		cl.mustUpload("informe.pdf", informe)
		objs := or.objects(t, cl.spaceID())
		if len(objs) != 1 {
			t.Fatalf("2. subir: oracle %s, want exactly one object", describe(objs))
		}
		key := objs[0].Key
		if !multipartETag.MatchString(objs[0].ETag) {
			t.Errorf("2. subir: ETag %q, want a multipart ETag (20 MiB > 16 MiB)", objs[0].ETag)
		}
		if blob := or.get(t, key); sha(blob) != sha(informe) {
			t.Errorf("2. subir: the object in the bucket does not match the uploaded content")
		}
		lres, err := cl.listContainer()
		if err != nil || lres.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("3. listar: err=%v status=%v", err, lres.GetStatus())
		}
		if !containsName(lres.GetInfos(), "informe.pdf") {
			t.Errorf("3. listar: informe.pdf is not in the personal space")
		}
		got, _, err := cl.download("informe.pdf", 3*time.Minute)
		if err != nil || sha(got) != sha(informe) {
			t.Errorf("4. descargar: err=%v, SHA-256 %s, want %s", err, sha(got), sha(informe))
		}
		if dres, err := cl.delete(cl.fileRef("informe.pdf")); err != nil || dres.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("5. borrar: err=%v status=%v", err, dres.GetStatus())
		}
		if code := or.statErr(key); code != "" {
			t.Errorf("5. borrar: the object is gone (%s), it must stay in the bucket while the file is in the trash", code)
		}
		item := mustRecycleItem(t, cl, "informe.pdf")
		if pres, err := cl.purgeRecycle(item.GetKey()); err != nil || pres.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("6. purgar: err=%v status=%v", err, pres.GetStatus())
		}
		if code := eventually(15*time.Second, func() string { return or.statErr(key) }, "NoSuchKey"); code != "NoSuchKey" {
			t.Errorf("6. purgar: the oracle gets %q, want NoSuchKey", code)
		}
	})

	t.Run("IT-GSuM-20", func(t *testing.T) {
		t.Log("Flujo de error · subida con el almacén caído y reintento: cliente → gateway → storage-users → MinIO")
		cl := s.newClient(t, s.main)
		cl.mustSpace()
		data := randomBytes(64 * 1024)

		s.stopContainer(s.s3)
		restarted := false
		defer func() {
			if !restarted {
				s.restartMinio(t)
			}
		}()
		r, err := cl.upload("reintento.txt", data, 5*time.Minute)
		if err == nil {
			err = r.Err()
		}
		if err == nil {
			t.Errorf("1. the upload succeeded with MinIO stopped: the client saw no error")
		} else {
			t.Logf("1. error seen by the client: %v", err)
		}
		lres, lerr := cl.listContainer()
		if lerr != nil || lres.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("ListContainer: err=%v status=%v", lerr, lres.GetStatus())
		}
		if containsName(lres.GetInfos(), "reintento.txt") {
			t.Errorf("1. reintento.txt appears in ListContainer after the failed upload")
		}

		s.restartMinio(t)
		restarted = true
		cl.mustUpload("reintento.txt", data)
		st, serr := cl.stat(cl.fileRef("reintento.txt"))
		if serr != nil || st.GetStatus().GetCode() != rpc.Code_CODE_OK {
			t.Fatalf("2. Stat after the retry: err=%v status=%v", serr, st.GetStatus())
		}
		objs := or.objects(t, cl.spaceID())
		if !hasSHA(t, or, objs, sha(data)) {
			t.Errorf("2. the blob of reintento.txt is not in the bucket: %s", describe(objs))
		}
		t.Logf("H-4: %d object(s) under the space, 1 referenced: %d orphan blob(s)", len(objs), len(objs)-1)
	})
}

// ---------------------------------------------------------------- helpers

// restartMinio starts the stopped MinIO again and refreshes its mapped port.
func (s *suite) restartMinio(t *testing.T) {
	t.Helper()
	s.startContainer(s.s3)
	s.s3Addr = s.hostPort(s.s3, "9000/tcp")
	if err := waitHTTP("http://"+s.s3Addr+"/minio/health/live", 2*time.Minute); err != nil {
		t.Fatalf("MinIO did not come back: %v", err)
	}
}

func mustRecycleItem(t *testing.T, cl *client, name string) *provider.RecycleItem {
	t.Helper()
	res, err := cl.listRecycle()
	if err != nil || res.GetStatus().GetCode() != rpc.Code_CODE_OK {
		t.Fatalf("ListRecycle: err=%v status=%v", err, res.GetStatus())
	}
	for _, it := range res.GetRecycleItems() {
		if strings.HasSuffix(it.GetRef().GetPath(), name) {
			return it
		}
	}
	t.Fatalf("%s is not in the trash (%d items)", name, len(res.GetRecycleItems()))
	return nil
}

func containsName(infos []*provider.ResourceInfo, name string) bool {
	for _, i := range infos {
		if i.GetName() == name || strings.HasSuffix(i.GetPath(), "/"+name) {
			return true
		}
	}
	return false
}

func keySet(objs []minio.ObjectInfo) map[string]bool {
	m := map[string]bool{}
	for _, o := range objs {
		m[o.Key] = true
	}
	return m
}

func hasSHA(t testing.TB, or *s3Oracle, objs []minio.ObjectInfo, want string) bool {
	for _, o := range objs {
		if sha(or.get(t, o.Key)) == want {
			return true
		}
	}
	return false
}

func describe(objs []minio.ObjectInfo) string {
	if len(objs) == 0 {
		return "no objects"
	}
	parts := make([]string, 0, len(objs))
	for _, o := range objs {
		parts = append(parts, fmt.Sprintf("%s (%d B, ETag %s)", o.Key, o.Size, o.ETag))
	}
	return fmt.Sprintf("%d object(s): %s", len(objs), strings.Join(parts, "; "))
}

// eventually polls f until it returns want or the timeout expires, and returns the last value.
func eventually(timeout time.Duration, f func() string, want string) string {
	deadline := time.Now().Add(timeout)
	for {
		got := f()
		if got == want || time.Now().After(deadline) {
			return got
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
