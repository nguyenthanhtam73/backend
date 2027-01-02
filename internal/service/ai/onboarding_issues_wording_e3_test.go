package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestCollapseDuplicateOnboardingLabels_NoPartialLabelSuffix(t *testing.T) {
	t.Parallel()
	in := "tàn nhang và tàn nhanggg"
	got := collapseDuplicateOnboardingLabels(in, "tàn nhang")
	if got != in {
		t.Fatalf("got %q want unchanged %q", got, in)
	}
}

func TestDropNheAfterLabel_ThreeKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, label, in, want string
	}{
		{onboardingDarkSpotsKindFreckles, "tàn nhang", "tàn nhang nhẹ ở má", "tàn nhang ở má"},
		{onboardingDarkSpotsKindSunSpots, "đốm nâu do nắng", "đốm nâu do nắng nhẹ", "đốm nâu do nắng"},
		{onboardingDarkSpotsKindMelasma, "mảng sạm (có thể là nám)", "mảng sạm (có thể là nám) nhẹ trên má", "mảng sạm (có thể là nám) trên má"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			got := dropNheAfterOnboardingLabel(tc.in, tc.label)
			if got != tc.want {
				t.Fatalf("kind %s: got %q want %q", tc.kind, got, tc.want)
			}
		})
	}
}

func TestDropNheAfterLabel_SkipsUnrelatedNhe(t *testing.T) {
	t.Parallel()
	in := "mụn nhẹ và tàn nhang nhẹ"
	got := dropNheAfterOnboardingLabel(in, "tàn nhang")
	want := "mụn nhẹ và tàn nhang"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestDropNheAfterLabel_KeepsNheBeforeOtherWords(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, label string
	}{
		{onboardingDarkSpotsKindFreckles, "tàn nhang"},
		{onboardingDarkSpotsKindSunSpots, "đốm nâu do nắng"},
		{onboardingDarkSpotsKindMelasma, "mảng sạm (có thể là nám)"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.kind+"/nhàng", func(t *testing.T) {
			t.Parallel()
			in := tc.label + " nhẹ nhàng"
			got := replaceStandaloneOnboardingThamPhrases("Da thâm nhẹ nhàng.", tc.label)
			if !strings.Contains(got, "nhẹ nhàng") || strings.Contains(strings.ToLower(got), "thâm") {
				t.Fatalf("got %q", got)
			}
			got2 := dropNheAfterOnboardingLabel(in, tc.label)
			if got2 != in {
				t.Fatalf("drop on label only: got %q want %q", got2, in)
			}
		})
		t.Run(tc.kind+"/hơn", func(t *testing.T) {
			t.Parallel()
			got := replaceStandaloneOnboardingThamPhrases("Có thâm nhẹ hơn trước.", tc.label)
			if !strings.Contains(got, "nhẹ hơn") {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestDropNheAfterTham_WhyAndSummary_ThreeKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, label, whyIn, sumIn string
	}{
		{
			onboardingDarkSpotsKindFreckles, "tàn nhang",
			"thâm nhẹ ở má.", "thâm nhẹ.",
		},
		{
			onboardingDarkSpotsKindSunSpots, "đốm nâu do nắng",
			"đốm thâm nhẹ trên trán.", "thâm nhẹ và đốm thâm",
		},
		{
			onboardingDarkSpotsKindMelasma, "mảng sạm (có thể là nám)",
			"thâm nhẹ.", "Mảng thâm nhẹ hay vết thâm.",
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			issues := []dto.OnboardingSkinIssue{{
				ID: "dark_spots", Kind: c.kind, Label: c.label, Level: "mild", Why: c.whyIn,
			}}
			sum := c.sumIn
			postProcessOnboardingIssues(&issues, &sum, "vi")
			why := issues[0].Why
			if strings.Contains(why, "nhẹ") {
				t.Fatalf("why still has nhẹ: %q", why)
			}
			if strings.Count(strings.ToLower(why), strings.ToLower(c.label)) != 1 {
				t.Fatalf("why=%q", why)
			}
			if strings.Contains(sum, "nhẹ") {
				t.Fatalf("summary still has nhẹ: %q", sum)
			}
			if strings.Count(strings.ToLower(sum), strings.ToLower(c.label)) != 1 {
				t.Fatalf("summary=%q", sum)
			}
		})
	}
}

func TestAlignDarkSpotsWhy_SkipsNegatedTham(t *testing.T) {
	t.Parallel()
	why := "Không có thâm rõ, chỉ vài tàn nhang nhạt."
	got := alignDarkSpotsWhyWithKind(why, onboardingDarkSpotsKindFreckles, "tàn nhang", "vi")
	if got != why {
		t.Fatalf("got %q want unchanged", got)
	}
}

func TestReplaceTham_MangThamAndDomThamNoDoubleLabel(t *testing.T) {
	t.Parallel()
	melasma := onboardingDarkSpotsDisplayLabel(onboardingDarkSpotsKindMelasma, "vi")
	gotM := replaceStandaloneOnboardingThamPhrases("mảng thâm trên má.", melasma)
	if strings.Contains(strings.ToLower(gotM), "mảng mảng") || strings.Contains(gotM, "thâm") {
		t.Fatalf("melasma got %q", gotM)
	}
	gotMCap := replaceStandaloneOnboardingThamPhrases("Mảng thâm trên má.", melasma)
	if !strings.HasPrefix(gotMCap, "Mảng") {
		t.Fatalf("cap melasma got %q", gotMCap)
	}
	sun := onboardingDarkSpotsDisplayLabel(onboardingDarkSpotsKindSunSpots, "vi")
	gotS := replaceStandaloneOnboardingThamPhrases("đốm thâm sau nắng.", sun)
	if strings.Contains(strings.ToLower(gotS), "đốm đốm") {
		t.Fatalf("sun_spots got %q", gotS)
	}
	gotSCap := replaceStandaloneOnboardingThamPhrases("Đốm thâm rõ.", sun)
	if !strings.HasPrefix(gotSCap, "Đốm") {
		t.Fatalf("cap sun got %q", gotSCap)
	}
}

func TestCollapseDuplicateOnboardingLabels_WithNheModifiers_ThreeKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, label, sep string
	}{
		{onboardingDarkSpotsKindFreckles, "tàn nhang", "và"},
		{onboardingDarkSpotsKindSunSpots, "đốm nâu do nắng", ","},
		{onboardingDarkSpotsKindMelasma, "mảng sạm (có thể là nám)", "hoặc"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			in := tc.label + " nhẹ " + tc.sep + " " + tc.label + " nhẹ ở má"
			got := polishOnboardingDarkSpotsLabelWording(in, tc.label)
			want := tc.label + " ở má"
			if got != want {
				t.Fatalf("got %q want %q", got, want)
			}
		})
	}
}

func TestReplaceTham_PostProcessWhy_ThreeKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, label, why string
	}{
		{onboardingDarkSpotsKindFreckles, "tàn nhang", "Có vết thâm và đốm thâm ở má."},
		{onboardingDarkSpotsKindSunSpots, "đốm nâu do nắng", "Vết thâm nhẹ và đốm thâm ở trán."},
		{onboardingDarkSpotsKindMelasma, "mảng sạm (có thể là nám)", "Đốm thâm hoặc thâm nhẹ ở má."},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			issues := []dto.OnboardingSkinIssue{{
				ID: "dark_spots", Kind: tc.kind, Label: tc.label, Level: "mild", Why: tc.why,
			}}
			postProcessOnboardingIssues(&issues, nil, "vi")
			if len(issues) != 1 {
				t.Fatalf("issues=%+v", issues)
			}
			why := issues[0].Why
			if strings.Count(strings.ToLower(why), strings.ToLower(tc.label)) != 1 {
				t.Fatalf("why=%q", why)
			}
			if strings.Contains(strings.ToLower(why), "thâm") && !strings.Contains(strings.ToLower(why), "quầng") {
				// standalone thâm phrases should be gone (post-acne protected phrases N/A here)
				for _, ph := range []string{"vết thâm", "đốm thâm"} {
					if strings.Contains(strings.ToLower(why), ph) {
						t.Fatalf("leftover phrase in why=%q", why)
					}
				}
			}
			if strings.Contains(why, "nhẹ") {
				t.Fatalf("nhẹ after label should drop: %q", why)
			}
		})
	}
}

func TestOnboardingDarkSpotsWordingE3_IdempotentThreeKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, label, why, summary string
	}{
		{onboardingDarkSpotsKindFreckles, "tàn nhang", "Có vết thâm và đốm thâm ở má.", "tàn nhang nhẹ và tàn nhang nhẹ"},
		{onboardingDarkSpotsKindSunSpots, "đốm nâu do nắng", "đốm nâu do nắng nhẹ", "vết thâm, đốm thâm nhẹ"},
		{onboardingDarkSpotsKindMelasma, "mảng sạm (có thể là nám)", "đốm thâm hoặc thâm nhẹ", "mảng sạm (có thể là nám) nhẹ"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			base := []dto.OnboardingSkinIssue{{
				ID: "dark_spots", Kind: tc.kind, Label: tc.label, Level: "mild", Why: tc.why,
			}}
			run := func(issues []dto.OnboardingSkinIssue, summary string) ([]dto.OnboardingSkinIssue, string) {
				iss := append([]dto.OnboardingSkinIssue(nil), issues...)
				sum := summary
				postProcessOnboardingIssues(&iss, &sum, "vi")
				return iss, sum
			}
			iss1, sum1 := run(base, tc.summary)
			iss2, sum2 := run(iss1, sum1)
			if len(iss1) != len(iss2) {
				t.Fatalf("issue count changed")
			}
			if len(iss1) > 0 && iss1[0].Why != iss2[0].Why {
				t.Fatalf("why not idempotent: %q → %q", iss1[0].Why, iss2[0].Why)
			}
			if sum1 != sum2 {
				t.Fatalf("summary not idempotent: %q → %q", sum1, sum2)
			}
		})
	}
}
