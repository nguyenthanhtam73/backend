package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func visionRawWithSignals(photoAssessment string, concernTypes []string, issues []onboardingIssueRaw, obs dto.OnboardingSkinObservations, summary string) onboardingVisionRaw {
	return onboardingVisionRaw{
		PhotoAssessment:      json.RawMessage(photoAssessment),
		SkinObservations:     obs,
		DetailedObservations: "Da trên ảnh.",
		PhotoQuality:         "good",
		ConcernTypes:         concernTypes,
		Summary:              summary,
		Issues:               issues,
		SeverityLevel:        "mild",
		Phase:                "can_add_active",
	}
}

func TestAutofill_PihAndUnevenToneOnlyDarkSpots(t *testing.T) {
	t.Parallel()
	raw := visionRawWithSignals(
		`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"pih", "uneven_tone"},
		nil,
		dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		"Tóm lại da bạn có thâm.",
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if len(out.Issues) != 1 || out.Issues[0].ID != "dark_spots" {
		t.Fatalf("issues=%v", out.Issues)
	}
	if !out.Issues[0].AutoFilled || out.Issues[0].Level != "mild" {
		t.Fatalf("tile=%+v", out.Issues[0])
	}
	if out.Issues[0].Why == "" || len(out.Issues[0].Use) == 0 || len(out.Issues[0].Avoid) == 0 {
		t.Fatalf("prewritten copy missing: %+v", out.Issues[0])
	}
}

func TestAutofill_AcnePresentSkipsRednessAndTexture(t *testing.T) {
	t.Parallel()
	raw := visionRawWithSignals(
		`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"inflammatory_acne", "redness_irritation", "texture"},
		[]onboardingIssueRaw{{ID: "acne", Level: "mild", Why: "Vài nốt mụn ở cằm.", Use: []string{"Gel rửa dịu"}, Avoid: []string{"Nặn mụn"}}},
		dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		"Vài nốt mụn ở cằm.",
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if len(out.Issues) != 1 || out.Issues[0].ID != "acne" {
		t.Fatalf("issues=%v", out.Issues)
	}
}

func TestAutofill_OilyHighRaisesMildToModerate(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{OverallSkinType: "oily", OilinessLevel: "high", TZone: "slightly_oily", PoreSize: "medium"}
	raw := visionRawWithSignals(`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"oiliness"},
		[]onboardingIssueRaw{{ID: "oily", Level: "mild", Why: "Da bóng nhẹ.", Use: []string{"Gel rửa"}, Avoid: []string{"Kem đặc"}}},
		obs, "Da bóng.")
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if len(out.Issues) != 1 || out.Issues[0].Level != "moderate" {
		t.Fatalf("issues=%v", out.Issues)
	}
	if out.Issues[0].AutoFilled {
		t.Fatal("AI oily tile must not be marked autofilled when only raised")
	}
}

func TestAutofill_OilyHighAddsModerateWhenMissing(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{OverallSkinType: "oily", OilinessLevel: "high"}
	raw := visionRawWithSignals(`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"oiliness"}, nil, obs, "Da bóng nhiều.")
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	found := false
	for _, iss := range out.Issues {
		if iss.ID == "oily" && iss.Level == "moderate" {
			found = true
		}
	}
	if !found {
		t.Fatalf("issues=%v", out.Issues)
	}
}

func TestAutofill_OilyMediumSignalAddsMild(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{OverallSkinType: "combination", OilinessLevel: "medium", TZone: "slightly_oily"}
	raw := visionRawWithSignals(`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"oiliness"}, nil, obs, "Hơi bóng.")
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if len(out.Issues) != 1 || out.Issues[0].ID != "oily" || out.Issues[0].Level != "mild" {
		t.Fatalf("issues=%v", out.Issues)
	}
}

func TestAutofill_CapFourAndOrderAutoAfterAI(t *testing.T) {
	t.Parallel()
	raw := visionRawWithSignals(`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"pih", "oiliness", "dryness", "large_pores", "redness_irritation"},
		[]onboardingIssueRaw{{ID: "acne", Level: "moderate", Why: "Nốt mụn rõ.", Use: []string{"Gel rửa"}, Avoid: []string{"Nặn"}}},
		dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		"Nốt mụn.",
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if len(out.Issues) > 4 {
		t.Fatalf("cap failed: %d", len(out.Issues))
	}
	if out.Issues[0].ID != "acne" || out.Issues[0].AutoFilled {
		t.Fatalf("AI tile must stay first: %v", out.Issues)
	}
}

func TestAutofill_InsufficientPhotoNoIssues(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		assessment string
	}{
		{name: "face_count_0", assessment: `{"face_count":0,"face_frontal_full":"no","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`},
		{name: "occlusion_major", assessment: `{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"major","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`},
		{name: "makeup_clear", assessment: `{"makeup_filter":"clear"}`},
		{name: "blurry", assessment: `{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"blurry","compression":"ok","filter":"none","makeup_filter":"none"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := visionRawWithSignals(tc.assessment, []string{"pih"}, nil, dto.OnboardingSkinObservations{OverallSkinType: "normal"}, "x")
			out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
			if len(out.Issues) != 0 {
				t.Fatalf("issues=%v", out.Issues)
			}
		})
	}
}

func TestAutofill_NoBannedGenericItemsNoDuplicateUse(t *testing.T) {
	t.Parallel()
	raw := visionRawWithSignals(`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"oiliness", "dryness"},
		[]onboardingIssueRaw{{ID: "oily", Level: "mild", Why: "Bóng.", Use: []string{"Sữa rửa mặt dạng gel dịu nhẹ"}, Avoid: []string{"Kem dưỡng đặc, nhiều dầu"}}},
		dto.OnboardingSkinObservations{OilinessLevel: "medium", TZone: "slightly_oily", OverallSkinType: "combination"},
		"Da bóng.",
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	banned := []string{"sản phẩm gây kích ứng", "kem dưỡng ẩm", "sản phẩm làm dịu", "sản phẩm dầu", "hàng rào", "kỵ nhau", "routine", "Beta"}
	seenUse := map[string]struct{}{}
	for _, iss := range out.Issues {
		for _, u := range iss.Use {
			low := strings.ToLower(u)
			for _, b := range banned {
				if strings.Contains(low, b) {
					t.Fatalf("banned %q in use %q", b, u)
				}
			}
			if _, dup := seenUse[low]; dup {
				t.Fatalf("dup use %q", u)
			}
			seenUse[low] = struct{}{}
		}
	}
}

func TestAutofill_SummaryKeptWhenMatchesAIOnly(t *testing.T) {
	t.Parallel()
	summary := "Vài nốt mụn nhỏ ở cằm, da còn lại khá ổn."
	raw := visionRawWithSignals(`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"pih", "inflammatory_acne"},
		[]onboardingIssueRaw{{ID: "acne", Level: "mild", Why: "Nốt mụn ở cằm.", Use: []string{"Gel rửa"}, Avoid: []string{"Nặn"}}},
		dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		summary,
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	applyOnboardingPostVisionScrubAndAlign(&out, "vi")
	if out.Summary != summary {
		t.Fatalf("summary=%q want %q issues=%v", out.Summary, summary, out.Issues)
	}
}

func TestAutofill_EnglishLocaleCopy(t *testing.T) {
	t.Parallel()
	raw := visionRawWithSignals(`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"dryness"}, nil, dto.OnboardingSkinObservations{OverallSkinType: "dry"},
		"Dry skin.",
	)
	out := mapOnboardingVisionRaw(raw, "en", OnboardingCoachUserAnswers{})
	if len(out.Issues) != 1 || !out.Issues[0].AutoFilled {
		t.Fatalf("issues=%v", out.Issues)
	}
	if !strings.Contains(strings.ToLower(out.Issues[0].Why), "dry") {
		t.Fatalf("why=%q", out.Issues[0].Why)
	}
}

func TestAutofill_Batch35_NoDarkSpotsFromInferredPIH(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{
		OverallSkinType: "normal",
		Pigmentation:    "slight_uneven",
		AcneStatus:      "clear",
	}
	raw := visionRawWithSignals(
		`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		nil,
		nil,
		obs,
		"Milia nhỏ trên má.",
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	for _, iss := range out.Issues {
		if iss.ID == "dark_spots" || iss.ID == "uneven_tone" {
			t.Fatalf("inferred pih must not autofill pigment tiles: issues=%v concern_types=%v", out.Issues, out.ConcernTypes)
		}
	}
}

func TestAutofill_Batch31_DarkCirclesOnlyNoPigmentTiles(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{
		OverallSkinType: "normal",
		Pigmentation:    "slight_uneven",
		AcneStatus:      "clear",
	}
	raw := visionRawWithSignals(
		`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		nil,
		nil,
		obs,
		"Có quầng thâm nhẹ dưới mắt.",
	)
	raw.MainConcerns = []string{"vùng dưới mắt tối màu"}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	for _, iss := range out.Issues {
		if iss.ID == "dark_spots" || iss.ID == "uneven_tone" {
			t.Fatalf("dark circles alone must not autofill: issues=%v", out.Issues)
		}
	}
}

func TestAutofill_Batch27_ClearAcneStatusNoAcneTile(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{
		OverallSkinType: "dry",
		AcneStatus:      "clear",
		Redness:         "mild",
		Texture:         "slightly_rough",
	}
	raw := visionRawWithSignals(
		`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"redness_irritation", "texture", "dryness", "inflammatory_acne"},
		nil,
		obs,
		"Da khô, hơi đỏ, bề mặt hơi sần, không thấy mụn viêm.",
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	for _, iss := range out.Issues {
		if iss.ID == "acne" {
			t.Fatalf("acne_status clear blocks acne autofill even when raw lists inflammatory_acne: %v", out.Issues)
		}
	}
}

func TestAutofill_HighOilinessWithoutRawSignalNoOilyTile(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{OverallSkinType: "oily", OilinessLevel: "high", TZone: "very_oily"}
	raw := visionRawWithSignals(
		`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		nil,
		nil,
		obs,
		"Da bóng nhưng model không ghi dầu.",
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	for _, iss := range out.Issues {
		if iss.ID == "oily" {
			t.Fatalf("obs-only oiliness must not add oily tile: %v", out.Issues)
		}
	}
}

func TestAutofill_OilyModerateWhyCopy(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{OverallSkinType: "oily", OilinessLevel: "high"}
	raw := visionRawWithSignals(
		`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"oiliness"},
		nil,
		obs,
		"Da bóng.",
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	var oily *dto.OnboardingSkinIssue
	for i := range out.Issues {
		if out.Issues[i].ID == "oily" {
			oily = &out.Issues[i]
		}
	}
	if oily == nil || oily.Level != "moderate" {
		t.Fatalf("issues=%v", out.Issues)
	}
	if oily.Why != "Da bạn trông bóng dầu rõ trên ảnh." {
		t.Fatalf("why=%q", oily.Why)
	}
}

func TestAutofill_SummaryDeterministicWhenOnlyAutoTiles(t *testing.T) {
	t.Parallel()
	summary := "Da trông khỏe, không có vấn đề rõ."
	raw := visionRawWithSignals(
		`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		[]string{"dryness"},
		nil,
		dto.OnboardingSkinObservations{OverallSkinType: "dry"},
		summary,
	)
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	applyOnboardingPostVisionScrubAndAlign(&out, "vi")
	if out.Summary == summary {
		t.Fatalf("summary should reflect autofilled dryness tile, got %q issues=%v", out.Summary, out.Issues)
	}
	if len(out.Issues) != 1 || !out.Issues[0].AutoFilled {
		t.Fatalf("issues=%v", out.Issues)
	}
	want := deterministicOnboardingSummaryFromIssues(out.Issues, "vi")
	if out.Summary != want {
		t.Fatalf("summary=%q want %q", out.Summary, want)
	}
}

func TestAutofill_DirectParams(t *testing.T) {
	p := autofillOnboardingIssuesParams{
		Issues:          nil,
		RawConcernTypes: []string{"pih", "uneven_tone"},
		Locale:          "vi",
		Obs:             dto.OnboardingSkinObservations{OverallSkinType: "normal"},
	}
	got, ids, _ := autofillOnboardingIssues(p)
	if len(got) != 1 || ids[0] != "dark_spots" {
		t.Fatalf("got=%v ids=%v", got, ids)
	}
}
