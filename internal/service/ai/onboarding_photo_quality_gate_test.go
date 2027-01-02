package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func onboardingVisionRawJSON(photoAssessment string, photoQuality string, extra string) onboardingVisionRaw {
	payload := `{"photo_assessment":` + photoAssessment + `,` +
		`"skin_observations":{"overall_skin_type":"oily","t_zone":"normal","cheeks":"normal","pore_size":"medium","texture":"smooth","redness":"none","pigmentation":"even","acne_status":"clear","oiliness_level":"low"},` +
		`"detailed_observations":"Da bóng nhẹ.","main_concerns":[],"skin_tone":"medium","undertone":"warm",` +
		`"photo_quality":"` + photoQuality + `","severity_level":"mild","primary_regions":[],"concern_types":[],"phase":"maintain",` +
		`"summary":"Da rất mịn màng hoàn hảo."` + extra + `}`
	var raw onboardingVisionRaw
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		panic(err)
	}
	return raw
}

func mapAndScrubOnboarding(raw onboardingVisionRaw, locale string) dto.OnboardingSkinAnalyzeResponse {
	out := mapOnboardingVisionRaw(raw, locale, OnboardingCoachUserAnswers{})
	applyOnboardingPostVisionScrubAndAlign(&out, locale)
	return out
}

func TestGateOnboardingPhotoAssessment_Reasons(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name           string
		assessment     string
		locale         string
		wantReason     string
		wantTipSub     string
		wantSufficient bool
	}{
		{
			name:           "face_count_zero",
			assessment:     `{"face_count":0,"face_frontal_full":"no","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			locale:         "vi",
			wantReason:     PhotoLimitedReasonFaceCount,
			wantTipSub:     "khuôn mặt",
			wantSufficient: false,
		},
		{
			name:           "face_count_multi",
			assessment:     `{"face_count":2,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonFaceCount,
			wantTipSub:     "1 người",
			wantSufficient: false,
		},
		{
			name:           "occlusion_major",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"major","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonOcclusion,
			wantTipSub:     "khẩu trang",
			wantSufficient: false,
		},
		{
			name:           "framing_no",
			assessment:     `{"face_count":1,"face_frontal_full":"no","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonFraming,
			wantTipSub:     "thẳng camera",
			wantSufficient: false,
		},
		{
			name:           "framing_cropped",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","face_in_frame":"cropped","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonFraming,
			wantTipSub:     "vào khung",
			wantSufficient: false,
		},
		{
			name:           "framing_partial_angle_ok",
			assessment:     `{"face_count":1,"face_frontal_full":"partial","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantSufficient: true,
		},
		{
			name:           "lighting_backlit",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"backlit","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonLighting,
			wantTipSub:     "ngược sáng",
			wantSufficient: false,
		},
		{
			name:           "lighting_overexposed",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"overexposed","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonLighting,
			wantTipSub:     "flash",
			wantSufficient: false,
		},
		{
			name:           "lighting_dim",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"dim","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonLighting,
			wantTipSub:     "đủ sáng",
			wantSufficient: false,
		},
		{
			name:           "lighting_harsh_ok",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"harsh","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantSufficient: true,
		},
		{
			name:           "sharpness_blurry",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"blurry","compression":"ok","filter":"none","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonSharpness,
			wantTipSub:     "nét",
			wantSufficient: false,
		},
		{
			name:           "compression_heavy",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"heavy","filter":"none","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonCompression,
			wantTipSub:     "gốc",
			wantSufficient: false,
		},
		{
			name:           "filter_heavy",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"heavy","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonBeautyFilter,
			wantTipSub:     "filter",
			wantSufficient: false,
		},
		{
			name:           "filter_light",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"light","makeup_filter":"none"}`,
			wantReason:     PhotoLimitedReasonBeautyFilter,
			wantTipSub:     "filter",
			wantSufficient: false,
		},
		{
			name:           "makeup_light_or_unsure",
			assessment:     `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"light_or_unsure"}`,
			wantSufficient: true,
			wantTipSub:     "Nếu được",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			locale := tc.locale
			if locale == "" {
				locale = "vi"
			}
			raw := onboardingVisionRawJSON(tc.assessment, "good", "")
			out := mapAndScrubOnboarding(raw, locale)
			if out.PhotoQuality.Sufficient != tc.wantSufficient {
				t.Fatalf("sufficient=%v want %v reason=%q tips=%v", out.PhotoQuality.Sufficient, tc.wantSufficient, out.PhotoQuality.LimitedReason, out.PhotoQuality.Tips)
			}
			if !tc.wantSufficient {
				if out.PhotoQuality.LimitedReason != tc.wantReason {
					t.Fatalf("reason=%q want %q", out.PhotoQuality.LimitedReason, tc.wantReason)
				}
			}
			if tc.wantTipSub != "" {
				found := false
				for _, tip := range out.PhotoQuality.Tips {
					if strings.Contains(tip, tc.wantTipSub) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("tips=%v want substring %q", out.PhotoQuality.Tips, tc.wantTipSub)
				}
			}
		})
	}
}

func TestOnboardingPhotoGateTip_EndsWithPeriod(t *testing.T) {
	t.Parallel()
	keys := []string{
		"face_count_zero", "occlusion_glasses_glare", "face_count_multi", "occlusion",
		"framing_crop", "framing", "filter_heavy", "filter_beauty", "makeup_retake",
		"pixel_overexposed", "pixel_color_cast", "pixel_blocky", "makeup_soft",
		"lighting_backlit", "lighting_overexposed", "lighting_dim",
		"sharpness", "compression",
	}
	for _, locale := range []string{"vi", "en"} {
		for _, key := range keys {
			tip := onboardingPhotoGateTip(locale, key)
			if tip == "" {
				t.Fatalf("empty tip locale=%s key=%s", locale, key)
			}
			if !strings.HasSuffix(tip, ".") {
				t.Fatalf("tip %q locale=%s key=%s must end with period", tip, locale, key)
			}
		}
	}
}

func TestGateOnboardingPhotoAssessment_Priority(t *testing.T) {
	t.Parallel()
	assessment := `{"face_count":2,"face_frontal_full":"no","face_in_frame":"full","occlusion":"major","lighting":"backlit","sharpness":"blurry","compression":"heavy","filter":"heavy","makeup_filter":"clear"}`
	raw := onboardingVisionRawJSON(assessment, "good", "")
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if out.PhotoQuality.LimitedReason != PhotoLimitedReasonFaceCount {
		t.Fatalf("priority: got %q", out.PhotoQuality.LimitedReason)
	}
}

func TestGateOnboardingPhotoAssessment_MissingFaceInFrameNoReject(t *testing.T) {
	t.Parallel()
	assessment := `{"face_count":1,"face_frontal_full":"partial","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`
	raw := onboardingVisionRawJSON(assessment, "good", "")
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if !out.PhotoQuality.Sufficient {
		t.Fatalf("missing face_in_frame must not reject: reason=%q", out.PhotoQuality.LimitedReason)
	}
}

func TestGateOnboardingPhotoAssessment_MissingUnknownNoReject(t *testing.T) {
	t.Parallel()
	assessment := `{"makeup_filter":"none","face_frontal_full":"unknown","occlusion":"minor","lighting":"weird","sharpness":"soft","filter":"none"}`
	raw := onboardingVisionRawJSON(assessment, "good", "")
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if !out.PhotoQuality.Sufficient {
		t.Fatalf("should stay sufficient: reason=%q tips=%v", out.PhotoQuality.LimitedReason, out.PhotoQuality.Tips)
	}
}

func TestOnboardingPhotoQualityChecks_NonObjectAssessment(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRawJSON(`"not an object"`, "good", "")
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if out.PhotoQuality.Checks != nil {
		t.Fatalf("checks should be nil for non-object: %+v", out.PhotoQuality.Checks)
	}
	if !out.PhotoQuality.Sufficient {
		t.Fatal("non-object must not gate")
	}
}

func TestAveragePhotoNoIssues_CautiousSummary(t *testing.T) {
	t.Parallel()
	assessment := `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"soft","compression":"ok","filter":"none","makeup_filter":"none"}`
	raw := onboardingVisionRawJSON(assessment, "average", `,"issues":[]`)
	out := mapAndScrubOnboarding(raw, "vi")
	if !out.PhotoQuality.Sufficient {
		t.Fatal("average soft should remain sufficient")
	}
	want := averageOnboardingNoIssuesSummary("vi")
	if out.Summary != want {
		t.Fatalf("summary=%q want %q", out.Summary, want)
	}
	for _, line := range out.VisualObservations {
		low := strings.ToLower(line)
		if strings.Contains(low, "mịn") || strings.Contains(low, "hoàn hảo") {
			t.Fatalf("praise line left: %q", line)
		}
	}
}

func TestGoodPhoto_UnchangedWhenGatePasses(t *testing.T) {
	t.Parallel()
	aiSummary := "Da bóng nhẹ vùng trán."
	assessment := `{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`
	payload := `{"photo_assessment":` + assessment + `,` +
		`"skin_observations":{"overall_skin_type":"oily","t_zone":"slightly_oily","cheeks":"normal","pore_size":"medium","texture":"smooth","redness":"none","pigmentation":"even","acne_status":"clear","oiliness_level":"medium"},` +
		`"detailed_observations":"Da bóng nhẹ.","main_concerns":["dầu"],"skin_tone":"medium","undertone":"warm","photo_quality":"good","severity_level":"mild","primary_regions":["t_zone"],"concern_types":["oiliness"],"phase":"maintain","summary":"` + aiSummary + `"}`
	var raw onboardingVisionRaw
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		t.Fatal(err)
	}
	out := mapAndScrubOnboarding(raw, "vi")
	if !out.PhotoQuality.Sufficient {
		t.Fatal("good photo should stay sufficient")
	}
	if out.Summary != aiSummary && !strings.Contains(out.Summary, "bóng") {
		t.Fatalf("summary changed unexpectedly: %q", out.Summary)
	}
}
