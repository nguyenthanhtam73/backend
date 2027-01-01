package ai

import (
	"encoding/json"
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

func TestNormalizeOnboardingIssueID_FallsBackToConcernType(t *testing.T) {
	t.Parallel()
	raw := []onboardingIssueRaw{{
		ID: "pih", Level: "mild", Why: "Vài đốm thâm nhẹ.",
	}}
	got := normalizeOnboardingIssuesFromModel(raw, "vi")
	if len(got) != 1 || got[0].ID != "dark_spots" {
		t.Fatalf("%+v", got)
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
		t.Fatalf("zones must stay empty slice: %+v", got)
	}
}

func TestNormalizeOnboardingIssueZones_ExactOnly(t *testing.T) {
	t.Parallel()
	for _, junk := range []string{"normal", "mascara", "chamomile"} {
		got := normalizeOnboardingIssueZones([]string{junk})
		if len(got) != 0 {
			t.Fatalf("%q -> %+v", junk, got)
		}
	}
	got := normalizeOnboardingIssueZones([]string{"trán và má"})
	want := []string{"forehead", "cheeks"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestFinalizeOnboardingIssues_NoSynthesizeFromConcernTypes(t *testing.T) {
	t.Parallel()
	got := finalizeOnboardingIssues(nil, true, "vi")
	if got == nil || len(got) != 0 {
		t.Fatalf("want empty slice, got %+v", got)
	}
}

func TestFinalizeOnboardingIssues_InsufficientPhoto(t *testing.T) {
	t.Parallel()
	raw := []onboardingIssueRaw{{ID: "acne", Level: "mild", Why: "Nốt đỏ."}}
	got := finalizeOnboardingIssues(raw, false, "vi")
	if len(got) != 0 {
		t.Fatalf("want [], got %+v", got)
	}
}

func TestNormalizeOnboardingIssues_DenseLevelMarked(t *testing.T) {
	t.Parallel()
	raw := []onboardingIssueRaw{{ID: "acne", Level: "dense", Why: "Nhiều nốt đỏ."}}
	got := normalizeOnboardingIssuesFromModel(raw, "vi")
	if len(got) != 1 || got[0].Level != "marked" {
		t.Fatalf("%+v", got)
	}
}

func TestAlignSummary_KeepsModelSummaryFixtures(t *testing.T) {
	t.Parallel()
	cases := []struct {
		id      string
		summary string
	}{
		{"uneven_tone", "Da không đều màu ở hai má."},
		{"acne", "Trên ảnh thấy vài nốt đỏ nhỏ ở cằm."},
		{"acne", "Má bạn đang có mụn ẩn, bề mặt hơi gồ ghề."},
		{"dark_spots", "Có vài đốm thâm sau mụn ở má."},
	}
	for _, tc := range cases {
		issues := []dto.OnboardingSkinIssue{{ID: tc.id, Level: "mild", Why: "x"}}
		got := alignOnboardingSummaryWithIssues(tc.summary, issues, "vi")
		if got != tc.summary {
			t.Fatalf("id=%s keep %q got %q", tc.id, tc.summary, got)
		}
	}
}

func TestAlignSummary_KhoDoesNotMatchKhong(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "uneven_tone", Level: "mild", Why: "x"}}
	summary := "Da không đều màu ở hai má."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi")
	if got != summary {
		t.Fatalf("got %q", got)
	}
	// dryness keyword "khô" alone must not stick if only uneven_tone in list
	badDry := "Da bạn hơi khô."
	got2 := alignOnboardingSummaryWithIssues(badDry, issues, "vi")
	if strings.Contains(strings.ToLower(got2), "khô") && !strings.Contains(strings.ToLower(got2), "không đều") {
		t.Fatalf("fallback should follow uneven_tone: %q", got2)
	}
}

func TestAlignSummary_RequiresTopIssueNotSecondOnly(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild", Why: "x"},
		{ID: "dark_spots", Level: "mild", Why: "y"},
	}
	onlySecond := "Có vài vùng thâm sẫm ở má."
	got := alignOnboardingSummaryWithIssues(onlySecond, issues, "vi")
	if got == onlySecond {
		t.Fatal("summary must mention top issue acne")
	}
	if !strings.Contains(strings.ToLower(got), "mụn") {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_FallbackWhenPhantomIssue(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild", Why: "Nốt đỏ trên cằm."},
	}
	bad := "Da bạn đang khô và bong tróc nhiều."
	got := alignOnboardingSummaryWithIssues(bad, issues, "vi")
	if strings.Contains(strings.ToLower(got), "khô") {
		t.Fatalf("fallback should track issues only: %q", got)
	}
	if !strings.Contains(got, "mụn") {
		t.Fatalf("must mention top issue: %q", got)
	}
}

func TestSummaryPhrases_LineNotOutlineEN(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	got := alignOnboardingSummaryWithIssues("The outline looks smooth overall.", issues, "en")
	if got == "The outline looks smooth overall." {
		t.Fatal("bare word line inside outline must not count as fine_lines")
	}
}

func TestReplaceOnboardingPronouns(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"Tao thấy vài nốt mụn.", "Mình thấy vài nốt mụn."},
		{"MÀY có mụn ở má.", "BẠN có mụn ở má."},
		{"Da của mày hơi khô, tao nghĩ nên dưỡng ẩm.", "Da của bạn hơi khô, mình nghĩ nên dưỡng ẩm."},
		{"Sữa rửa mặt tạo bọt dịu nhẹ", "Sữa rửa mặt tạo bọt dịu nhẹ"},
		{"Mua trên taobao", "Mua trên taobao"},
	}
	for _, tc := range cases {
		got := replaceOnboardingPronouns(tc.in)
		if got != tc.want {
			t.Fatalf("in %q\ngot %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

func TestScrubBrandMentionsFromOnboardingLine(t *testing.T) {
	t.Parallel()
	keep := []string{
		"Sữa rửa mặt tạo bọt dịu nhẹ",
		"Sữa rửa mặt dưỡng ẩm",
	}
	for _, line := range keep {
		if got := scrubBrandMentionsFromOnboardingLine(line); got != line {
			t.Fatalf("%q -> %q", line, got)
		}
	}
	got := scrubBrandMentionsFromOnboardingLine("Serum The Ordinary niacinamide")
	if !strings.Contains(strings.ToLower(got), "serum") || strings.Contains(strings.ToLower(got), "ordinary") {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummaryAfterScrub_PronounThenAgreement(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "Nốt đỏ."}}
	out := &dto.OnboardingSkinAnalyzeResponse{
		Issues:  issues,
		Summary: "Má mày có vài nốt đỏ nhỏ.",
	}
	scrubOnboardingResponseVoice(out, "vi")
	out.Summary = alignOnboardingSummaryWithIssues(out.Summary, out.Issues, "vi")
	if strings.Contains(strings.ToLower(out.Summary), "mày") {
		t.Fatalf("scrubbed %q", out.Summary)
	}
	if !strings.Contains(strings.ToLower(out.Summary), "nốt đỏ") && !strings.Contains(strings.ToLower(out.Summary), "mụn") {
		t.Fatalf("aligned %q", out.Summary)
	}
}

func TestInferOnboardingSuggestedGoal_PIHReturnsGlow(t *testing.T) {
	t.Parallel()
	got := inferOnboardingSuggestedGoal([]string{"hyperpigmentation"})
	if got != "glow" {
		t.Fatalf("got %q", got)
	}
}

func TestMapOnboardingConcerns_OmitsOilyFromLegacyList(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{
		OverallSkinType: "combination",
		OilinessLevel:   "very_high",
		TZone:           "very_oily",
		AcneStatus:      "clear",
	}
	concerns := mapOnboardingConcerns([]string{"da dầu"}, obs)
	for _, c := range concerns {
		if c == "oily" {
			t.Fatalf("legacy concerns must omit oily: %v", concerns)
		}
	}
}

func TestOnboardingIssues_JSONEmptyArraysNotNull(t *testing.T) {
	t.Parallel()
	out := dto.OnboardingSkinAnalyzeResponse{Issues: []dto.OnboardingSkinIssue{}}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"issues":[]`) {
		t.Fatalf("%s", b)
	}
}

func TestDeterministicSummaryEnglish_EmptyIssuesAndWording(t *testing.T) {
	t.Parallel()
	if got := deterministicOnboardingSummaryFromIssues(nil, "en"); got != "" {
		t.Fatal(got)
	}
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild"},
		{ID: "oily", Level: "mild"},
	}
	got := deterministicOnboardingSummaryFromIssues(issues, "en")
	if strings.Contains(got, "main focuses") {
		t.Fatalf("wording: %q", got)
	}
	if !strings.Contains(got, "main concerns are") {
		t.Fatalf("got %q", got)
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
}

func TestWardrobeGoalLabel_EvenTone(t *testing.T) {
	t.Parallel()
	if got := wardrobeGoalLabel("even_tone"); got != "Đều màu da" {
		t.Fatalf("%q", got)
	}
}

func TestOnboardingConcernNeedles_EvenTone(t *testing.T) {
	t.Parallel()
	needles := onboardingConcernNeedles("even_tone", nil)
	if len(needles) < 2 {
		t.Fatalf("%v", needles)
	}
}
