package winback

import "testing"

func TestSelectNextStep(t *testing.T) {
	t.Parallel()
	cases := []struct {
		days int
		sent map[int]bool
		want Step
		ok   bool
	}{
		{0, nil, 0, false},
		{8, nil, 0, false},
		{1, nil, StepD1, true},
		{2, nil, StepD1, true},
		{2, map[int]bool{1: true}, 0, false},
		{3, nil, StepD3, true},
		{5, nil, StepD3, true},
		{5, map[int]bool{1: true}, StepD3, true},
		{6, map[int]bool{3: true}, 0, false},
		{7, map[int]bool{3: true}, StepD7, true},
		{7, map[int]bool{1: true, 3: true}, StepD7, true},
		{10, map[int]bool{3: true}, 0, false},
	}
	for _, tc := range cases {
		got, ok := SelectNextStep(tc.days, tc.sent)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("days=%d sent=%v got=%d,%v want=%d,%v", tc.days, tc.sent, got, ok, tc.want, tc.ok)
		}
	}
}