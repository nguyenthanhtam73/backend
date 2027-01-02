package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestPostProcess_MergeZonesBeforeDrop_KeepsMixedDarkSpots(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "dark_spots", Kind: onboardingDarkSpotsKindSunSpots, Label: "đốm nâu do nắng", Level: "mild",
		Why: "Quầng thâm dưới mắt và vài đốm nâu trên má.", Zones: []string{},
	}}
	postProcessOnboardingIssues(&issues, nil, "vi")
	if len(issues) != 1 {
		t.Fatalf("tile dropped: %+v", issues)
	}
	if !onboardingIssueZonesIncludeFaceZone(issues[0].Zones) {
		t.Fatalf("zones=%v", issues[0].Zones)
	}
}

func TestPostProcess_MergeZonesBeforeDrop_PureQuangStillDropped(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "dark_spots", Level: "mild",
		Why: "Quầng thâm dưới mắt rõ.", Zones: []string{},
	}}
	postProcessOnboardingIssues(&issues, nil, "vi")
	if len(issues) != 0 {
		t.Fatalf("got %+v", issues)
	}
}

func TestCollapseDuplicateOnboardingLabels_AllKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, label string
		sep         string
	}{
		{onboardingDarkSpotsKindFreckles, "tàn nhang", "và"},
		{onboardingDarkSpotsKindSunSpots, "đốm nâu do nắng", ","},
		{onboardingDarkSpotsKindMelasma, "mảng sạm (có thể là nám)", "hoặc"},
		{onboardingDarkSpotsKindPostAcne, "thâm sau mụn", "hay"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			dup := tc.label + " " + tc.sep + " " + tc.label + " ở má"
			got := collapseDuplicateOnboardingLabels(dup, tc.label)
			want := tc.label + " ở má"
			if got != want {
				t.Fatalf("got %q want %q", got, want)
			}
		})
	}
}

func TestReplaceTham_CollapsesDoubleLabel(t *testing.T) {
	t.Parallel()
	got := replaceStandaloneOnboardingThamPhrases("vết thâm và đốm thâm ở má", "tàn nhang")
	if !strings.EqualFold(got, "tàn nhang ở má") || strings.Count(strings.ToLower(got), "tàn nhang") != 1 {
		t.Fatalf("got %q", got)
	}
}

func TestReplaceTham_CollapseIdempotentFourKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, label, in string
	}{
		{onboardingDarkSpotsKindFreckles, "tàn nhang", "Thâm và thâm ở má."},
		{onboardingDarkSpotsKindSunSpots, "đốm nâu do nắng", "Vết thâm, đốm thâm trên má."},
		{onboardingDarkSpotsKindMelasma, "mảng sạm (có thể là nám)", "Đốm thâm hoặc thâm ở má."},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			why1 := alignDarkSpotsWhyWithKind(tc.in, tc.kind, tc.label, "vi")
			why2 := alignDarkSpotsWhyWithKind(why1, tc.kind, tc.label, "vi")
			if why1 != why2 {
				t.Fatalf("not idempotent: %q vs %q", why1, why2)
			}
			if strings.Count(why1, tc.label) > 1 {
				t.Fatalf("duplicate label in %q", why1)
			}
		})
	}
}
