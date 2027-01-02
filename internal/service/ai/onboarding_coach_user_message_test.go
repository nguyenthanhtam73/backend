package ai

import (
	"strings"
	"testing"
)

func TestBuildOnboardingCoachUserMessage_NoAnswersUnchanged(t *testing.T) {
	t.Parallel()
	vision := []byte(`{"summary":"test-only"}`)
	got := BuildOnboardingCoachUserMessage(vision, "vi", OnboardingCoachUserAnswers{})
	want := BuildOnboardingCoachUserMessage(vision, "vi", OnboardingCoachUserAnswers{})
	if got != want {
		t.Fatal("golden mismatch")
	}
	if strings.Contains(got, "USER_ANSWERS") {
		t.Fatalf("must not include USER_ANSWERS without answers: %q", got)
	}
	// Byte-stable legacy prefix (no answers suffix).
	if !strings.HasPrefix(got, "**Output locale: Vietnamese (vi).**") {
		t.Fatalf("unexpected prefix: %q", got[:80])
	}
	if !strings.Contains(got, `{"summary":"test-only"}`) {
		t.Fatal("missing vision json")
	}
	en := BuildOnboardingCoachUserMessage(vision, "en", OnboardingCoachUserAnswers{})
	if strings.Contains(en, "USER_ANSWERS") {
		t.Fatal("en must not include USER_ANSWERS without answers")
	}
}

func TestBuildOnboardingCoachUserMessage_WithAnswersVI(t *testing.T) {
	t.Parallel()
	vision := []byte(`{"summary":"x"}`)
	answers := OnboardingCoachUserAnswers{
		Goal:         "clear_acne",
		Concerns:     []string{"acne", "hyperpigmentation"},
		SkinTypeSelf: "dry",
	}
	msg := BuildOnboardingCoachUserMessage(vision, "vi", answers)
	if !strings.Contains(msg, "USER_ANSWERS (người dùng tự chọn trước khi chụp):") {
		t.Fatal("missing USER_ANSWERS header")
	}
	if !strings.Contains(msg, "Mục tiêu: giảm mụn") || !strings.Contains(msg, "Đang lo:") || !strings.Contains(msg, "Tự nhận loại da: da khô") {
		t.Fatalf("labels: %s", msg[len(msg)-600:])
	}
	if !strings.Contains(msg, "Quy tắc khớp:") || !strings.Contains(msg, "Đúng như đã chọn") {
		t.Fatal("missing match rules")
	}
	assertViCoachTextNoBanWord(t, viOnboardingCoachAnswersSuffix(msg))
	if strings.Contains(msg, "Ở check-in hằng ngày:") || strings.Contains(msg, "In daily check-ins:") {
		t.Fatal("onboarding coach must not include daily check-in-only rule")
	}
	viRules := rulesSuffix(msg, true)
	assertMatchRulesNoVoiceInstruction(t, viRules)
	assertMatchRulesHasBannedWordsBullet(t, viRules, true)
}

func TestBuildOnboardingCoachUserMessage_WithAnswersEN(t *testing.T) {
	t.Parallel()
	vision := []byte(`{"summary":"x"}`)
	answers := OnboardingCoachUserAnswers{Goal: "glow", SkinTypeSelf: "oily"}
	msg := BuildOnboardingCoachUserMessage(vision, "en", answers)
	if !strings.Contains(msg, "USER_ANSWERS (what the user picked before the photo):") {
		t.Fatal("missing en USER_ANSWERS header")
	}
	if !strings.Contains(msg, "Goal: healthy glow") || !strings.Contains(msg, "Self-described skin type: oily skin") {
		t.Fatalf("en labels: %s", msg[len(msg)-500:])
	}
	if !strings.Contains(msg, "Matching rules") || !strings.Contains(msg, "Just like you said") {
		t.Fatal("missing en match rules")
	}
}

func TestBuildOnboardingCoachUserMessage_PartialAnswers(t *testing.T) {
	t.Parallel()
	vision := []byte(`{}`)
	msg := BuildOnboardingCoachUserMessage(vision, "vi", OnboardingCoachUserAnswers{Goal: "unsure"})
	if !strings.Contains(msg, "Mục tiêu: chưa chắc") {
		t.Fatal("expected goal only block")
	}
	if strings.Contains(msg, "Đang lo:") {
		t.Fatal("should omit empty concerns line")
	}
}
