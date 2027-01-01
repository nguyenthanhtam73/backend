package winback

// Step is a win-back email day (1, 3, or 7 after signup).
type Step int

const (
	StepD1 Step = 1
	StepD3 Step = 3
	StepD7 Step = 7
)

// SelectNextStep picks the latest due unsent step for daysSinceSignup in 1..7.
// D1 only on exactly day 1; if missed it is never sent. D3/D7 use latest-due rules. days > 7 → none.
func SelectNextStep(daysSinceSignup int, sent map[int]bool) (Step, bool) {
	if daysSinceSignup < 1 || daysSinceSignup > 7 {
		return 0, false
	}
	if sent == nil {
		sent = map[int]bool{}
	}
	if daysSinceSignup >= 7 {
		if !sent[7] {
			return StepD7, true
		}
		return 0, false
	}
	if daysSinceSignup >= 3 {
		if !sent[3] {
			return StepD3, true
		}
		return 0, false
	}
	if daysSinceSignup == 1 && !sent[1] {
		return StepD1, true
	}
	return 0, false
}

// SequenceComplete reports whether all three steps were sent.
func SequenceComplete(sent map[int]bool) bool {
	return sent[1] && sent[3] && sent[7]
}
