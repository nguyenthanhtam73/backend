package ai

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOnboardingVisionRaw_PhotoAssessmentShapes(t *testing.T) {
	t.Parallel()
	tail := `"skin_observations":{"overall_skin_type":"oily","t_zone":"slightly_oily","cheeks":"normal","pore_size":"medium","texture":"smooth","redness":"none","pigmentation":"even","acne_status":"clear","oiliness_level":"medium"},` +
		`"detailed_observations":"Da bóng nhẹ.","main_concerns":["mụn"],"skin_tone":"medium","undertone":"warm","photo_quality":"good","severity_level":"mild","primary_regions":["t_zone"],"concern_types":["oiliness"],"phase":"maintain","summary":"Ổn"`

	cases := []struct {
		name         string
		photoPrefix  string
		wantLimited  bool
		wantSkinType string
		wantConcerns int
	}{
		{
			name:         "object makeup clear",
			photoPrefix:  `"photo_assessment":{"makeup_filter":"clear","limitations":""},`,
			wantLimited:  true,
			wantSkinType: "oily",
			wantConcerns: 1,
		},
		{
			name:         "object light_or_unsure",
			photoPrefix:  `"photo_assessment":{"makeup_filter":"light_or_unsure"},`,
			wantLimited:  true,
			wantSkinType: "oily",
			wantConcerns: 1,
		},
		{
			name:         "object none",
			photoPrefix:  `"photo_assessment":{"makeup_filter":"none"},`,
			wantSkinType: "oily",
			wantConcerns: 1,
		},
		{name: "string value", photoPrefix: `"photo_assessment":"not an object",`, wantSkinType: "oily", wantConcerns: 1},
		{name: "array", photoPrefix: `"photo_assessment":[1,2],`, wantSkinType: "oily", wantConcerns: 1},
		{name: "null", photoPrefix: `"photo_assessment":null,`, wantSkinType: "oily", wantConcerns: 1},
		{name: "number", photoPrefix: `"photo_assessment":42,`, wantSkinType: "oily", wantConcerns: 1},
		{name: "missing", photoPrefix: "", wantSkinType: "oily", wantConcerns: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := `{` + tc.photoPrefix + tail + `}`
			var raw onboardingVisionRaw
			if err := json.Unmarshal([]byte(payload), &raw); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
			if out.SkinTypeGuess != tc.wantSkinType {
				t.Fatalf("skin_type=%q", out.SkinTypeGuess)
			}
			if len(out.Concerns) < tc.wantConcerns {
				t.Fatalf("concerns=%v", out.Concerns)
			}
			if out.DetailedObservations == "" || !strings.Contains(out.DetailedObservations, "bóng") {
				t.Fatalf("detailed=%q", out.DetailedObservations)
			}
			limited := !out.PhotoQuality.Sufficient && out.PhotoQuality.LimitedReason == PhotoLimitedReasonMakeupFilter
			if limited != tc.wantLimited {
				t.Fatalf("limited=%v sufficient=%v reason=%q", limited, out.PhotoQuality.Sufficient, out.PhotoQuality.LimitedReason)
			}
		})
	}
}

func TestCheckInVision_PhotoAssessmentNonObjectUnmarshal(t *testing.T) {
	t.Parallel()
	raw := `{"photo_assessment":"oops","visible_observations":["má: ổn"],"uncertainty_note":"","texture_and_oil_cues":"","redness_or_discoloration_cues":""}`
	if _, _, ok := visionPhotoNotes(raw); !ok {
		t.Fatal("vision JSON should still parse")
	}
	if visionMakeupFilter(raw) != "" {
		t.Fatal("string photo_assessment must not read makeup_filter")
	}
	ev := ClassifyCheckInPhotoEvidence("ok", raw)
	if ev.Kind != PhotoEvidenceOK {
		t.Fatalf("evidence: %+v", ev)
	}
	sanitized, changed := SanitizeCheckInVisionJSON(raw, "en")
	if sanitized == "" {
		t.Fatal("sanitize returned empty")
	}
	_ = changed
	var payload checkInVisionPayload
	if err := json.Unmarshal([]byte(sanitized), &payload); err != nil {
		t.Fatalf("sanitize output: %v", err)
	}
	if len(payload.VisibleObservations) != 1 {
		t.Fatalf("observations: %v", payload.VisibleObservations)
	}
}

func TestOnboardingVisionRaw_MalformedPhotoAssessmentObject(t *testing.T) {
	t.Parallel()
	payload := `{"photo_assessment":{"makeup_filter":"clear",broken},"skin_observations":{"overall_skin_type":"normal"},"detailed_observations":"x","photo_quality":"good"}`
	var raw onboardingVisionRaw
	if err := json.Unmarshal([]byte(payload), &raw); err == nil {
		t.Fatal("expected top-level unmarshal to fail on broken inner JSON")
	}
	// When the model returns valid JSON with a non-object photo_assessment, onboarding succeeds.
	good := `{"photo_assessment":{"makeup_filter":"clear"},"skin_observations":{"overall_skin_type":"normal"},"detailed_observations":"x","photo_quality":"good"}`
	if err := json.Unmarshal([]byte(good), &raw); err != nil {
		t.Fatal(err)
	}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if out.PhotoQuality.LimitedReason != PhotoLimitedReasonMakeupFilter {
		t.Fatalf("reason=%q", out.PhotoQuality.LimitedReason)
	}
}
