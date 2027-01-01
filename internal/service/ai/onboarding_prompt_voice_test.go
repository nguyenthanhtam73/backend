package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
)

func TestOnboardingSkinVisionPrompt_HasMorphologyVoiceOverride(t *testing.T) {
	t.Parallel()
	p := OnboardingSkinVisionPrompt()
	if !strings.Contains(p, onboardingMorphologyVoiceOverride) {
		t.Fatal("missing onboarding morphology voice override")
	}
	if !strings.Contains(p, "mày") {
		t.Fatal("shared morphology examples should still appear in full prompt")
	}
}

func TestOnboardingOwnedPromptLeads_NoMayTaoExamples(t *testing.T) {
	t.Parallel()
	// Onboarding-owned blocks only (shared VisionMorphologyRules may still mention mày for check-in parity).
	blobs := []string{
		onboardingSkinVisionLead,
		OnboardingSkinJSONSchemaBlock,
		OnboardingCoachJSONSchemaBlock,
	}
	bannedPhrases := []string{
		"mày đang", "của mày", "Má mày", "mày có", "mày ơi",
		"tao thấy", "xưng tao",
	}
	for _, blob := range blobs {
		low := strings.ToLower(blob)
		for _, p := range bannedPhrases {
			if strings.Contains(low, p) {
				t.Fatalf("onboarding-owned prompt contains banned phrase %q", p)
			}
		}
	}
	if !strings.Contains(onboardingSkinVisionLead, "bạn") {
		t.Fatal("vision lead missing bạn voice")
	}
}

func TestOnboardingSkinVisionPrompt_IssuesRules(t *testing.T) {
	t.Parallel()
	lead := onboardingSkinVisionLead
	if !strings.Contains(lead, "tối đa **4**") {
		t.Fatal("vision lead must cap issues at 4")
	}
	for _, needle := range []string{
		"answers.concerns",
		"dầu tẩy trang đặc",
		"gel rửa mặt có BHA nhẹ",
		"«sản phẩm dầu»",
		"**mọi** vấn đề",
	} {
		if !strings.Contains(lead, needle) {
			t.Fatalf("vision lead missing %q", needle)
		}
	}
	if !strings.Contains(OnboardingSkinJSONSchemaBlock, "concrete product-type") {
		t.Fatal("schema should require concrete use/avoid wording")
	}
}

func TestCheckinCoachPrompt_UnchangedMayVoice(t *testing.T) {
	t.Parallel()
	if got := androidPromptHash("intermediate"); got != goldenAndroidIntermediateHash {
		t.Fatalf("check-in android intermediate hash changed: %s", got)
	}
	web := GetCoachPromptForClient("beginner", domain.RefreshClientWeb)
	if !strings.Contains(web, "mày") {
		t.Fatal("check-in web coach should still use mày")
	}
}

func TestOnboardingVisionMap_NoMayInScrubbedOutput(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRaw{
		DetailedObservations: "Má mày đang đỏ nhẹ.",
		MainConcerns:         []string{"mụn"},
		Summary:              "Má mày có mụn viêm nhẹ.",
		ConcernTypes:         []string{"inflammatory_acne"},
		SeverityLevel:        "mild",
		Phase:                "calm_first",
		Issues: []onboardingIssueRaw{{
			ID: "acne", Level: "mild", Why: "Mày có nốt đỏ trên má.",
		}},
		SkinObservations: dtoOnboardingObsMinimal(),
		PhotoQuality:     "good",
	}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	applyOnboardingPostVisionScrubAndAlign(&out, "vi")
	for _, s := range []string{out.Summary, out.DetailedObservations, out.Issues[0].Why} {
		if strings.Contains(strings.ToLower(s), "mày") || strings.Contains(strings.ToLower(s), "tao") {
			t.Fatalf("still contains banned pronoun: %q", s)
		}
	}
}

func dtoOnboardingObsMinimal() dto.OnboardingSkinObservations {
	return dto.OnboardingSkinObservations{
		OverallSkinType: "combination",
		AcneStatus:      "inflammatory_acne",
	}
}
