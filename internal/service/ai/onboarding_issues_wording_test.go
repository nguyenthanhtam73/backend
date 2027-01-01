package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestAlignDarkSpotsWhy_ReplacesThamWhenKindNotPostAcne(t *testing.T) {
	t.Parallel()
	got := alignDarkSpotsWhyWithKind("Vùng má có thâm rõ.", onboardingDarkSpotsKindFreckles, "tàn nhang", "vi")
	if strings.Contains(got, "thâm") || !strings.Contains(got, "tàn nhang") {
		t.Fatalf("why=%q", got)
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
	if strings.Contains(got[0].Why, "thâm") {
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
		{ID: "dark_spots", Level: "mild", Why: "Quầng thâm mắt nhẹ.", Label: ""},
		{ID: "dryness", Level: "mild", Why: "Da khô ở má."},
	}
	got := dropOnboardingDarkCircleOnlyIssues(in)
	if len(got) != 1 || got[0].ID != "dryness" {
		t.Fatalf("got=%v", got)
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
