package domain

import (
	"encoding/json"
	"slices"
	"strings"
)

// RoutineAllStepsDone reports whether every stored morning and evening step
// is ticked. An empty checklist is not done. A legacy list of strings is not
// done, because those rows have no completed flag. Blank steps (no id and no
// title) are ignored. This is the glow routine bonus: finishing both sessions
// adds that point once for the day. Bé Da missed days use RoutineAnyStepDone,
// and the room care streak uses RoutineSessionDone, so a day can count there
// while this stays false.
func RoutineAllStepsDone(morning, evening json.RawMessage) bool {
	steps := append(routineStoredSteps(morning), routineStoredSteps(evening)...)
	if len(steps) == 0 {
		return false
	}
	for _, done := range steps {
		if !done {
			return false
		}
	}
	return true
}

// RoutineAnyStepDone reports whether at least one stored morning or evening
// step is ticked. This is the Bé Da care day: it keeps her from sulking and
// earns no glow point.
func RoutineAnyStepDone(morning, evening json.RawMessage) bool {
	return slices.Contains(routineStoredSteps(morning), true) ||
		slices.Contains(routineStoredSteps(evening), true)
}

// RoutineSessionDone reports whether at least one session is fully done.
// A session is fully done when it stores at least one real step and every
// one of those steps is ticked. The other session may be empty or still open.
// An empty checklist is not done. This is the room care-streak day.
func RoutineSessionDone(morning, evening json.RawMessage) bool {
	return RoutineOneSessionDone(morning) || RoutineOneSessionDone(evening)
}

// RoutineOneSessionDone reports whether one stored session (the morning JSON
// or the evening JSON) is fully ticked. An empty checklist is not done. A
// legacy list of strings is not done. Blank steps are ignored. The daily
// quest chest uses this for the session being claimed. RoutineSessionDone
// is the same predicate on either side.
func RoutineOneSessionDone(raw json.RawMessage) bool {
	return routineSessionComplete(raw)
}

func routineSessionComplete(raw json.RawMessage) bool {
	steps := routineStoredSteps(raw)
	if len(steps) == 0 {
		return false
	}
	for _, done := range steps {
		if !done {
			return false
		}
	}
	return true
}

// routineStoredSteps returns one bool per step that counts. True means that
// step is ticked. The shape matches the mascot checklist decoder: objects
// need an id or a title, and legacy string arrays are unticked.
func routineStoredSteps(raw json.RawMessage) []bool {
	if len(strings.TrimSpace(string(raw))) == 0 || string(raw) == "null" {
		return nil
	}
	var steps []struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Completed bool   `json:"completed"`
	}
	if err := json.Unmarshal(raw, &steps); err != nil {
		var lines []string
		if err := json.Unmarshal(raw, &lines); err != nil {
			return nil
		}
		out := make([]bool, 0, len(lines))
		for _, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			out = append(out, false)
		}
		return out
	}
	out := make([]bool, 0, len(steps))
	for _, step := range steps {
		if strings.TrimSpace(step.Title) == "" && strings.TrimSpace(step.ID) == "" {
			continue
		}
		out = append(out, step.Completed)
	}
	return out
}
