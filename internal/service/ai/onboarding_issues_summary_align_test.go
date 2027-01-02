package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestAlignSummary_SentenceNegationDropsOnlyContradictingSentence(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	summary := "Da bạn không có mụn viêm. Má có vài nốt đỏ nhỏ."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if strings.Contains(strings.ToLower(got), "không có") {
		t.Fatalf("contradiction kept: %q", got)
	}
	if !strings.Contains(strings.ToLower(got), "nốt đỏ") {
		t.Fatalf("good sentence lost: %q", got)
	}
}

func TestAlignSummary_NegationAboutNoTileIssueKeepsSentence(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	summary := "Da không bóng dầu. Cằm có mụn viêm nhẹ."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_KhongDeuMauNotNegationWithUnevenTile(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "uneven_tone", Level: "mild", Why: "x"}}
	summary := "Má hơi không đều màu."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_HetMunWithAcneTileDropsSentence(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	summary := "Da đã hết mụn. Trán có mụn viêm nhẹ."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if strings.Contains(strings.ToLower(got), "hết mụn") {
		t.Fatalf("got %q", got)
	}
}

func TestSplitSummarySentences_DoesNotSplitDecimal(t *testing.T) {
	t.Parallel()
	got := splitOnboardingSummarySentences("pH 5.5 vẫn ổn. Má có mụn.")
	if len(got) != 2 || !strings.Contains(got[0], "5.5") {
		t.Fatalf("got %v", got)
	}
}

func TestAlignSummary_DropsSentenceNamingPhantomIssue(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	summary := "Má hơi khô. Cằm có vài nốt đỏ."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if strings.Contains(strings.ToLower(got), "khô") {
		t.Fatalf("phantom dryness kept: %q", got)
	}
	if !strings.Contains(strings.ToLower(got), "nốt đỏ") {
		t.Fatalf("valid sentence lost: %q", got)
	}
}

func TestAlignSummary_ZeroTilesNamesIssueNeutral(t *testing.T) {
	t.Parallel()
	got := alignOnboardingSummaryWithIssues("Má có vài mụn nhỏ.", nil, "vi", true, nil)
	want := neutralEmptyOnboardingSummary("vi")
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestAlignSummary_ZeroTilesNoIssueKept(t *testing.T) {
	t.Parallel()
	summary := "Da trông khỏe và tươi."
	got := alignOnboardingSummaryWithIssues(summary, nil, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestDeterministicSummary_WithZonesTwoTilesAndLabel(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild", Zones: []string{"chin", "forehead"}},
		{ID: "dark_spots", Kind: onboardingDarkSpotsKindFreckles, Label: "tàn nhang", Level: "mild"},
	}
	got := deterministicOnboardingSummaryFromIssues(issues, "vi")
	if !strings.Contains(got, "tàn nhang") || !strings.Contains(got, "cằm") || strings.Contains(got, "/") {
		t.Fatalf("got %q", got)
	}
	noZones := []dto.OnboardingSkinIssue{{ID: "dryness", Level: "mild"}}
	got2 := deterministicOnboardingSummaryFromIssues(noZones, "vi")
	if strings.Contains(got2, " ở ") {
		t.Fatalf("should omit zones: %q", got2)
	}
}

func TestDeterministicSummary_EnglishZones(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Zones: []string{"cheeks", "nose"}}}
	got := deterministicOnboardingSummaryFromIssues(issues, "en")
	if !strings.Contains(got, "cheeks and nose") || !strings.Contains(got, "main thing Bé Da sees") {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_ENNegationSentenceDropped(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	summary := "You have no breakouts. A few small pimples on the chin."
	got := alignOnboardingSummaryWithIssues(summary, issues, "en", true, nil)
	if strings.Contains(strings.ToLower(got), "no breakouts") {
		t.Fatalf("got %q", got)
	}
}

func TestOnboardingSummaryOutputs_NoSlash(t *testing.T) {
	t.Parallel()
	ids := []string{"acne", "dark_spots", "large_pores", "dryness", "redness", "oily", "uneven_tone", "texture", "fine_lines"}
	for _, loc := range []string{"vi", "en"} {
		for _, id := range ids {
			if strings.Contains(friendlyOnboardingIssueLabel(id, loc), "/") {
				t.Fatalf("%s %s has slash", loc, id)
			}
		}
	}
	issueFixtures := [][]dto.OnboardingSkinIssue{
		{{ID: "acne", Level: "mild", Zones: []string{"chin"}}},
		{{ID: "redness", Level: "mild"}, {ID: "texture", Level: "mild", Zones: []string{"cheeks"}}},
		{{ID: "dark_spots", Kind: onboardingDarkSpotsKindFreckles, Label: "tàn nhang", Level: "mild", Zones: []string{"cheeks"}}},
	}
	for _, loc := range []string{"vi", "en"} {
		for _, iss := range issueFixtures {
			if strings.Contains(deterministicOnboardingSummaryFromIssues(iss, loc), "/") {
				t.Fatalf("%s deterministic has slash: %v", loc, iss)
			}
		}
	}
}

func TestAlignSummary_AutoFilledTileCountsForPhantomCheck(t *testing.T) {
	t.Parallel()
	summary := "Có vài nốt mụn ở cằm. Vùng chữ T hơi bóng dầu."
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild", Zones: []string{"chin"}},
		{ID: "oily", Level: "mild", Zones: []string{"t_zone"}, AutoFilled: true},
	}
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_MixedClauseNegationAndAffirmationKept(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	summary := "Da không có mụn viêm nhưng có vài mụn đầu đen ở cằm."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_SingleClauseNegationDropped(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	got := alignOnboardingSummaryWithIssues("Da không có mụn.", issues, "vi", true, nil)
	if got == "Da không có mụn." {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_ZeroTilesNoAffirmativeIssueKept(t *testing.T) {
	t.Parallel()
	summary := "Da bạn đều màu, không bóng dầu."
	got := alignOnboardingSummaryWithIssues(summary, nil, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestOnboardingZonesPlainPhrase_TZoneDropsForeheadNoseChin(t *testing.T) {
	t.Parallel()
	got := onboardingZonesPlainPhrase([]string{"t_zone", "forehead"}, "vi")
	if got != "vùng chữ T" {
		t.Fatalf("got %q", got)
	}
	got2 := onboardingZonesPlainPhrase([]string{"t_zone", "forehead", "cheeks"}, "vi")
	if got2 != "vùng chữ T và hai má" {
		t.Fatalf("got %q", got2)
	}
}

func TestAlignSummary_KhongMinTexturePhraseKept(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "texture", Level: "mild", Why: "x"}}
	summary := "Da vùng má hơi không mịn, có vài nốt sần nhỏ."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_KhongMinDeuWithAcneAndTextureKept(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild", Why: "x"},
		{ID: "texture", Level: "mild", Why: "y"},
	}
	summary := "Có vài nốt mụn ở cằm, bề mặt da không mịn đều."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_UnrelatedNegationKept(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	summary := "Bạn không cần lo lắng. Má có mụn viêm nhẹ."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}
