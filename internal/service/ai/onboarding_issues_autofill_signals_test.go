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

func autofillMainConcernSignals(labels ...string) map[string]struct{} {
	return collectVisionAutofillIssueSignals(nil, labels, dto.OnboardingSkinObservations{AcneStatus: "few_whiteheads"})
}

func assertSignalSet(t *testing.T, got map[string]struct{}, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("signals=%v want %v", signalKeys(got), want)
	}
	for _, id := range want {
		if _, ok := got[id]; !ok {
			t.Fatalf("signals=%v missing %q", signalKeys(got), id)
		}
	}
}

func signalKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestAutofill_NotAndNamDiacriticRegression(t *testing.T) {
	t.Parallel()
	assertSignalSet(t, autofillMainConcernSignals("nốt đỏ"), "redness")
	assertSignalSet(t, autofillMainConcernSignals("nốt sưng"), "acne")
	assertSignalSet(t, autofillMainConcernSignals("nốt mụn ở cằm"), "acne")
	assertSignalSet(t, autofillMainConcernSignals("không mịn đều"), "texture")
	assertSignalSet(t, autofillMainConcernSignals("da dễ kích ứng"), "redness")
	assertSignalSet(t, autofillMainConcernSignals("kích ứng"), "redness")
	assertSignalSet(t, autofillMainConcernSignals("nám"), "dark_spots")
	assertSignalSet(t, autofillMainConcernSignals("nam giới"))
	assertSignalSet(t, autofillMainConcernSignals("nam giới có mụn"), "acne")
}

func TestAutofill_MainConcernSignalsRegression(t *testing.T) {
	t.Parallel()
	assertSignalSet(t, autofillMainConcernSignals("không có mụn"))
	assertSignalSet(t, autofillMainConcernSignals("không đều màu"), "uneven_tone")
	assertSignalSet(t, autofillMainConcernSignals("da hơi khô, không có mụn"), "dryness")
	assertSignalSet(t, autofillMainConcernSignals("no acne"))
	assertSignalSet(t, autofillMainConcernSignals("oily skin"), "oily")
}

func TestAutofill_MainConcernClauseProbeFixes(t *testing.T) {
	t.Parallel()
	assertSignalSet(t, autofillMainConcernSignals("thâm sau mụn"), "dark_spots")
	assertSignalSet(t, autofillMainConcernSignals("da hơi khô, không có mụn"), "dryness")
	assertSignalSet(t, autofillMainConcernSignals("da đỏ, không có mụn"), "redness")
	assertSignalSet(t, autofillMainConcernSignals("vết thâm mụn ở má"), "dark_spots")
	assertSignalSet(t, autofillMainConcernSignals("sẹo rỗ"), "texture")
	assertSignalSet(t, autofillMainConcernSignals("mụn viêm, thâm nhẹ"), "acne", "dark_spots")
	assertSignalSet(t, autofillMainConcernSignals("không có mụn và không có thâm"))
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
