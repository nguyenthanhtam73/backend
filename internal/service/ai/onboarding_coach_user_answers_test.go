package ai

import (
	"strings"
	"testing"
)

func TestNormalizeOnboardingCoachUserAnswers(t *testing.T) {
	t.Parallel()
	got := NormalizeOnboardingCoachUserAnswers(
		" clear_acne ",
		"acne, hyperpigmentation, unknown_thing",
		"combo",
	)
	if got.Goal != "clear_acne" || got.SkinTypeSelf != "combo" {
		t.Fatalf("goal/skin: %+v", got)
	}
	if len(got.Concerns) != 2 || got.Concerns[0] != "acne" || got.Concerns[1] != "hyperpigmentation" {
		t.Fatalf("concerns=%v", got.Concerns)
	}
	long := stringsRepeat("a", maxOnboardingAnswerFieldRunes+1)
	if g := NormalizeOnboardingCoachUserAnswers(long, "", ""); g.Any() {
		t.Fatal("long goal must be dropped")
	}
	many := NormalizeOnboardingCoachUserAnswers("", strings.Join([]string{
		"acne", "dryness", "redness", "large_pores", "dullness", "dehydration", "uneven_texture",
	}, ","), "")
	if len(many.Concerns) != maxOnboardingAnalyzeConcerns {
		t.Fatalf("cap concerns: %d", len(many.Concerns))
	}
}

func stringsRepeat(s string, n int) string {
	out := make([]byte, 0, len(s)*n)
	for i := 0; i < n; i++ {
		out = append(out, s...)
	}
	return string(out)
}
