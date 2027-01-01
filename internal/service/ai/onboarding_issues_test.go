package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestMapConcernTypeToOnboardingIssueID(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"inflammatory_acne": "acne",
		"comedones":         "acne",
		"pih":               "dark_spots",
		"oiliness":          "oily",
		"uneven_tone":       "uneven_tone",
		"wrinkles":          "fine_lines",
		"dry_lips":          "",
	}
	for in, want := range cases {
		if got := MapConcernTypeToOnboardingIssueID(in); got != want {
			t.Fatalf("%s -> %q want %q", in, got, want)
		}
	}
}

func TestNormalizeOnboardingIssues_NoInferredZones(t *testing.T) {
	t.Parallel()
	raw := []onboardingIssueRaw{{
		ID: "acne", Level: "moderate", Zones: nil,
		Why:   "Vài nốt đỏ nhẹ trên cằm.",
		Use:   []string{"gel rửa mặt dịu nhẹ"},
		Avoid: []string{"nặn mụn"},
	}}
	got := normalizeOnboardingIssuesFromModel(raw, "vi")
	if len(got) != 1 || len(got[0].Zones) != 0 {
		t.Fatalf("zones must stay empty: %+v", got)
	}
}

func TestAlignSummaryWithIssues_FallbackWhenMismatch(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild", Why: "Nốt đỏ trên cằm."},
		{ID: "dark_spots", Level: "mild", Why: "Vài đốm thâm nhẹ."},
	}
	bad := "Da bạn đang khô và bong tróc nhiều." // dryness not in issues
	got := alignOnboardingSummaryWithIssues(bad, issues, "vi")
	if strings.Contains(strings.ToLower(got), "khô") {
		t.Fatalf("fallback should track issues only: %q", got)
	}
	if !strings.Contains(got, "mụn") {
		t.Fatalf("must mention top issue: %q", got)
	}
}

func TestAlignSummaryWithIssues_KeepsConsistentSummary(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "moderate", Why: "Nốt đỏ trên má."},
	}
	good := "Trên ảnh thấy vài nốt mụn viêm ở má."
	got := alignOnboardingSummaryWithIssues(good, issues, "vi")
	if got != good {
		t.Fatalf("keep consistent summary, got %q", got)
	}
}

func TestSynthesizeIssuesFromConcernTypes_EmptyZones(t *testing.T) {
	t.Parallel()
	got := synthesizeOnboardingIssuesFromConcernTypes(
		[]string{"oiliness", "large_pores"}, SeverityModerate, "vi",
	)
	if len(got) < 2 {
		t.Fatalf("got %+v", got)
	}
	for _, iss := range got {
		if len(iss.Zones) != 0 {
			t.Fatalf("synthesized zones must be empty: %+v", iss)
		}
	}
}

func TestNormalizeOnboardingCoachUserAnswers_EvenToneAndOily(t *testing.T) {
	t.Parallel()
	got := NormalizeOnboardingCoachUserAnswers("even_tone", "oily,large_pores", "combo")
	if got.Goal != "even_tone" || len(got.Concerns) != 2 || got.Concerns[0] != "oily" {
		t.Fatalf("%+v", got)
	}
	if friendlyOnboardingGoal("even_tone", "vi") != "đều màu da" {
		t.Fatal("goal label")
	}
	if friendlyConcern("oily", "en") != "oily / shiny skin" {
		t.Fatal("concern label")
	}
}
