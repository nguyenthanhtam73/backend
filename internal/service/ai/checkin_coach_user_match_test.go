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
	if !strings.Contains(ctx, "Quy tắc khớp:") || !strings.Contains(ctx, "Đúng như bạn nói") {
		t.Fatalf("missing vi match rules:\n%s", ctx)
	}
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
}