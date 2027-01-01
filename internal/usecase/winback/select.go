package winback

// Step is a win-back email day (1, 3, or 7 after signup).
type Step int

const (
	StepD1 Step = 1
	StepD3 Step = 3
	StepD7 Step = 7
)

// SelectNextStep picks the lowest pending step that is due, or false when none.
// daysSinceSignup is whole VN civil days after the signup date (0 on signup day).
// sent maps step -> true for completed steps.
func SelectNextStep(daysSinceSignup int, sent map[int]bool) (Step, bool) {
	if daysSinceSignup < 1 {
		return 0, false
	}
	order := []Step{StepD1, StepD3, StepD7}
	for _, s := range order {
		if sent[int(s)] {
			continue
		}
		if daysSinceSignup >= int(s) {
			return s, true
		}
	}
	// After day 7, still deliver any missed step once.
	if daysSinceSignup > 7 {
		for _, s := range order {
			if !sent[int(s)] {
				return s, true
			}
		}
	}
	return 0, false
}

// SequenceComplete reports whether all three steps were sent.
func SequenceComplete(sent map[int]bool) bool {
	return sent[1] && sent[3] && sent[7]
}