package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestAlignDarkSpotsWhy_ReplacesVetThamPhrase(t *testing.T) {
	t.Parallel()
	got := alignDarkSpotsWhyWithKind("Vùng má có vài vết thâm nhỏ.", onboardingDarkSpotsKindFreckles, "tàn nhang", "vi")
	if !strings.Contains(got, "vài tàn nhang nhỏ") || strings.Contains(got, "vết tàn") {
		t.Fatalf("why=%q", got)
	}
}

func TestReplaceTham_SkipsProtectedPhrases(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, label, wantSub string }{
		{"Thâm sau mụn ở má.", "đốm nâu do nắng", "thâm sau mụn"},
		{"Quầng thâm mắt nhẹ.", "tàn nhang", "quầng thâm"},
		{"Thâm quầng dưới mắt.", "tàn nhang", "thâm quầng"},
	}
	for _, tc := range cases {
		got := replaceStandaloneOnboardingThamPhrases(tc.in, tc.label)
		if got != tc.in {
			t.Fatalf("%q → %q want unchanged", tc.in, got)
		}
	}
}

func TestAlignOnboardingSummaryDarkSpotsLabels(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "dark_spots", Kind: onboardingDarkSpotsKindFreckles, Label: "tàn nhang"}}
	got := alignOnboardingSummaryDarkSpotsLabels("Má bạn có vài vết thâm nhỏ.", issues, "vi")
	if got != "Má bạn có vài tàn nhang nhỏ." {
		t.Fatalf("got=%q", got)
	}
	got2 := alignOnboardingSummaryDarkSpotsLabels("Quầng thâm mắt nhẹ.", issues, "vi")
	if got2 != "Quầng thâm mắt nhẹ." {
		t.Fatalf("quầng untouched: %q", got2)
	}
	postIssues := []dto.OnboardingSkinIssue{{ID: "dark_spots", Kind: onboardingDarkSpotsKindPostAcne, Label: "thâm sau mụn"}}
	got3 := alignOnboardingSummaryDarkSpotsLabels("Có thâm sau mụn nhẹ.", postIssues, "vi")
	if got3 != "Có thâm sau mụn nhẹ." {
		t.Fatalf("post acne unchanged: %q", got3)
	}
}

func TestPostProcessOnboardingIssues_Idempotent(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "dark_spots", Kind: onboardingDarkSpotsKindFreckles, Label: "tàn nhang", Level: "mild",
		Why: "Vài vết thâm trên má.", Zones: []string{},
	}}
	summary := "Má có vài vết thâm."
	var iss1, iss2 []dto.OnboardingSkinIssue
	copyIssues := func(src []dto.OnboardingSkinIssue) []dto.OnboardingSkinIssue {
		out := make([]dto.OnboardingSkinIssue, len(src))
		copy(out, src)
		return out
	}
	iss1 = copyIssues(issues)
	sum1 := summary
	postProcessOnboardingIssues(&iss1, &sum1, "vi")
	iss2 = copyIssues(iss1)
	sum2 := sum1
	postProcessOnboardingIssues(&iss2, &sum2, "vi")
	if iss1[0].Why != iss2[0].Why || sum1 != sum2 {
		t.Fatalf("first why=%q sum=%q second why=%q sum=%q", iss1[0].Why, sum1, iss2[0].Why, sum2)
	}
}

func TestNormalizeOnboardingIssues_DarkSpotsKindAndLabel(t *testing.T) {
	t.Parallel()
	raw := []onboardingIssueRaw{{
		ID: "dark_spots", Kind: "sun_spots", Level: "mild",
		Why: "Trên má có thâm nâu.", Use: []string{"Kem chống nắng"}, Avoid: []string{"Tẩy mạnh"},
	}}
	got := normalizeOnboardingIssuesFromModel(raw, "vi")
	if len(got) != 1 || got[0].Label != "đốm nâu do nắng" {
		t.Fatalf("issue=%+v", got[0])
	}
	wantWhy := "Trên má có đốm nâu do nắng nâu."
	if got[0].Why != wantWhy && strings.Contains(got[0].Why, "thâm") {
		t.Fatalf("why should use label: %q", got[0].Why)
	}
}

func TestScrubOnboardingMiliaTerm_Vi(t *testing.T) {
	t.Parallel()
	got := scrubOnboardingUserText("Má có vài milia quanh mắt.", "vi")
	if strings.Contains(strings.ToLower(got), "milia") || !strings.Contains(got, "hạt kê") {
		t.Fatalf("got=%q", got)
	}
}

func TestMergeOnboardingIssueZonesFromWhy_AddsCheeks(t *testing.T) {
	t.Parallel()
	iss := dto.OnboardingSkinIssue{
		ID: "fine_lines", Level: "mild", Zones: []string{"forehead"},
		Why: "Nếp nhăn nhẹ ở trán và hai bên má.",
	}
	mergeOnboardingIssueZonesFromWhy(&iss, "vi")
	if len(iss.Zones) != 2 {
		t.Fatalf("zones=%v", iss.Zones)
	}
	have := map[string]bool{}
	for _, z := range iss.Zones {
		have[z] = true
	}
	if !have["forehead"] || !have["cheeks"] {
		t.Fatalf("zones=%v", iss.Zones)
	}
}

func TestDropOnboardingDarkCircleOnlyIssues(t *testing.T) {
	t.Parallel()
	in := []dto.OnboardingSkinIssue{
		{ID: "dark_spots", Level: "mild", Why: "Quầng thâm mắt nhẹ.", Zones: []string{}},
		{ID: "texture", Level: "mild", Why: "Da hơi sần, kèm quầng thâm mắt nhẹ."},
		{ID: "dark_spots", Level: "mild", Why: "Thâm và quầng thâm mắt.", Zones: []string{"cheeks"}, Label: "thâm sau mụn"},
	}
	got := dropOnboardingDarkCircleOnlyIssues(in)
	if len(got) != 2 {
		t.Fatalf("got=%v", got)
	}
	var haveTexture, haveCheekDark bool
	for _, iss := range got {
		if iss.ID == "texture" {
			haveTexture = true
		}
		if iss.ID == "dark_spots" && len(iss.Zones) == 1 && iss.Zones[0] == "cheeks" {
			haveCheekDark = true
		}
	}
	if !haveTexture || !haveCheekDark {
		t.Fatalf("got=%v", got)
	}
}

func TestMergeZones_HamLuongNoJawZone(t *testing.T) {
	t.Parallel()
	iss := dto.OnboardingSkinIssue{ID: "dryness", Why: "Sản phẩm hàm lượng thấp không liên quan."}
	mergeOnboardingIssueZonesFromWhy(&iss, "vi")
	if len(iss.Zones) != 0 {
		t.Fatalf("zones=%v", iss.Zones)
	}
}

func TestOnboardingIssueJSON_OmitsEmptyKindLabel(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(dto.OnboardingSkinIssue{ID: "acne", Level: "mild", Why: "x", Use: []string{}, Avoid: []string{}, Zones: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, `"kind"`) || strings.Contains(s, `"label"`) {
		t.Fatalf("json=%s", s)
	}
}

func TestOnboardingCoachPrompt_DarkCirclesRule(t *testing.T) {
	t.Parallel()
	p := OnboardingCoachSystemPrompt()
	if !strings.Contains(p, "Quầng thâm mắt") || !strings.Contains(p, "nghỉ ngơi") {
		t.Fatal("coach prompt missing dark-circle gentle rule")
	}
}

func TestOnboardingVisionPrompt_FineLinesWrinklesRule(t *testing.T) {
	t.Parallel()
	p := OnboardingSkinVisionPrompt()
	if !strings.Contains(p, "fine_lines") || !strings.Contains(p, "wrinkles") {
		t.Fatal("missing fine_lines/wrinkles rule")
	}
}

func TestAutofill_BlackheadsLargePores_MunAnAcne(t *testing.T) {
	t.Parallel()
	assertSignalSet(t, autofillMainConcernSignals("mụn đầu đen ở mũi"), "large_pores")
	assertSignalSet(t, autofillMainConcernSignals("mụn ẩn ở trán"), "acne")
}

func TestInferDarkSpotsKind_FromMainConcerns(t *testing.T) {
	t.Parallel()
	if k := inferDarkSpotsKindFromOneMainConcern("tàn nhang trên mũi"); k != onboardingDarkSpotsKindFreckles {
		t.Fatalf("got %q", k)
	}
	if k := inferDarkSpotsKindFromOneMainConcern("quầng thâm mắt"); k != "" {
		t.Fatalf("dark circles must not set kind: %q", k)
	}
}

func TestAutofill_DarkCirclesNoDarkSpotsSignal(t *testing.T) {
	t.Parallel()
	want := collectVisionAutofillIssueSignals(nil, []string{"quầng thâm mắt"}, dto.OnboardingSkinObservations{})
	if _, ok := want["dark_spots"]; ok {
		t.Fatal("quầng thâm must not signal dark_spots")
	}
}

func TestOnboardingVisionPrompt_ContainsScarAndBlackheadRules(t *testing.T) {
	t.Parallel()
	p := OnboardingSkinVisionPrompt()
	for _, sub := range []string{"sẹo rỗ", "mụn đầu đen", "fine_lines", "hạt kê", "kind"} {
		if !strings.Contains(p, sub) {
			t.Fatalf("prompt missing %q", sub)
		}
	}
}
