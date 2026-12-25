package domain

import (
	"encoding/json"
	"testing"
)

func TestRoutineAllStepsDone(t *testing.T) {
	done := json.RawMessage(`[{"id":"a","title":"A","completed":true}]`)
	partial := json.RawMessage(`[{"id":"a","title":"A","completed":true},{"id":"b","title":"B","completed":false}]`)
	if !RoutineAllStepsDone(done, nil) {
		t.Fatal("morning only")
	}
	if RoutineAllStepsDone(done, partial) {
		t.Fatal("evening still open")
	}
	if RoutineAllStepsDone(nil, nil) || RoutineAllStepsDone(json.RawMessage(`[]`), nil) || RoutineAllStepsDone(json.RawMessage(`null`), json.RawMessage(`null`)) {
		t.Fatal("empty routine is not complete")
	}
	idOnly := json.RawMessage(`[{"id":"wash","title":"  ","completed":true}]`)
	if !RoutineAllStepsDone(idOnly, json.RawMessage(`[]`)) {
		t.Fatal("id-only step counts")
	}
	blank := json.RawMessage(`[{"id":"","title":"","completed":true}]`)
	if RoutineAllStepsDone(blank, nil) {
		t.Fatal("blank step is not a routine")
	}
	legacy := json.RawMessage(`["Rửa mặt","Kem"]`)
	if RoutineAllStepsDone(legacy, nil) {
		t.Fatal("legacy strings are not ticked")
	}
	if RoutineAllStepsDone(json.RawMessage(`["", "  "]`), nil) {
		t.Fatal("blank legacy lines are not a routine")
	}
}

func TestRoutineOneSessionDone(t *testing.T) {
	done := json.RawMessage(`[{"id":"a","title":"A","completed":true}]`)
	partial := json.RawMessage(`[{"id":"a","title":"A","completed":true},{"id":"b","title":"B","completed":false}]`)
	if !RoutineOneSessionDone(done) {
		t.Fatal("ticked session")
	}
	if RoutineOneSessionDone(partial) || RoutineOneSessionDone(nil) || RoutineOneSessionDone(json.RawMessage(`[]`)) {
		t.Fatal("open or empty session")
	}
	if RoutineOneSessionDone(json.RawMessage(`["Rửa mặt"]`)) {
		t.Fatal("legacy strings are not ticked")
	}
}

func TestRoutineSessionDone(t *testing.T) {
	morning := json.RawMessage(`[{"id":"a","title":"A","completed":true}]`)
	eveningOpen := json.RawMessage(`[{"id":"b","title":"B","completed":false}]`)
	eveningDone := json.RawMessage(`[{"id":"b","title":"B","completed":true}]`)
	if !RoutineSessionDone(morning, eveningOpen) {
		t.Fatal("a finished morning counts while evening is still open")
	}
	if !RoutineSessionDone(eveningOpen, eveningDone) {
		t.Fatal("a finished evening counts while morning is still open")
	}
	if !RoutineSessionDone(morning, nil) {
		t.Fatal("morning only")
	}
	if RoutineSessionDone(eveningOpen, nil) || RoutineSessionDone(nil, nil) || RoutineSessionDone(json.RawMessage(`[]`), json.RawMessage(`[]`)) {
		t.Fatal("no finished session")
	}
	if RoutineSessionDone(json.RawMessage(`["Rửa mặt"]`), nil) {
		t.Fatal("legacy strings are not a finished session")
	}
	if !RoutineAllStepsDone(morning, eveningDone) {
		t.Fatal("both sessions are the full routine")
	}
	if RoutineAllStepsDone(morning, eveningOpen) {
		t.Fatal("one open session is not the both-sessions bonus")
	}
}

func TestRoutineAnyStepDone(t *testing.T) {
	partial := json.RawMessage(`[{"id":"wash","completed":false},{"id":"spf","completed":true}]`)
	open := json.RawMessage(`[{"id":"wash","completed":false}]`)
	if !RoutineAnyStepDone(partial, nil) || !RoutineAnyStepDone(open, partial) {
		t.Fatal("one tick on either side is enough")
	}
	for name, raw := range map[string]json.RawMessage{
		"nil":    nil,
		"empty":  json.RawMessage(`[]`),
		"open":   open,
		"blank":  json.RawMessage(`[{"id":" ","title":"","completed":true}]`),
		"legacy": json.RawMessage(`["Rửa mặt"]`),
	} {
		if RoutineAnyStepDone(raw, raw) {
			t.Fatalf("%s counted", name)
		}
	}
}
