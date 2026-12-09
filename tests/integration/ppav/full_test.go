//go:build integration

package ppav

import (
	"testing"

	"github.com/opencloud-eu/reva/v3/pkg/events"
)

// Sandwich step 3 (target layer, both halves meet): postprocessing + NATS (events and KV) +
// antivirus + ClamAV, all real. Driver: the test publishes BytesReceived, as the storage
// provider does. Stub: stubStorage serves the files.
//
// Run: go test -tags integration ./tests/integration/ppav -run TestFull -v

func TestFull(t *testing.T) {
	natsAddr := requireEnv(t, envNATS)
	clamAddr := requireEnv(t, envClamAV)
	b := newBus(t, natsAddr)
	storage := newStubStorage(t)
	proxy := newClamProxy(t, clamAddr)
	startPostprocessing(t, natsAddr, string(events.PPStepAntivirus))
	startAntivirus(t, natsAddr, proxy.socket())
	kv := newPPStore(natsAddr)

	t.Run("IT-PNA-17 main flow: clean upload is scanned and released", func(t *testing.T) {
		id := newUploadID("IT-PNA-17")
		content := []byte("quarterly report, nothing to see here")
		b.publish(t, bytesReceived(id, storage.put(id, content, 0), "report.txt", uint64(len(content))))

		var fin events.PostprocessingFinished
		b.waitFor(t, typePPFinished, id, nil).decode(t, &fin)
		if fin.Outcome != events.PPOutcomeContinue {
			t.Fatalf("PostprocessingFinished.Outcome = %q, want %q; trail %s", fin.Outcome, events.PPOutcomeContinue, b.describe(id))
		}

		// what crossed each connector
		var step events.PostprocessingStepFinished
		b.waitFor(t, typeStepFinished, id, nil).decode(t, &step)
		if res := virusResult(t, step); res.Infected {
			t.Fatalf("clean file reported infected: %+v", res)
		}
		if len(storage.requestsFor(id)) == 0 {
			t.Fatalf("antivirus never downloaded the file")
		}
		if rec := readPP(t, kv, id); rec.Status.CurrentStep != string(events.PPStepFinished) || rec.Status.Outcome != string(events.PPOutcomeContinue) {
			t.Fatalf("stored status = %+v, want finished/continue", rec.Status)
		}
		assertOrder(t, b, id, typeBytesReceived, typeStartStep, typeStepFinished, typePPFinished)
	})

	t.Run("IT-PNA-18 error flow: infected upload is marked for deletion", func(t *testing.T) {
		id := newUploadID("IT-PNA-18")
		b.publish(t, bytesReceived(id, storage.put(id, eicar, 0), "eicar.com", uint64(len(eicar))))

		var fin events.PostprocessingFinished
		b.waitFor(t, typePPFinished, id, nil).decode(t, &fin)
		if fin.Outcome != events.PPOutcomeDelete {
			t.Fatalf("PostprocessingFinished.Outcome = %q, want %q; trail %s", fin.Outcome, events.PPOutcomeDelete, b.describe(id))
		}
		var step events.PostprocessingStepFinished
		b.waitFor(t, typeStepFinished, id, nil).decode(t, &step)
		if res := virusResult(t, step); !res.Infected {
			t.Fatalf("EICAR not reported infected: %+v", res)
		}
		if rec := readPP(t, kv, id); rec.Status.Outcome != string(events.PPOutcomeDelete) {
			t.Fatalf("stored outcome = %q, want %q", rec.Status.Outcome, events.PPOutcomeDelete)
		}
		assertOrder(t, b, id, typeBytesReceived, typeStartStep, typeStepFinished, typePPFinished)
	})

	t.Run("IT-PNA-19 error flow: storage fails once, the scan is retried and succeeds", func(t *testing.T) {
		id := newUploadID("IT-PNA-19")
		content := []byte("second time lucky")
		b.publish(t, bytesReceived(id, storage.put(id, content, 1), "retry.txt", uint64(len(content))))

		var fin events.PostprocessingFinished
		b.waitFor(t, typePPFinished, id, nil).decode(t, &fin)
		if fin.Outcome != events.PPOutcomeContinue {
			t.Fatalf("PostprocessingFinished.Outcome = %q, want %q; trail %s", fin.Outcome, events.PPOutcomeContinue, b.describe(id))
		}
		b.waitFor(t, typePPRetry, id, nil)
		if n := b.count(typeStartStep, id); n < 2 {
			t.Fatalf("antivirus step started %d times, want at least 2 (one retry)", n)
		}
		if n := len(storage.requestsFor(id)); n < 2 {
			t.Fatalf("storage got %d downloads, want at least 2", n)
		}
	})
}

// assertOrder checks that the given event types appear, in this order, in the trail of the
// upload (other events may be interleaved).
func assertOrder(t testing.TB, b *bus, id string, want ...string) {
	t.Helper()
	trail := b.trail(id)
	i := 0
	for _, typ := range trail {
		if i < len(want) && typ == want[i] {
			i++
		}
	}
	if i != len(want) {
		t.Fatalf("event order %v not found in trail %s", want, b.describe(id))
	}
}
