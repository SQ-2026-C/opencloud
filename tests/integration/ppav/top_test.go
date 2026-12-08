//go:build integration

package ppav

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	user "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/opencloud-eu/reva/v3/pkg/events"
	microstore "go-micro.dev/v4/store"
)

// Sandwich step 1 (top): postprocessing + NATS (JetStream events and the KV store).
// Driver: the test publishes BytesReceived, as the storage provider does.
// Stub:   the test plays the antivirus, answering StartPostprocessingStep with
//         PostprocessingStepFinished.
//
// Run: go test -tags integration ./tests/integration/ppav -run TestTop -v

func TestTop(t *testing.T) {
	natsAddr := requireEnv(t, envNATS)
	b := newBus(t, natsAddr)
	startPostprocessing(t, natsAddr, string(events.PPStepAntivirus))
	kv := newPPStore(natsAddr)

	t.Run("IT-PNA-01 connectivity postprocessing-NATS events and KV", func(t *testing.T) {
		id := newUploadID("IT-PNA-01")
		b.publish(t, bytesReceived(id, "http://storage.invalid/"+id, "file.txt", 10))

		start := b.waitFor(t, typeStartStep, id, nil)
		var ev events.StartPostprocessingStep
		start.decode(t, &ev)
		if ev.StepToStart != events.PPStepAntivirus {
			t.Fatalf("StepToStart = %q, want %q", ev.StepToStart, events.PPStepAntivirus)
		}

		// other side of the store connector: the upload is persisted in the KV bucket
		rec := readPP(t, kv, id)
		if rec.Status.CurrentStep != string(events.PPStepAntivirus) {
			t.Fatalf("stored CurrentStep = %q, want %q", rec.Status.CurrentStep, events.PPStepAntivirus)
		}
	})

	t.Run("IT-PNA-02 data boundary values travel unchanged to the antivirus step", func(t *testing.T) {
		id := newUploadID("IT-PNA-02")
		name := strings.Repeat("ñ", 120) + "-文件.pdf" // non ASCII, long name
		url := "http://storage.invalid/data/" + id + "?token=a%2Fb&x=1"
		b.publish(t, bytesReceived(id, url, name, math.MaxUint64))

		var ev events.StartPostprocessingStep
		b.waitFor(t, typeStartStep, id, nil).decode(t, &ev)
		if ev.Filesize != math.MaxUint64 {
			t.Errorf("Filesize = %d, want %d", ev.Filesize, uint64(math.MaxUint64))
		}
		if ev.Filename != name {
			t.Errorf("Filename = %q, want %q", ev.Filename, name)
		}
		if ev.URL != url {
			t.Errorf("URL = %q, want %q", ev.URL, url)
		}
		if ev.ExecutingUser.GetId().GetOpaqueId() != "user-"+id {
			t.Errorf("ExecutingUser = %v, want opaque id %q", ev.ExecutingUser.GetId(), "user-"+id)
		}
		if ev.ResourceID.GetOpaqueId() != "res-"+id {
			t.Errorf("ResourceID = %v, want opaque id %q", ev.ResourceID, "res-"+id)
		}
	})

	t.Run("IT-PNA-03 clean scan finishes the postprocessing, UploadReady clears the store", func(t *testing.T) {
		id := newUploadID("IT-PNA-03")
		b.publish(t, bytesReceived(id, "http://storage.invalid/"+id, "clean.txt", 10))
		b.waitFor(t, typeStartStep, id, nil)

		b.publish(t, stepFinished(id, events.PPOutcomeContinue, false))

		var fin events.PostprocessingFinished
		b.waitFor(t, typePPFinished, id, nil).decode(t, &fin)
		if fin.Outcome != events.PPOutcomeContinue {
			t.Fatalf("PostprocessingFinished.Outcome = %q, want %q", fin.Outcome, events.PPOutcomeContinue)
		}

		b.publish(t, events.UploadReady{UploadID: id, Filename: "clean.txt"})
		// Expected from service.go ("the storage provider thinks the upload is done - so no
		// need to keep it any more"). Known defect: the record is deleted and then written back
		// by the generic storePP at the end of handleEvent, so this test fails on purpose.
		waitUntil(t, "upload removed from the KV store after a successful UploadReady (deleted record is written back)", func() bool {
			// nats-js-kv answers a deleted key with no records and no error
			recs, err := kv.Read(id)
			return errors.Is(err, microstore.ErrNotFound) || (err == nil && len(recs) == 0)
		})
	})

	t.Run("IT-PNA-04 infected outcome delete is propagated", func(t *testing.T) {
		id := newUploadID("IT-PNA-04")
		b.publish(t, bytesReceived(id, "http://storage.invalid/"+id, "virus.txt", 68))
		b.waitFor(t, typeStartStep, id, nil)

		b.publish(t, stepFinished(id, events.PPOutcomeDelete, true))

		var fin events.PostprocessingFinished
		b.waitFor(t, typePPFinished, id, nil).decode(t, &fin)
		if fin.Outcome != events.PPOutcomeDelete {
			t.Fatalf("PostprocessingFinished.Outcome = %q, want %q", fin.Outcome, events.PPOutcomeDelete)
		}
	})

	t.Run("IT-PNA-05 retry outcome restarts the step and aborts after max retries", func(t *testing.T) {
		id := newUploadID("IT-PNA-05")
		b.publish(t, bytesReceived(id, "http://storage.invalid/"+id, "flaky.txt", 10))

		// the stub antivirus answers "retry" every time: ppMaxRetries retries, then abort
		for attempt := 1; attempt <= ppMaxRetries+1; attempt++ {
			waitUntil(t, "StartPostprocessingStep attempt", func() bool { return b.count(typeStartStep, id) >= attempt })
			b.publish(t, stepFinished(id, events.PPOutcomeRetry, false))
			if attempt <= ppMaxRetries {
				b.waitFor(t, typePPRetry, id, func(e busEvent) bool {
					var r events.PostprocessingRetry
					e.decode(t, &r)
					return r.Failures == attempt
				})
			}
		}

		var fin events.PostprocessingFinished
		b.waitFor(t, typePPFinished, id, nil).decode(t, &fin)
		if fin.Outcome != events.PPOutcomeAbort {
			t.Fatalf("PostprocessingFinished.Outcome = %q, want %q", fin.Outcome, events.PPOutcomeAbort)
		}
		if n := b.count(typeStartStep, id); n != ppMaxRetries+1 {
			t.Fatalf("antivirus step started %d times, want %d", n, ppMaxRetries+1)
		}
	})

	t.Run("IT-PNA-06 contract consumer side: postprocessing accepts the golden message", func(t *testing.T) {
		id := newUploadID("IT-PNA-06")
		b.publish(t, bytesReceived(id, "http://storage.invalid/"+id, "contract.txt", 10))
		b.waitFor(t, typeStartStep, id, nil)

		b.publishRaw(t, typeStepFinished, goldenStepFinishedFor(t, id, string(events.PPOutcomeAbort)))

		var fin events.PostprocessingFinished
		b.waitFor(t, typePPFinished, id, nil).decode(t, &fin)
		if fin.Outcome != events.PPOutcomeAbort {
			t.Fatalf("PostprocessingFinished.Outcome = %q, want %q (taken from the golden message)", fin.Outcome, events.PPOutcomeAbort)
		}
	})

	t.Run("IT-PNA-07 fault: step result for an upload missing in the store", func(t *testing.T) {
		ghost := newUploadID("IT-PNA-07-ghost")
		b.publish(t, stepFinished(ghost, events.PPOutcomeContinue, false))
		b.expectNone(t, typePPFinished, ghost)

		// postprocessing survived the fault and still processes uploads
		id := newUploadID("IT-PNA-07")
		b.publish(t, bytesReceived(id, "http://storage.invalid/"+id, "after-fault.txt", 10))
		b.waitFor(t, typeStartStep, id, nil)
	})
}

// --- helpers ------------------------------------------------------------------------------

func bytesReceived(id, url, name string, size uint64) events.BytesReceived {
	return events.BytesReceived{
		UploadID:      id,
		URL:           url,
		Filename:      name,
		Filesize:      size,
		ExecutingUser: &user.User{Id: &user.UserId{Idp: "https://idp.example", OpaqueId: "user-" + id}, Username: "tester"},
		ResourceID:    &provider.ResourceId{StorageId: "storage", SpaceId: "space", OpaqueId: "res-" + id},
	}
}

func stepFinished(id string, outcome events.PostprocessingOutcome, infected bool) events.PostprocessingStepFinished {
	return events.PostprocessingStepFinished{
		UploadID:     id,
		FinishedStep: events.PPStepAntivirus,
		Outcome:      outcome,
		Result:       events.VirusscanResult{Infected: infected},
	}
}

// storedPP is the part of the postprocessing record the tests look at.
type storedPP struct {
	ID       string
	Finished bool
	Failures int
	Status   struct {
		CurrentStep string
		Outcome     string
	}
}

func readPP(t testing.TB, kv microstore.Store, id string) storedPP {
	t.Helper()
	var recs []*microstore.Record
	waitUntil(t, "upload stored in the KV store", func() bool {
		var err error
		recs, err = kv.Read(id)
		return err == nil && len(recs) == 1
	})
	var pp storedPP
	if err := json.Unmarshal(recs[0].Value, &pp); err != nil {
		t.Fatalf("stored upload is not valid JSON: %v", err)
	}
	return pp
}
