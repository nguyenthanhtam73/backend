package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestMissedIssues_OilyFromProse_25Like(t *testing.T) {
	t.Parallel()
	text := "Da vùng này cũng hơi bóng dầu."
	issues := []dto.OnboardingSkinIssue{{ID: "dryness", Level: "mild", Why: "Khô.", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}}}
	applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
	assertOilyMildWithZone(t, issues, "")
}

func TestMissedIssues_OilyFromProse_38Like(t *testing.T) {
	t.Parallel()
	text := "Da có vẻ hơi bóng dầu, nhất là ở vùng trán và mũi."
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "Mụn.", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}}}
	applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
	assertOilyMildWithZone(t, issues, "forehead")
}

func TestMissedIssues_OilyFromProse_59Like(t *testing.T) {
	t.Parallel()
	text := "Da hơi bóng nhẹ ở vùng trán."
	issues := []dto.OnboardingSkinIssue{}
	applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
	assertOilyMildWithZone(t, issues, "forehead")
}

func assertOilyMildWithZone(t *testing.T, issues []dto.OnboardingSkinIssue, wantZone string) {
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
	if wantZone != "" && !issueZonesContain(oily.Zones, wantZone) {
		t.Fatalf("zones=%v want %q", oily.Zones, wantZone)
	}
}

func issueZonesContain(zones []string, id string) bool {
	for _, z := range zones {
		if z == id {
			return true
		}
	}
	return false
}

func TestMissedIssues_OilyNegated_NoTile(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Không có dấu hiệu bóng dầu.",
		"Da không bóng dầu.",
	} {
		issues := []dto.OnboardingSkinIssue{}
		applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
		for _, iss := range issues {
			if iss.ID == "oily" {
				t.Fatalf("negated %q added oily: %v", text, issues)
			}
		}
	}
}

func TestMissedIssues_Milia106Like_TextureHatKe(t *testing.T) {
	t.Parallel()
	text := "Má trông giống mụn ẩn hoặc milia."
	issues := []dto.OnboardingSkinIssue{{
		ID: "acne", Level: "mild", Why: "Nốt nhỏ.", Use: []string{"a", "b"}, Avoid: []string{"c", "d"},
	}}
	applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
	var texture *dto.OnboardingSkinIssue
	for i := range issues {
		switch issues[i].ID {
		case "texture":
			texture = &issues[i]
		case "acne":
			if issues[i].Level != "mild" {
				t.Fatalf("acne level=%q want mild", issues[i].Level)
			}
		}
	}
	if texture == nil || texture.Label != onboardingLabelMiliaVI {
		t.Fatalf("issues=%+v", issues)
	}
}

func TestMissedIssues_MiliaNegated_None(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}}}
	applyOnboardingMissedIssuesFromVisionProse(&issues, "Không thấy milia trên ảnh.", nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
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
	applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
	if !onboardingIssuesHasBlackheadsTile(issues) {
		t.Fatalf("issues=%+v", issues)
	}
}

func TestMissedIssues_FineLinesMild(t *testing.T) {
	t.Parallel()
	text := "Khóe mắt có vết chân chim nhẹ."
	issues := []dto.OnboardingSkinIssue{}
	applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
	if !onboardingIssuesHasID(issues, "fine_lines") {
		t.Fatalf("issues=%v", issues)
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
	applyOnboardingMissedIssuesFromVisionProse(&issues, "Da hơi bóng dầu ở trán.", nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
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
	applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
	snap := append([]dto.OnboardingSkinIssue(nil), issues...)
	applyOnboardingMissedIssuesFromVisionProse(&issues, text, nil, dto.OnboardingSkinObservations{}, "vi", nil, nil)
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
	for _, sub := range []string{"mụn đầu đen", "hạt kê", "Nếp nhăn nhỏ", "bóng dầu", "mịn màng"} {
		if !strings.Contains(vi, sub) {
			t.Fatalf("vi prompt missing %q", sub)
		}
	}
	if !strings.Contains(onboardingSkinVisionIssueNamingEN, "blackheads") ||
		!strings.Contains(onboardingSkinVisionIssueNamingEN, "fine lines") {
		t.Fatal("en naming block incomplete")
	}
}
