//go:build integration

package ppav

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Contract of the message antivirus (provider) sends to postprocessing (consumer) over NATS
// when a virus scan finishes: events.PostprocessingStepFinished with FinishedStep "virusscan".
//
// Both sides are checked against the same artifacts:
//   - provider side (bottom suite): every message antivirus really publishes must satisfy
//     checkStepFinishedContract.
//   - consumer side (top suite): postprocessing must accept the golden message
//     (testdata/stepfinished_virusscan.json), written by hand from this contract and not
//     produced by the Go structs, and act on it.

const goldenStepFinished = "testdata/stepfinished_virusscan.json"

var contractOutcomes = []string{"continue", "delete", "abort", "retry"}

// checkStepFinishedContract returns every clause of the contract the raw payload violates.
func checkStepFinishedContract(raw []byte) []string {
	var violations []string
	fail := func(format string, a ...any) { violations = append(violations, fmt.Sprintf(format, a...)) }

	var msg map[string]any
	if err := json.Unmarshal(raw, &msg); err != nil {
		return []string{"payload is not a JSON object: " + err.Error()}
	}

	str := func(obj map[string]any, key string, nonEmpty bool) string {
		v, ok := obj[key]
		if !ok {
			fail("missing field %q", key)
			return ""
		}
		s, ok := v.(string)
		if !ok {
			fail("field %q must be a string, got %T", key, v)
			return ""
		}
		if nonEmpty && s == "" {
			fail("field %q must not be empty", key)
		}
		return s
	}

	str(msg, "UploadID", true)
	str(msg, "Filename", false)
	if step := str(msg, "FinishedStep", true); step != "" && step != "virusscan" {
		fail("FinishedStep must be %q, got %q", "virusscan", step)
	}
	if out := str(msg, "Outcome", true); out != "" && !contains(contractOutcomes, out) {
		fail("Outcome must be one of %v, got %q", contractOutcomes, out)
	}
	// a present key is not enough: null (a field the provider forgot to fill) breaks the
	// contract too. This clause was strengthened after the injected defect M5 went undetected.
	if u, ok := msg["ExecutingUser"].(map[string]any); !ok {
		fail("field %q must be an object, got %T", "ExecutingUser", msg["ExecutingUser"])
	} else if id, ok := u["id"].(map[string]any); !ok || id["opaque_id"] == "" || id["opaque_id"] == nil {
		fail("ExecutingUser.id.opaque_id must not be empty")
	}

	res, ok := msg["Result"].(map[string]any)
	if !ok {
		fail("field %q must be an object, got %T", "Result", msg["Result"])
		return violations
	}
	if _, ok := res["Infected"].(bool); !ok {
		fail("Result.Infected must be a boolean, got %T", res["Infected"])
	}
	str(res, "Description", false)
	str(res, "ErrorMsg", false)
	if d := str(res, "Scandate", true); d != "" {
		if _, err := time.Parse(time.RFC3339Nano, d); err != nil {
			fail("Result.Scandate must be an RFC 3339 date, got %q", d)
		}
	}
	if rid, ok := res["ResourceID"].(map[string]any); !ok {
		fail("field %q must be an object, got %T", "Result.ResourceID", res["ResourceID"])
	} else if rid["opaque_id"] == "" || rid["opaque_id"] == nil {
		fail("Result.ResourceID.opaque_id must not be empty")
	}
	return violations
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// goldenStepFinishedFor returns the golden message for the given upload and outcome.
func goldenStepFinishedFor(t testing.TB, uploadID, outcome string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(goldenStepFinished))
	if err != nil {
		t.Fatalf("cannot read golden message: %v", err)
	}
	s := strings.ReplaceAll(string(b), "{{UPLOAD_ID}}", uploadID)
	s = strings.ReplaceAll(s, "{{OUTCOME}}", outcome)
	if v := checkStepFinishedContract([]byte(s)); len(v) > 0 {
		t.Fatalf("the golden message itself breaks the contract: %v", v)
	}
	return []byte(s)
}
