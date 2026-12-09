//go:build integration

package ppav

import (
	"fmt"
	"strings"
	"testing"

	user "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/opencloud-eu/reva/v3/pkg/events"
)

// Sandwich step 2 (bottom): antivirus + NATS + ClamAV (real clamd).
// Driver: the test publishes StartPostprocessingStep, as postprocessing does.
// Stub:   stubStorage serves the file antivirus downloads (outside the sub-structure).
// Faults: clamProxy sits between antivirus and ClamAV.
//
// Run: go test -tags integration ./tests/integration/ppav -run TestBottom -v

func TestBottom(t *testing.T) {
	natsAddr := requireEnv(t, envNATS)
	clamAddr := requireEnv(t, envClamAV)
	b := newBus(t, natsAddr)
	storage := newStubStorage(t)
	proxy := newClamProxy(t, clamAddr)
	startAntivirus(t, natsAddr, proxy.socket())

	// scan publishes a StartPostprocessingStep for a file and returns the antivirus answer.
	scan := func(t *testing.T, tc string, content []byte, size uint64, failFirst int) (string, events.PostprocessingStepFinished) {
		t.Helper()
		id := newUploadID(tc)
		url := storage.put(id, content, failFirst)
		b.publish(t, startStep(id, url, tc+".bin", size, events.PPStepAntivirus))
		var fin events.PostprocessingStepFinished
		b.waitFor(t, typeStepFinished, id, nil).decode(t, &fin)
		return id, fin
	}

	t.Run("IT-PNA-08 connectivity antivirus-NATS, antivirus-ClamAV, antivirus-storage", func(t *testing.T) {
		before := proxy.conns.Load()
		id, fin := scan(t, "IT-PNA-08", []byte("hello, this file is clean"), 25, 0)

		res := virusResult(t, fin)
		if fin.Outcome != events.PPOutcomeContinue || res.Infected {
			t.Fatalf("got outcome %q infected=%v (%s), want continue and not infected", fin.Outcome, res.Infected, res.ErrorMsg)
		}
		if fin.FinishedStep != events.PPStepAntivirus {
			t.Fatalf("FinishedStep = %q, want %q", fin.FinishedStep, events.PPStepAntivirus)
		}
		// the scanned resource must be the one that was asked for (added after defect M5)
		if got := res.ResourceID.GetOpaqueId(); got != "res-"+id {
			t.Fatalf("Result.ResourceID opaque id = %q, want %q", got, "res-"+id)
		}
		if n := len(storage.requestsFor(id)); n == 0 {
			t.Fatalf("antivirus never downloaded the file from storage")
		}
		if proxy.conns.Load() == before {
			t.Fatalf("antivirus never opened a connection to ClamAV")
		}
	})

	t.Run("IT-PNA-09 EICAR is reported infected with the configured outcome", func(t *testing.T) {
		_, fin := scan(t, "IT-PNA-09", eicar, uint64(len(eicar)), 0)

		res := virusResult(t, fin)
		if !res.Infected {
			t.Fatalf("EICAR not reported as infected: %+v", res)
		}
		if !strings.Contains(strings.ToLower(res.Description), "eicar") {
			t.Errorf("Description = %q, want the ClamAV signature name (contains eicar)", res.Description)
		}
		if fin.Outcome != events.PPOutcomeDelete {
			t.Fatalf("Outcome = %q, want %q (ANTIVIRUS_INFECTED_FILE_HANDLING)", fin.Outcome, events.PPOutcomeDelete)
		}
	})

	t.Run("IT-PNA-10 boundary: empty file is not downloaded nor scanned", func(t *testing.T) {
		id, fin := scan(t, "IT-PNA-10", nil, 0, 0)
		if fin.Outcome != events.PPOutcomeContinue {
			t.Fatalf("Outcome = %q, want %q", fin.Outcome, events.PPOutcomeContinue)
		}
		if reqs := storage.requestsFor(id); len(reqs) != 0 {
			t.Fatalf("empty file was downloaded: %+v", reqs)
		}
	})

	t.Run("IT-PNA-11 boundary: max scan size, partial download above it", func(t *testing.T) {
		cases := []struct {
			size      int
			wantRange string
		}{
			{maxScanSize - 1, ""},
			{maxScanSize, ""},
			{maxScanSize + 1, fmt.Sprintf("bytes=0-%d", maxScanSize-1)},
		}
		for _, c := range cases {
			content := []byte(strings.Repeat("a", c.size))
			id, fin := scan(t, fmt.Sprintf("IT-PNA-11-%d", c.size), content, uint64(c.size), 0)
			if fin.Outcome != events.PPOutcomeContinue {
				t.Errorf("size %d: Outcome = %q (%s), want %q", c.size, fin.Outcome, virusResult(t, fin).ErrorMsg, events.PPOutcomeContinue)
			}
			reqs := storage.requestsFor(id)
			if len(reqs) == 0 {
				t.Errorf("size %d: file not downloaded", c.size)
				continue
			}
			if reqs[0].Range != c.wantRange {
				t.Errorf("size %d: Range header = %q, want %q", c.size, reqs[0].Range, c.wantRange)
			}
		}
	})

	t.Run("IT-PNA-12 antivirus ignores steps that are not virusscan", func(t *testing.T) {
		id := newUploadID("IT-PNA-12")
		url := storage.put(id, []byte("policies only"), 0)
		b.publish(t, startStep(id, url, "p.txt", 13, events.PPStepPolicies))
		b.expectNone(t, typeStepFinished, id)
		if reqs := storage.requestsFor(id); len(reqs) != 0 {
			t.Fatalf("antivirus downloaded a file for a policies step: %+v", reqs)
		}
	})

	t.Run("IT-PNA-13 fault: storage answers 500", func(t *testing.T) {
		_, fin := scan(t, "IT-PNA-13", []byte("unreachable"), 11, 1000)
		res := virusResult(t, fin)
		if fin.Outcome != events.PPOutcomeRetry {
			t.Fatalf("Outcome = %q, want %q", fin.Outcome, events.PPOutcomeRetry)
		}
		if !strings.Contains(res.ErrorMsg, "500") {
			t.Fatalf("ErrorMsg = %q, want it to mention status 500", res.ErrorMsg)
		}
	})

	t.Run("IT-PNA-14 fault: ClamAV does not answer", func(t *testing.T) {
		proxy.set(modeBlackhole)
		defer proxy.set(modePass)
		_, fin := scan(t, "IT-PNA-14", []byte("nobody answers"), 14, 0)
		res := virusResult(t, fin)
		if fin.Outcome != events.PPOutcomeRetry {
			t.Fatalf("Outcome = %q, want %q", fin.Outcome, events.PPOutcomeRetry)
		}
		if !strings.Contains(res.ErrorMsg, "time out") {
			t.Fatalf("ErrorMsg = %q, want a scan timeout", res.ErrorMsg)
		}
	})

	t.Run("IT-PNA-15 fault: ClamAV drops the connection, then recovers", func(t *testing.T) {
		proxy.set(modeDrop)
		_, fin := scan(t, "IT-PNA-15", []byte("dropped"), 7, 0)
		res := virusResult(t, fin)
		if fin.Outcome != events.PPOutcomeRetry || res.Infected {
			t.Fatalf("got outcome %q infected=%v, want retry and not infected (a dropped scan must never pass as clean)", fin.Outcome, res.Infected)
		}
		if res.ErrorMsg == "" {
			t.Fatalf("ErrorMsg is empty, want the reason of the failed scan")
		}

		proxy.set(modePass)
		_, fin = scan(t, "IT-PNA-15-recovered", eicar, uint64(len(eicar)), 0)
		if !virusResult(t, fin).Infected {
			t.Fatalf("after the connection is back EICAR must be detected again")
		}
	})

	// Runs last: checks every message antivirus published during this suite.
	t.Run("IT-PNA-16 contract provider side: antivirus messages satisfy the contract", func(t *testing.T) {
		checked := 0
		for _, e := range b.snapshot() {
			if e.Type != typeStepFinished {
				continue
			}
			checked++
			if v := checkStepFinishedContract(e.Raw); len(v) > 0 {
				t.Errorf("message for upload %s breaks the contract: %v\npayload: %s", e.uploadID(), v, e.Raw)
			}
		}
		if checked == 0 {
			t.Fatalf("no PostprocessingStepFinished seen on the bus")
		}
		t.Logf("%d messages checked against the contract", checked)
	})
}

func startStep(id, url, name string, size uint64, step events.Postprocessingstep) events.StartPostprocessingStep {
	return events.StartPostprocessingStep{
		UploadID:      id,
		URL:           url,
		Filename:      name,
		Filesize:      size,
		StepToStart:   step,
		ExecutingUser: &user.User{Id: &user.UserId{Idp: "https://idp.example", OpaqueId: "user-" + id}, Username: "tester"},
		ResourceID:    &provider.ResourceId{StorageId: "storage", SpaceId: "space", OpaqueId: "res-" + id},
	}
}

// virusResult extracts the VirusscanResult (the Unmarshal of the event already converts it).
func virusResult(t testing.TB, fin events.PostprocessingStepFinished) events.VirusscanResult {
	t.Helper()
	if fin.Result == nil {
		t.Fatalf("PostprocessingStepFinished has no Result")
	}
	res, ok := asVirusscanResult(fin.Result)
	if !ok {
		t.Fatalf("Result is not a VirusscanResult: %#v", fin.Result)
	}
	return res
}
