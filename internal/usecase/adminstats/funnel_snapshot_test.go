package adminstats

import (
	"encoding/json"
	"testing"
)

func TestHasOnboardingSnapshot(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "missing", raw: "", want: false},
		{name: "null", raw: "null", want: false},
		{name: "null padded", raw: "  null  ", want: false},
		{name: "empty object", raw: "{}", want: false},
		{name: "empty object spaced", raw: "{ }", want: false},
		{name: "empty array", raw: "[]", want: false},
		{name: "empty array spaced", raw: "[ ]", want: false},
		{name: "complete", raw: `{"completed_via":"onboarding_v1"}`, want: true},
		{name: "complete spaced", raw: ` { "completed_via" : "onboarding_v1" } `, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var raw json.RawMessage
			if tc.raw != "" {
				raw = json.RawMessage(tc.raw)
			}
			if got := hasOnboardingSnapshot(raw); got != tc.want {
				t.Fatalf("hasOnboardingSnapshot(%q)=%v want %v", tc.raw, got, tc.want)
			}
		})
	}
}