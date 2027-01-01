package ai

import (
	"regexp"
	"strings"
	"testing"
)

// viCoachWordBan matches «bạn» / bạn as a word (case-insensitive), not inside longer tokens.
var viCoachWordBan = regexp.MustCompile(`(?i)(?:^|[^\p{L}])bạn(?:$|[^\p{L}])`)

func rulesSuffix(msg string, vi bool) string {
	key := "Quy tắc khớp:"
	if !vi {
		key = "Matching rules"
	}
	i := strings.Index(msg, key)
	if i < 0 {
		return ""
	}
	return msg[i:]
}

func assertMatchRulesNoVoiceInstruction(t *testing.T, rules string) {
	t.Helper()
	if strings.Contains(rules, "Xưng hô:") || strings.Contains(rules, "không «mày»") {
		t.Fatalf("rules must not override pronouns: %q", rules)
	}
	if strings.Contains(rules, `never "mày"`) || strings.Contains(rules, "Voice: address the user") {
		t.Fatalf("en rules must not override pronouns: %q", rules)
	}
}

func assertViCoachTextNoBanWord(t *testing.T, text string) {
	t.Helper()
	if viCoachWordBan.MatchString(text) {
		t.Fatalf("vietnamese coach appendix must not contain word bạn: %q", text)
	}
}

func viOnboardingCoachAnswersSuffix(msg string) string {
	const key = "USER_ANSWERS (người dùng tự chọn trước khi chụp):"
	i := strings.Index(msg, key)
	if i < 0 {
		return ""
	}
	return msg[i:]
}

func assertMatchRulesHasBannedWordsBullet(t *testing.T, rules string, vi bool) {
	t.Helper()
	if vi {
		if !strings.Contains(rules, "Không dùng các từ: hàng rào, kỵ nhau, routine, Beta.") {
			t.Fatalf("missing vi banned-words bullet: %q", rules)
		}
		return
	}
	if !strings.Contains(rules, "Do not use: barrier fence metaphor") {
		t.Fatalf("missing en banned-words bullet: %q", rules)
	}
}

func TestCoachPhotoVsUserSaidRules_OnboardingNoVoiceOverride(t *testing.T) {
	t.Parallel()
	vision := []byte(`{"summary":"x"}`)
	viMsg := BuildOnboardingCoachUserMessage(vision, "vi", OnboardingCoachUserAnswers{Goal: "glow"})
	viAppendix := viOnboardingCoachAnswersSuffix(viMsg)
	assertViCoachTextNoBanWord(t, viAppendix)
	viRules := rulesSuffix(viMsg, true)
	if !strings.Contains(viRules, "Đúng như đã chọn") {
		t.Fatalf("expected pronoun-free vi example: %q", viRules)
	}
	assertMatchRulesNoVoiceInstruction(t, viRules)
	assertMatchRulesHasBannedWordsBullet(t, viRules, true)

	enMsg := BuildOnboardingCoachUserMessage(vision, "en", OnboardingCoachUserAnswers{Goal: "glow"})
	enRules := rulesSuffix(enMsg, false)
	assertMatchRulesNoVoiceInstruction(t, enRules)
	assertMatchRulesHasBannedWordsBullet(t, enRules, false)
}

func TestCoachPhotoVsUserSaidRules_CheckInNoVoiceOverride(t *testing.T) {
	t.Parallel()
	viRules := FormatCoachPhotoVsUserSaidRulesBlock("vi")
	assertViCoachTextNoBanWord(t, viRules)
	if !strings.Contains(viRules, "Tự thấy da khô") {
		t.Fatalf("expected vi mismatch example: %q", viRules)
	}
	assertMatchRulesNoVoiceInstruction(t, viRules)
	assertMatchRulesHasBannedWordsBullet(t, viRules, true)

	enRules := FormatCoachPhotoVsUserSaidRulesBlock("en")
	assertMatchRulesNoVoiceInstruction(t, enRules)
	assertMatchRulesHasBannedWordsBullet(t, enRules, false)
}