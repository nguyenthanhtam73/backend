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

func TestCoachPhotoDetailRule_ClearOnlyWhenPhotoClear(t *testing.T) {
	t.Parallel()
	const viClause = "nếu ảnh đủ rõ thì nói vùng còn lại trông ổn; ảnh chưa rõ thì không khẳng định"
	const enClause = "if the photo is clear enough, note the other regions look fine; if the photo is not clear, do not claim that"
	if !strings.Contains(coachPhotoDetailRuleVI, viClause) {
		t.Fatalf("vi rule missing clause: %q", coachPhotoDetailRuleVI)
	}
	if !strings.Contains(coachPhotoDetailRuleEN, enClause) {
		t.Fatalf("en rule missing clause: %q", coachPhotoDetailRuleEN)
	}
	for _, bad := range []string{"rồi nói rõ vùng còn lại trông ổn", "then note other regions look calm"} {
		if strings.Contains(coachPhotoDetailRuleVI, bad) || strings.Contains(coachPhotoDetailRuleEN, bad) {
			t.Fatalf("old unconditional clause still present: %q", bad)
		}
	}
	for _, blob := range []string{CoachOutputJSONSchemaBlock, coachOutputJSONSchemaBlockAndroid} {
		if !strings.Contains(blob, enClause) {
			t.Fatal("schema missing en clear-photo clause")
		}
		if strings.Contains(blob, "then note other regions look calm") {
			t.Fatal("schema still has old en clause")
		}
	}
	web := GetCoachPrompt("intermediate")
	if !strings.Contains(web, viClause) {
		t.Fatal("web coach missing vi clear-photo clause")
	}
	if strings.Contains(web, "rồi nói rõ vùng còn lại trông ổn") {
		t.Fatal("web coach still has old vi clause")
	}
}