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

func TestAlignSummary_VINegationWordConTable(t *testing.T) {
	t.Parallel()
	acneTile := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	for word := range onboardingVINegationWordBeforeCon {
		word := word
		t.Run(word, func(t *testing.T) {
			t.Parallel()
			summary := "Da " + word + " còn mụn."
			got := alignOnboardingSummaryWithIssues(summary, acneTile, "vi", true, nil)
			if got == summary {
				t.Fatalf("acne tile must replace %q got %q", summary, got)
			}
			got0 := alignOnboardingSummaryWithIssues(summary, nil, "vi", true, nil)
			if got0 != summary {
				t.Fatalf("0 tiles must keep %q got %q", summary, got0)
			}
		})
	}
}

func TestAlignSummary_DauConMunReplacedWithAcneTile(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	got := alignOnboardingSummaryWithIssues("Da đâu còn mụn.", issues, "vi", true, nil)
	if got == "Da đâu còn mụn." {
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
