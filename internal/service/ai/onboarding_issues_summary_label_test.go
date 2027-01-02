package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestAlignSummary_KeepsTanNhangWhenFrecklesTile(t *testing.T) {
	t.Parallel()
	summary := "Má bạn có vài tàn nhang ở hai bên."
	issues := []dto.OnboardingSkinIssue{{
		ID: "dark_spots", Kind: onboardingDarkSpotsKindFreckles, Label: "tàn nhang", Level: "mild", Why: "x",
	}}
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got=%q", got)
	}
}

func TestAlignSummary_KeepsDomNauDoNang(t *testing.T) {
	t.Parallel()
	summary := "Trên má có đốm nâu do nắng nhẹ."
	issues := []dto.OnboardingSkinIssue{{
		ID: "dark_spots", Kind: onboardingDarkSpotsKindSunSpots, Label: "đốm nâu do nắng", Level: "mild", Why: "x",
	}}
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got=%q", got)
	}
}

func TestDeterministicSummary_UsesDarkSpotsLabel(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "dark_spots", Kind: onboardingDarkSpotsKindFreckles, Label: "tàn nhang", Level: "mild", Why: "x",
	}}
	got := deterministicOnboardingSummaryFromIssues(issues, "vi")
	if !strings.Contains(got, "tàn nhang") || strings.Contains(got, "thâm") {
		t.Fatalf("got=%q", got)
	}
}

func TestSummaryMatch_NamDoesNotMatchDarkSpots(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "dark_spots", Level: "mild", Why: "x"}}
	if onboardingSummaryMatchesIssues("Nam giới có mụn.", issues, issues, "vi") {
		t.Fatal("nam must not match dark_spots")
	}
}

func TestReplaceTham_TwoStandaloneBothReplaced(t *testing.T) {
	t.Parallel()
	got := replaceStandaloneOnboardingThamPhrases("Thâm ở má và thâm ở trán.", "tàn nhang")
	low := strings.ToLower(got)
	if strings.Contains(low, "thâm") || strings.Count(low, "tàn nhang") != 2 {
		t.Fatalf("got=%q", got)
	}
}

func TestPostProcessOnboardingIssues_IdempotentFourKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, label, why, summary string
	}{
		{onboardingDarkSpotsKindFreckles, "tàn nhang", "Vài vết thâm trên má.", "Má có thâm và thâm nhẹ."},
		{onboardingDarkSpotsKindSunSpots, "đốm nâu do nắng", "Đốm thâm sau nắng.", "Có vài thâm."},
		{onboardingDarkSpotsKindMelasma, "mảng sạm (có thể là nám)", "Vài thâm trên má.", "Một vài thâm ở má."},
		{onboardingDarkSpotsKindPostAcne, "thâm sau mụn", "Thâm sau mụn ở cằm.", "Thâm sau mụn nhẹ."},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			base := []dto.OnboardingSkinIssue{{
				ID: "dark_spots", Kind: tc.kind, Label: tc.label, Level: "mild", Why: tc.why,
			}}
			runTwice := func() (iss []dto.OnboardingSkinIssue, sum string) {
				iss = append([]dto.OnboardingSkinIssue(nil), base...)
				sum = tc.summary
				postProcessOnboardingIssues(&iss, &sum, "vi")
				iss2 := append([]dto.OnboardingSkinIssue(nil), iss...)
				sum2 := sum
				postProcessOnboardingIssues(&iss2, &sum2, "vi")
				if iss[0].Why != iss2[0].Why || sum != sum2 {
					t.Fatalf("not idempotent: why %q→%q sum %q→%q", iss[0].Why, iss2[0].Why, sum, sum2)
				}
				return iss2, sum2
			}
			runTwice()
		})
	}
}

func TestReplaceTham_CapitalizesAtSentenceStart(t *testing.T) {
	t.Parallel()
	got := replaceStandaloneOnboardingThamPhrases("thâm ở má. thâm ở trán.", "tàn nhang")
	if !strings.HasPrefix(got, "Tàn nhang") {
		t.Fatalf("got=%q", got)
	}
}
