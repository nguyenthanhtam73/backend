package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
)

func TestBuildDailyCheckInCoachContext_MatchRulesWithProfile(t *testing.T) {
	t.Parallel()
	snap, _ := json.Marshal(map[string]any{"goal": "clear_acne", "body_concerns": []string{"acne"}})
	profile := &domain.SkinProfile{
		SkinType:           "dry",
		OnboardingSnapshot: snap,
	}
	check := &domain.SkinCheck{
		ClimateContext: json.RawMessage(`{"ui_locale":"vi"}`),
	}
	ctx := BuildDailyCheckInCoachContext(check, profile)
	if !strings.Contains(ctx, "Quy tắc khớp:") || !strings.Contains(ctx, "Đúng như đã chọn") {
		t.Fatalf("missing vi match rules:\n%s", ctx)
	}
	if !strings.Contains(ctx, "Ở check-in hằng ngày:") || !strings.Contains(ctx, "Không mở đầu lần nào cũng bằng") {
		t.Fatalf("missing check-in-only vi rule:\n%s", ctx)
	}
	viRules := rulesSuffix(ctx, true)
	assertViCoachTextNoBanWord(t, viRules)
	assertMatchRulesNoVoiceInstruction(t, viRules)
	assertMatchRulesHasBannedWordsBullet(t, viRules, true)
}

func TestBuildDailyCheckInCoachContext_NoMatchRulesWithoutProfileFields(t *testing.T) {
	t.Parallel()
	ctx := BuildDailyCheckInCoachContext(nil, nil)
	if strings.Contains(ctx, "Quy tắc khớp:") || strings.Contains(ctx, "Matching rules") {
		t.Fatal("rules must be absent without profile fields")
	}
	empty := BuildDailyCheckInCoachContext(nil, &domain.SkinProfile{})
	if strings.Contains(empty, "Quy tắc khớp:") {
		t.Fatal("sparse profile should not add rules")
	}
}

func TestBuildDailyCheckInCoachContext_MatchRulesEN(t *testing.T) {
	t.Parallel()
	profile := &domain.SkinProfile{SkinType: "oily"}
	check := &domain.SkinCheck{ClimateContext: json.RawMessage(`{"ui_locale":"en"}`)}
	ctx := BuildDailyCheckInCoachContext(check, profile)
	if !strings.Contains(ctx, "Matching rules") {
		t.Fatalf("missing en rules: %s", ctx)
	}
	if !strings.Contains(ctx, "In daily check-ins:") || !strings.Contains(ctx, "Do not open every time with") {
		t.Fatalf("missing check-in-only en rule: %s", ctx)
	}
	enRules := rulesSuffix(ctx, false)
	assertMatchRulesNoVoiceInstruction(t, enRules)
	assertMatchRulesHasBannedWordsBullet(t, enRules, false)
}