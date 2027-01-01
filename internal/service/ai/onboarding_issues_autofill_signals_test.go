package ai

import (
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestAutofill_Sample08_UnevenToneNotDarkSpots(t *testing.T) {
	t.Parallel()
	raw := visionRawWithSignals(
		`{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		nil,
		nil,
		dto.OnboardingSkinObservations{OverallSkinType: "normal", Pigmentation: "even", AcneStatus: "clear"},
		"Da không đều màu nhẹ.",
	)
	raw.MainConcerns = []string{"da không đều màu"}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	for _, iss := range out.Issues {
		if iss.ID == "dark_spots" {
			t.Fatalf("must not autofill dark_spots for uneven tone label: %v", out.Issues)
		}
	}
	foundUneven := false
	for _, iss := range out.Issues {
		if iss.ID == "uneven_tone" && iss.AutoFilled {
			foundUneven = true
		}
	}
	if !foundUneven {
		t.Fatalf("want uneven_tone autofilled: %v", out.Issues)
	}
}

func TestAutofill_MainConcernNegationNoTile(t *testing.T) {
	t.Parallel()
	labels := []string{
		"không có mụn",
		"chưa thấy mụn",
		"không dầu",
		"không có thâm",
		"không có nếp nhăn",
		"không",
	}
	obs := dto.OnboardingSkinObservations{OverallSkinType: "normal", AcneStatus: "clear"}
	assessment := `{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`
	for _, label := range labels {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			raw := visionRawWithSignals(assessment, nil, nil, obs, label)
			raw.MainConcerns = []string{label}
			out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
			if len(out.Issues) != 0 {
				t.Fatalf("negated %q: issues=%v", label, out.Issues)
			}
		})
	}
}

func TestAutofill_KhongDeuMauException(t *testing.T) {
	t.Parallel()
	for _, label := range []string{"không đều màu", "uneven tone"} {
		if id := mapAutofillMainConcernLabel(label); id != "uneven_tone" {
			t.Fatalf("%q → %q want uneven_tone", label, id)
		}
	}
}

func TestAutofill_DaKhoDrynessNotKhongSubstring(t *testing.T) {
	t.Parallel()
	if id := mapAutofillMainConcernLabel("da khô"); id != "dryness" {
		t.Fatalf("got %q", id)
	}
	if id := mapAutofillMainConcernLabel("không"); id != "" {
		t.Fatalf("không alone: got %q", id)
	}
}

func TestAutofill_OilyMainConcernPhrases(t *testing.T) {
	t.Parallel()
	for _, label := range []string{"da bóng", "bóng dầu", "da dầu", "oily", "shiny"} {
		if id := mapAutofillMainConcernLabel(label); id != "oily" {
			t.Fatalf("%q → %q want oily", label, id)
		}
	}
	if id := mapAutofillMainConcernLabel("không bóng dầu"); id != "" {
		t.Fatalf("negated oily: got %q", id)
	}
}

func TestAutofill_SignalsFromConcernTypesEnumOnly(t *testing.T) {
	t.Parallel()
	want := collectVisionAutofillIssueSignals(
		[]string{"not_a_real_enum"},
		[]string{"da không đều màu"},
		dto.OnboardingSkinObservations{AcneStatus: "clear"},
	)
	if _, ok := want["dark_spots"]; ok {
		t.Fatal("fuzzy label must not become dark_spots")
	}
	if _, ok := want["uneven_tone"]; !ok {
		t.Fatal("want uneven_tone from main concern")
	}
}
