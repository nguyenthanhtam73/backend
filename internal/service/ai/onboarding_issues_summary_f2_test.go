package ai

import (
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestAlignSummary_ChangConMunVariantsReplacedWithAcneTile(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	for _, summary := range []string{
		"Da chẳng còn mụn.",
		"Da chả còn mụn ở cằm.",
		"Da hổng còn mụn.",
		"Da hông còn mụn.",
	} {
		got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
		if got == summary {
			t.Fatalf("must replace %q got %q", summary, got)
		}
	}
}

func TestAlignSummary_ChangConMunZeroTilesKept(t *testing.T) {
	t.Parallel()
	summary := "Da chẳng còn mụn."
	got := alignOnboardingSummaryWithIssues(summary, nil, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_ContrastConWithOilyTileStillKept(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "oily", Level: "mild", Why: "x"}}
	summary := "Má không khô, còn vùng chữ T bóng dầu."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}
