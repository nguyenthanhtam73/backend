package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func visionJSONForCoachBuild() []byte {
	return []byte(`{"summary":"fixture"}`)
}

func averageVisionNoIssues() *dto.OnboardingSkinAnalyzeResponse {
	var v dto.OnboardingSkinAnalyzeResponse
	v.PhotoQuality.Sufficient = true
	v.PhotoQuality.ModelPhotoQuality = "average"
	return &v
}

func TestBuildOnboardingCoachUserMessage_AverageNoIssues_NoPraiseNote(t *testing.T) {
	t.Parallel()
	base := BuildOnboardingCoachUserMessage(visionJSONForCoachBuild(), "vi", OnboardingCoachUserAnswers{})
	withNote := buildOnboardingCoachUserMessage(visionJSONForCoachBuild(), "vi", OnboardingCoachUserAnswers{}, averageVisionNoIssues())
	if strings.Contains(base, `photo_quality="average"`) || strings.Contains(base, "khen da trong coaching_notes") {
		t.Fatal("base coach message must not include average no-praise note")
	}
	if !strings.Contains(withNote, `photo_quality="average"`) || !strings.Contains(withNote, "khen da trong coaching_notes") {
		t.Fatalf("average+no-issues must include no-praise note:\n%s", withNote[len(withNote)-400:])
	}
}

func TestBuildOnboardingCoachUserMessage_AverageWithIssues_NoNote(t *testing.T) {
	t.Parallel()
	v := averageVisionNoIssues()
	v.Issues = []dto.OnboardingSkinIssue{{Why: "Da bóng nhẹ"}}
	msg := buildOnboardingCoachUserMessage(visionJSONForCoachBuild(), "vi", OnboardingCoachUserAnswers{}, v)
	if strings.Contains(msg, "khen da trong coaching_notes") {
		t.Fatal("average with issues must not add no-praise note")
	}
}

func TestFilterOnboardingPraiseCoachingNotes_MixedSentences(t *testing.T) {
	t.Parallel()
	in := "Da vùng trán hơi bóng.\n\nDa rất mịn màng hoàn hảo. Hướng xử lý: rửa dịu."
	got := filterOnboardingPraiseCoachingNotes(in, "vi")
	if strings.Contains(strings.ToLower(got), "mịn màng") {
		t.Fatalf("praise sentence should be dropped: %q", got)
	}
	if !strings.Contains(got, "trán") || !strings.Contains(got, "Hướng xử lý") {
		t.Fatalf("non-praise kept: %q", got)
	}
}

func TestFilterOnboardingPraiseCoachingNotes_AllPraiseFallback(t *testing.T) {
	t.Parallel()
	got := filterOnboardingPraiseCoachingNotes("Da bạn rất mịn màng, không tì vết.", "vi")
	want := averageOnboardingCoachPraiseFallback("vi")
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestFilterOnboardingPraiseCoachingNotes_GoodPhotoUntouched(t *testing.T) {
	t.Parallel()
	in := "Da bạn rất khỏe và sẵn sàng.\n\nHướng xử lý: SPF."
	var v dto.OnboardingSkinAnalyzeResponse
	v.PhotoQuality.Sufficient = true
	v.PhotoQuality.ModelPhotoQuality = "good"
	v.CoachingNotes = in
	applyOnboardingAveragePhotoCoachSafetyNet(&v, "vi")
	if v.CoachingNotes != in {
		t.Fatalf("good photo coaching should be untouched: %q", v.CoachingNotes)
	}
}

func TestApplyAveragePhotoQualityCautiousCopy_FiltersCoachPraise(t *testing.T) {
	t.Parallel()
	var v dto.OnboardingSkinAnalyzeResponse
	v.PhotoQuality.Sufficient = true
	v.PhotoQuality.ModelPhotoQuality = "average"
	v.CoachingNotes = "Tóm lại da ổn.\n\nDa mịn màng lắm nhé."
	applyAveragePhotoQualityCautiousCopy(&v, "vi")
	if strings.Contains(strings.ToLower(v.CoachingNotes), "mịn màng") {
		t.Fatalf("coach praise filtered: %q", v.CoachingNotes)
	}
	if !strings.Contains(v.CoachingNotes, "Tóm lại") {
		t.Fatalf("non-praise kept: %q", v.CoachingNotes)
	}
}
