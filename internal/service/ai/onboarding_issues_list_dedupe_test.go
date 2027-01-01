package ai

import (
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestDedupeOnboardingIssueItems_GelCleanserPrefix(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Why: "x", Use: []string{"Sữa rửa mặt dạng gel dịu nhẹ"}, Avoid: []string{}},
		{ID: "oily", Why: "y", AutoFilled: true, Use: []string{"Sữa rửa mặt dạng gel dịu nhẹ, ít bọt"}, Avoid: []string{}},
	}
	dedupeOnboardingIssueListItemsAcrossTiles(issues)
	if len(issues[0].Use) != 1 || len(issues[1].Use) != 0 {
		t.Fatalf("issues=%+v", issues)
	}
	if issues[0].Use == nil || issues[1].Use == nil {
		t.Fatal("lists must not be nil")
	}
}

func TestDedupeOnboardingIssueItems_ExactAndPunctuation(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "a", Why: "x", Use: []string{"Kem chống nắng hàng ngày"}, Avoid: []string{}},
		{ID: "b", Why: "y", AutoFilled: true, Use: []string{"kem chống nắng hàng ngày."}, Avoid: []string{}},
	}
	dedupeOnboardingIssueListItemsAcrossTiles(issues)
	if len(issues[1].Use) != 0 {
		t.Fatalf("punctuation dup: %+v", issues)
	}
}

func TestDedupeOnboardingIssueItems_PrefixDupVsDifferentProductKept(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "a", Why: "x", Use: []string{"Kem dưỡng dạng gel mỏng nhẹ"}, Avoid: []string{}},
		{ID: "b", Why: "y", AutoFilled: true, Use: []string{"Kem dưỡng dạng kem đặc hơn"}, Avoid: []string{}},
	}
	dedupeOnboardingIssueListItemsAcrossTiles(issues)
	if len(issues[0].Use) != 1 || len(issues[1].Use) != 1 {
		t.Fatalf("gel vs kem must both stay: %+v", issues)
	}
}
