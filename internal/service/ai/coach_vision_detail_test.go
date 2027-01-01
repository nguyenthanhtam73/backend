package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
)

func TestRequiredVisionDetailCitations_DynamicBar(t *testing.T) {
	t.Parallel()
	oneCue := `{"visible_observations":["má trái: mụn đỏ nhẹ"]}`
	if got := RequiredVisionDetailCitations(oneCue); got != 1 {
		t.Fatalf("1 cue: required=%d want 1", got)
	}
	out := &CoachStructuredOutput{
		SituationAnalysis: "Hôm nay má trái: mụn đỏ nhẹ trên ảnh.",
		ConcernAlignment:  "Khớp tag.",
	}
	if CountVisionDetailCitations(oneCue, out) < 1 {
		t.Fatal("one citation should count for one cue")
	}
	if !coachMeetsVisionDetailBar(oneCue, out) {
		t.Fatal("one cue should pass with one citation")
	}

	sixCues := `{"visible_observations":[
		"má trái: mụn đỏ",
		"má phải: thâm nhẹ",
		"trán: bóng dầu",
		"cằm: sần nhẹ",
		"mũi: lỗ chân lông to",
		"vùng mắt: khô"
	]}`
	if got := RequiredVisionDetailCitations(sixCues); got != MinVisionDetailCitations {
		t.Fatalf("6 cues: required=%d want cap %d", got, MinVisionDetailCitations)
	}

	if RequiredVisionDetailCitations(`{}`) != 0 {
		t.Fatal("empty vision should require 0 citations")
	}
}

func TestPrompts_NoFixedDetailCountDemands(t *testing.T) {
	t.Parallel()
	blobs := []string{
		coachCorePromptVI,
		GetCoachPrompt("beginner"),
		GetCoachPromptForClient("beginner", domain.RefreshClientWeb),
		CoachOutputJSONSchemaBlock,
		coachOutputJSONSchemaBlockAndroid,
		onboardingSkinVisionLead,
		OnboardingSkinJSONSchemaBlock,
	}
	forbidden := []string{
		"≥3–4", "≥3-4", "3–4 chi tiết", "Ít nhất 3–4", "Tối thiểu **5–7",
		"MINIMUM 5-7", "nhồi ≥3–4", "≥4–5 photo details",
	}
	for _, blob := range blobs {
		for _, bad := range forbidden {
			if strings.Contains(blob, bad) {
				t.Fatalf("forbidden %q still in prompt snippet …%s…", bad, blob[:min(120, len(blob))])
			}
		}
	}
	if !strings.Contains(coachCorePromptVI, "tối đa 4 ý") {
		t.Fatal("coach core missing tối đa 4 ý")
	}
	if !strings.Contains(onboardingSkinVisionLead, onboardingPhotoDetailRuleVI) {
		t.Fatal("onboarding vision lead missing new detailed_observations rule")
	}
	if !strings.Contains(CoachOutputJSONSchemaBlock, "at most 4 points") {
		t.Fatal("schema missing en at-most-4 rule")
	}
}