package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func applyMissedIssuesProse(t *testing.T, issues *[]dto.OnboardingSkinIssue, text string, rawCT, rawMC []string) {
	t.Helper()
	applyOnboardingMissedIssuesFromVisionProse(issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil, rawCT, rawMC)
}

func applyMissedIssuesProseVI(issues *[]dto.OnboardingSkinIssue, text string) {
	applyOnboardingMissedIssuesFromVisionProse(issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil, nil, nil)
}

func TestMissedIssues_OilyFromProse_25Like(t *testing.T) {
	t.Parallel()
	text := "Hai má có vẻ khá mịn. Da vùng này cũng hơi bóng dầu."
	issues := []dto.OnboardingSkinIssue{{ID: "dryness", Level: "mild", Why: "Khô.", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}}}
	applyMissedIssuesProseVI(&issues, text)
	assertOilyMildWithZones(t, issues, []string{"cheeks"})
}

func TestMissedIssues_OilyFromProse_38Like(t *testing.T) {
	t.Parallel()
	text := "Da có vẻ hơi bóng dầu, nhất là ở vùng trán và mũi."
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "Mụn.", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}}}
	applyMissedIssuesProseVI(&issues, text)
	assertOilyMildWithZones(t, issues, []string{"forehead", "nose"})
}

func TestMissedIssues_OilyFromProse_59Like(t *testing.T) {
	t.Parallel()
	text := "Da hơi bóng nhẹ ở vùng trán."
	issues := []dto.OnboardingSkinIssue{}
	applyMissedIssuesProseVI(&issues, text)
	assertOilyMildWithZones(t, issues, []string{"forehead"})
}

func TestMissedIssues_OilyFromProse_08Like(t *testing.T) {
	t.Parallel()
	text := "Da vùng trán và mũi có chút bóng dầu nhẹ."
	issues := []dto.OnboardingSkinIssue{}
	applyMissedIssuesProseVI(&issues, text)
	assertOilyMildWithZones(t, issues, []string{"forehead", "nose"})
}

func assertOilyMildWithZones(t *testing.T, issues []dto.OnboardingSkinIssue, wantZones []string) {
	t.Helper()
	var oily *dto.OnboardingSkinIssue
	for i := range issues {
		if issues[i].ID == "oily" {
			oily = &issues[i]
		}
	}
	if oily == nil {
		t.Fatalf("expected oily tile, got %v", issues)
	}
	if oily.Level != "mild" {
		t.Fatalf("level=%q want mild", oily.Level)
	}
	if len(wantZones) == 0 {
		return
	}
	got := map[string]struct{}{}
	for _, z := range oily.Zones {
		got[z] = struct{}{}
	}
	for _, w := range wantZones {
		if _, ok := got[w]; !ok {
			t.Fatalf("zones=%v want %v", oily.Zones, wantZones)
		}
	}
	if len(oily.Zones) != len(wantZones) {
		t.Fatalf("zones=%v want exactly %v", oily.Zones, wantZones)
	}
}

func TestMissedIssues_OilyNegated_NoTile(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Không có dấu hiệu bóng dầu.",
		"Da không bóng dầu.",
	} {
		issues := []dto.OnboardingSkinIssue{}
		applyMissedIssuesProseVI(&issues, text)
		for _, iss := range issues {
			if iss.ID == "oily" {
				t.Fatalf("negated %q added oily: %v", text, issues)
			}
		}
	}
}

func TestMissedIssues_MiliaOrAlternative_NoHatKe(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Nốt nhỏ màu da nổi cao, trông giống mụn ẩn hoặc milia.",
		"Má trông giống mụn ẩn hoặc milia.",
	} {
		issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "Nốt.", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}}}
		applyMissedIssuesProseVI(&issues, text)
		if onboardingIssuesHasMiliaTextureTile(issues) {
			t.Fatalf("%q added hạt kê: %+v", text, issues)
		}
	}
}

func TestMissedIssues_MiliaHatKeAffirmed(t *testing.T) {
	t.Parallel()
	text := "Dưới mắt có vài hạt kê nhỏ."
	issues := []dto.OnboardingSkinIssue{}
	applyMissedIssuesProseVI(&issues, text)
	if !onboardingIssuesHasMiliaTextureTile(issues) {
		t.Fatalf("issues=%+v", issues)
	}
}

func TestMissedIssues_MiliaExistingTexture_NoDuplicate(t *testing.T) {
	t.Parallel()
	text := "Dưới mắt có hạt kê."
	issues := []dto.OnboardingSkinIssue{{
		ID: "texture", Level: "mild", Why: "Sần.", Use: []string{"a", "b"}, Avoid: []string{"c", "d"},
	}}
	applyMissedIssuesProseVI(&issues, text)
	var textureCount int
	for _, iss := range issues {
		if iss.ID == "texture" {
			textureCount++
			if iss.Label != onboardingLabelMiliaVI {
				t.Fatalf("label=%q", iss.Label)
			}
		}
	}
	if textureCount != 1 {
		t.Fatalf("texture count=%d issues=%+v", textureCount, issues)
	}
}

func TestMissedIssues_MiliaNegated_None(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}}}
	applyMissedIssuesProseVI(&issues, "Không thấy milia trên ảnh.")
	for _, iss := range issues {
		if iss.ID == "texture" && strings.Contains(iss.Label, "hạt kê") {
			t.Fatalf("unexpected milia texture: %v", issues)
		}
	}
}

func TestMissedIssues_BlackheadsTile(t *testing.T) {
	t.Parallel()
	text := "Mũi có vài mụn đầu đen."
	issues := []dto.OnboardingSkinIssue{}
	applyMissedIssuesProseVI(&issues, text)
	if !onboardingIssuesHasBlackheadsTile(issues) {
		t.Fatalf("issues=%+v", issues)
	}
}

func TestMissedIssues_BlackheadsOnly_NoAcneTile(t *testing.T) {
	t.Parallel()
	text := "Mũi có mụn đầu đen, không thấy mụn viêm."
	issues := []dto.OnboardingSkinIssue{{
		ID: "acne", Level: "mild", Why: "Autofill", AutoFilled: true,
		Use: []string{"a", "b"}, Avoid: []string{"c", "d"},
	}}
	applyMissedIssuesProseVI(&issues, text)
	if onboardingIssuesHasID(issues, "acne") {
		t.Fatalf("acne should be dropped: %+v", issues)
	}
	if !onboardingIssuesHasBlackheadsTile(issues) {
		t.Fatalf("issues=%+v", issues)
	}
}

func TestMissedIssues_OilyZonesPerClause_CheekDryForeheadOily(t *testing.T) {
	t.Parallel()
	text := "Má khô, trán bóng dầu."
	issues := []dto.OnboardingSkinIssue{}
	applyMissedIssuesProseVI(&issues, text)
	assertOilyMildWithZones(t, issues, []string{"forehead"})
}

func TestMissedIssues_OilyComparative_NoTile(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Da ít bóng dầu hơn hôm qua.",
		"Trán bớt bóng dầu.",
		"Forehead looks less oily today.",
	} {
		issues := []dto.OnboardingSkinIssue{}
		applyMissedIssuesProseVI(&issues, text)
		if onboardingIssuesHasID(issues, "oily") {
			t.Fatalf("%q added oily: %v", text, issues)
		}
	}
}

func TestMissedIssues_MiliaENOrAlternative_NoHatKe(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Looks like closed comedones or milia on the cheeks.",
		"Milia or skin tags under the eye.",
	} {
		issues := []dto.OnboardingSkinIssue{}
		applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "en", nil, nil, nil, nil)
		if onboardingIssuesHasMiliaTextureTile(issues) {
			t.Fatalf("%q added milia texture: %+v", text, issues)
		}
	}
}

func TestMissedIssues_FineLineSingular(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{}
	applyOnboardingMissedIssuesFromVisionProse(&issues, "A fine line at the outer eye.", nil, dto.OnboardingSkinObservations{}, "en", nil, nil, nil, nil)
	if !onboardingIssuesHasID(issues, "fine_lines") {
		t.Fatalf("issues=%v", issues)
	}
}

func TestMissedIssues_BareNhanNoFaceFineLines(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{}
	applyMissedIssuesProseVI(&issues, "Nhăn mặt khi cười.")
	if onboardingIssuesHasID(issues, "fine_lines") {
		t.Fatalf("should not add fine_lines: %v", issues)
	}
	issues = []dto.OnboardingSkinIssue{}
	applyMissedIssuesProseVI(&issues, "Khóe mắt hơi nhăn.")
	if !onboardingIssuesHasID(issues, "fine_lines") {
		t.Fatalf("wanted fine_lines: %v", issues)
	}
}

func TestMissedIssues_FineLinesMild(t *testing.T) {
	t.Parallel()
	text := "Khóe mắt có vết chân chim nhẹ."
	issues := []dto.OnboardingSkinIssue{}
	applyMissedIssuesProseVI(&issues, text)
	if !onboardingIssuesHasID(issues, "fine_lines") {
		t.Fatalf("issues=%v", issues)
	}
}

func TestMissedIssues_ProseOilyDoesNotEvictConcernBackedDarkSpots(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "moderate", Why: "AI", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}},
		{ID: "redness", Level: "moderate", Why: "AI", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}},
		{ID: "dryness", Level: "mild", Why: "AI", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}},
		{ID: "dark_spots", Level: "mild", Why: "Autofill", AutoFilled: true, Use: []string{"a", "b"}, Avoid: []string{"c", "d"}},
	}
	rawCT := []string{"pih"}
	applyOnboardingMissedIssuesFromVisionProse(
		&issues,
		"Da có vẻ hơi bóng dầu, nhất là ở vùng trán và mũi.",
		nil,
		dto.OnboardingSkinObservations{},
		"vi",
		nil,
		nil,
		rawCT,
		nil,
	)
	if len(issues) != 4 {
		t.Fatalf("len=%d want 4: %+v", len(issues), issues)
	}
	if !onboardingIssuesHasID(issues, "dark_spots") {
		t.Fatalf("dropped dark_spots: %+v", issues)
	}
	if onboardingIssuesHasID(issues, "oily") {
		t.Fatalf("prose oily should be dropped before dark_spots: %+v", issues)
	}
}

func TestMissedIssues_MaxFourNeverDropsAITile(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "moderate", Why: "AI 1", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}},
		{ID: "redness", Level: "moderate", Why: "AI 2", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}},
		{ID: "dryness", Level: "mild", Why: "AI 3", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}},
		{ID: "texture", Level: "mild", Why: "AI 4", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}},
	}
	before := len(issues)
	applyMissedIssuesProseVI(&issues, "Da hơi bóng dầu ở trán.")
	if len(issues) != before {
		t.Fatalf("len=%d want %d (AI tiles preserved): %v", len(issues), before, issues)
	}
	for _, id := range []string{"acne", "redness", "dryness", "texture"} {
		if !onboardingIssuesHasID(issues, id) {
			t.Fatalf("dropped AI tile %q: %v", id, issues)
		}
	}
}

func TestMissedIssues_Idempotent(t *testing.T) {
	t.Parallel()
	text := "Da hơi bóng dầu ở trán."
	issues := []dto.OnboardingSkinIssue{}
	applyMissedIssuesProseVI(&issues, text)
	snap := append([]dto.OnboardingSkinIssue(nil), issues...)
	applyMissedIssuesProseVI(&issues, text)
	if len(snap) != len(issues) {
		t.Fatalf("second pass changed count: %d -> %d", len(snap), len(issues))
	}
}

func TestMissedIssues_InsufficientPhoto_NoAutofillInMap(t *testing.T) {
	t.Parallel()
	raw := visionRawWithSignals(
		`{"face_count":0,"face_frontal_full":"no","face_in_frame":"cropped","occlusion":"major","lighting":"dim","sharpness":"blurry","compression":"heavy","filter":"heavy","makeup_filter":"clear"}`,
		nil, nil, dto.OnboardingSkinObservations{},
		"Da hơi bóng dầu ở trán.",
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if out.PhotoQuality.Sufficient {
		t.Fatal("expected insufficient")
	}
	for _, iss := range out.Issues {
		if iss.ID == "oily" {
			t.Fatalf("insufficient should not add oily: %v", out.Issues)
		}
	}
}

func TestOnboardingVisionPrompt_MissedIssueNaming_VIandEN(t *testing.T) {
	t.Parallel()
	vi := OnboardingSkinVisionPrompt()
	for _, sub := range []string{"mụn đầu đen", "hạt kê", "không biểu cảm", "bóng dầu", "mịn màng"} {
		if !strings.Contains(vi, sub) {
			t.Fatalf("vi prompt missing %q", sub)
		}
	}
	if !strings.Contains(onboardingSkinVisionIssueNamingEN, "blackheads") ||
		!strings.Contains(onboardingSkinVisionIssueNamingEN, "relaxed neutral face") {
		t.Fatal("en naming block incomplete")
	}
}
