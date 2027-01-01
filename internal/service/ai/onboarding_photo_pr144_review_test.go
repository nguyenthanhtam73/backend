package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestOnboardingPrompt_OcclusionGlassesAndDimLighting(t *testing.T) {
	t.Parallel()
	schema := OnboardingSkinJSONSchemaBlock
	if !strings.Contains(schema, "eyeglasses alone") || !strings.Contains(schema, "glasses_glare") {
		t.Fatal("schema must define eyeglasses minor vs glare major")
	}
	if !strings.Contains(schema, `"dim" ONLY`) || !strings.Contains(schema, "still readable") {
		t.Fatal("schema must restrict dim lighting")
	}
}

func TestOnboardingVisionPhotosUserLine_MultiPhotoFaceCountRules(t *testing.T) {
	t.Parallel()
	line := onboardingVisionPhotosUserLine(2)
	if !strings.Contains(line, "never summed") || !strings.Contains(line, "main frontal") {
		t.Fatalf("multi-photo user line: %q", line)
	}
	if !strings.Contains(OnboardingSkinJSONSchemaBlock, "never sum across") {
		t.Fatal("schema must state per-photo face_count")
	}
}

func TestGateOnboarding_OcclusionMajor_GlassesGlareTip(t *testing.T) {
	t.Parallel()
	assessment := `{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"major","occlusion_cause":"glasses_glare","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`
	out := mapOnboardingVisionRaw(onboardingVisionRawJSON(assessment, "good", ""), "vi", OnboardingCoachUserAnswers{})
	if out.PhotoQuality.Tips[0] != onboardingPhotoGateTip("vi", "occlusion_glasses_glare") {
		t.Fatalf("tips=%v", out.PhotoQuality.Tips)
	}
}

func TestGateOnboarding_OcclusionMajor_DefaultTipNoGlassesWord(t *testing.T) {
	t.Parallel()
	assessment := `{"face_count":1,"face_frontal_full":"yes","face_in_frame":"full","occlusion":"major","occlusion_cause":"mask","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`
	out := mapOnboardingVisionRaw(onboardingVisionRawJSON(assessment, "good", ""), "vi", OnboardingCoachUserAnswers{})
	if strings.Contains(out.PhotoQuality.Tips[0], "kính") {
		t.Fatalf("default occlusion tip must not mention kính: %q", out.PhotoQuality.Tips[0])
	}
	if !strings.Contains(out.PhotoQuality.Tips[0], "khẩu trang") {
		t.Fatalf("tips=%v", out.PhotoQuality.Tips)
	}
}

func TestGateOnboarding_FaceCountZeroTipExactVI(t *testing.T) {
	t.Parallel()
	got := onboardingPhotoGateTip("vi", "face_count_zero")
	want := "Chụp lại để thấy rõ khuôn mặt của bạn."
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestAverageNoIssuesSummaryExactEN(t *testing.T) {
	t.Parallel()
	want := "Bé Da doesn't see anything standing out in this photo, but it isn't very clear, so something may be missed."
	if got := averageOnboardingNoIssuesSummary("en"); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestParsePhotoAssessmentInt_JSONString(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw  string
		want *int
	}{
		{`"2"`, intPtr(2)},
		{`" 1 "`, intPtr(1)},
		{`"x"`, nil},
		{`"2.5"`, nil},
	} {
		got := parsePhotoAssessmentInt(json.RawMessage(tc.raw))
		if !intPtrEqual(got, tc.want) {
			t.Fatalf("raw %s: got %v want %v", tc.raw, got, tc.want)
		}
	}
}

func TestParsePhotoAssessmentInt_StringFaceCountGate(t *testing.T) {
	t.Parallel()
	assessment := `{"face_count":"1","face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`
	out := mapOnboardingVisionRaw(onboardingVisionRawJSON(assessment, "good", ""), "vi", OnboardingCoachUserAnswers{})
	if !out.PhotoQuality.Sufficient {
		t.Fatal("face_count \"1\" should parse as 1 and pass gate")
	}
	invalid := `{"face_count":"two","face_frontal_full":"yes","face_in_frame":"full","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`
	out2 := mapOnboardingVisionRaw(onboardingVisionRawJSON(invalid, "good", ""), "vi", OnboardingCoachUserAnswers{})
	if !out2.PhotoQuality.Sufficient {
		t.Fatal("invalid face_count string must not reject")
	}
}

func TestShouldDropOnboardingPraiseSentence_StrictNegationExact(t *testing.T) {
	t.Parallel()
	type tc struct {
		s    string
		drop bool
	}
	cases := []tc{
		{s: "Da không bị khô, rất mịn màng.", drop: true},
		{s: "Da chưa thật mịn màng.", drop: false},
		{s: "Da không hoàn hảo.", drop: false},
		{s: "Da không bị khô và rất mịn màng.", drop: true},
		{s: "Làn da không tì vết.", drop: true},
		{s: "Skin is not very smooth.", drop: false},
		{s: "Skin isn't dry, it's very smooth.", drop: true},
		{s: "Da chưa thật mịn màng nên cần theo dõi.", drop: false},
		{s: "Da không hoàn hảo nhưng ổn.", drop: false},
		{s: "Skin isn't very smooth in this light.", drop: false},
		{s: "Da rất mịn màng.", drop: true},
		{s: "Không tì vết luôn nhé.", drop: true},
	}
	for _, c := range cases {
		got := shouldDropOnboardingPraiseSentence(c.s)
		if got != c.drop {
			t.Fatalf("sentence %q: drop=%v want %v", c.s, got, c.drop)
		}
	}
}

func TestSplitOnboardingCoachSentences_DecimalPeriod(t *testing.T) {
	t.Parallel()
	in := "Dùng BHA 2.5% nhẹ. Hướng xử lý: rửa dịu."
	sents := splitOnboardingCoachSentences(in)
	if len(sents) != 2 {
		t.Fatalf("sentences=%v", sents)
	}
	if !strings.Contains(sents[0], "2.5%") {
		t.Fatalf("decimal must stay in one sentence: %v", sents)
	}
}

func TestApplyAverage_FiltersDetailedObservationsPraise(t *testing.T) {
	t.Parallel()
	var v dto.OnboardingSkinAnalyzeResponse
	v.PhotoQuality.Sufficient = true
	v.PhotoQuality.ModelPhotoQuality = "average"
	v.DetailedObservations = "Da hơi bóng. Da rất mịn màng."
	applyAveragePhotoQualityCautiousCopy(&v, "vi")
	if strings.Contains(strings.ToLower(v.DetailedObservations), "mịn màng") {
		t.Fatalf("detailed=%q", v.DetailedObservations)
	}
	if !strings.Contains(v.DetailedObservations, "bóng") {
		t.Fatalf("non-praise kept: %q", v.DetailedObservations)
	}
}

func TestGateOnboarding_FaceCountOne_MultiPhotoPromptScenario(t *testing.T) {
	t.Parallel()
	assessment := `{"face_count":1,"face_frontal_full":"partial","face_in_frame":"full","occlusion":"minor","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`
	out := mapOnboardingVisionRaw(onboardingVisionRawJSON(assessment, "good", ""), "vi", OnboardingCoachUserAnswers{})
	if !out.PhotoQuality.Sufficient {
		t.Fatalf("single-person partial angle should stay sufficient: %q", out.PhotoQuality.LimitedReason)
	}
}

func intPtr(n int) *int { return &n }

func intPtrEqual(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
