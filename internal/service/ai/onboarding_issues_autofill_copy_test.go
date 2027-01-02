package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

var viCopyAllowedIngredientWords = []string{
	"vitamin c", "niacinamide", "bha", "retinol", "gel", "ceramide",
}

var viCopyDisallowedEnglishWords = []string{
	"grain", "scrub", "routine", "beta", "salicylic", "ceramide", "peptide",
	"foundation", "foam", "toner", "serum",
}

func TestAutofillCopyTable_CompleteRows(t *testing.T) {
	t.Parallel()
	table := onboardingAutofillCopyTable()
	for _, id := range onboardingAutofillCopyIDs {
		row, ok := table[id]
		if !ok {
			t.Fatalf("missing id %q", id)
		}
		if strings.TrimSpace(row.whyVI) == "" || strings.TrimSpace(row.whyEN) == "" {
			t.Fatalf("id %q missing why", id)
		}
		if len(row.useVI) < minOnboardingIssueListTableCandidates || len(row.avoidVI) < minOnboardingIssueListTableCandidates ||
			len(row.useEN) < minOnboardingIssueListTableCandidates || len(row.avoidEN) < minOnboardingIssueListTableCandidates {
			t.Fatalf("id %q use/avoid counts: vi use=%d avoid=%d en use=%d avoid=%d",
				id, len(row.useVI), len(row.avoidVI), len(row.useEN), len(row.avoidEN))
		}
	}
}

func TestAutofillCopyTable_VIQualityScan(t *testing.T) {
	t.Parallel()
	bannedPhrase := []string{
		"hàng rào", "kỵ nhau", "routine", "Beta", "sản phẩm gây kích ứng",
		"kem dưỡng ẩm", "sản phẩm làm dịu da", "sản phẩm dầu", "grain", "scrub",
	}
	table := onboardingAutofillCopyTable()
	for _, id := range onboardingAutofillCopyIDs {
		row := table[id]
		all := []string{row.whyVI}
		all = append(all, row.useVI...)
		all = append(all, row.avoidVI...)
		for _, s := range all {
			if strings.Contains(s, "/") || strings.Contains(s, "«") || strings.Contains(s, "»") {
				t.Fatalf("id %q vi string must not contain / or «»: %q", id, s)
			}
			low := strings.ToLower(s)
			for _, b := range bannedPhrase {
				if strings.Contains(low, b) {
					t.Fatalf("id %q banned phrase %q in %q", id, b, s)
				}
			}
			for _, allowed := range viCopyAllowedIngredientWords {
				low = strings.ReplaceAll(low, allowed, "")
			}
			for _, w := range viCopyDisallowedEnglishWords {
				if viCopyContainsEnglishWord(low, w) {
					t.Fatalf("id %q disallowed English %q in %q", id, w, s)
				}
			}
		}
	}
}

func viCopyContainsEnglishWord(text, word string) bool {
	if word == "" {
		return false
	}
	text = " " + strings.ToLower(text) + " "
	word = strings.ToLower(word)
	return strings.Contains(text, " "+word+" ")
}

func TestAutofill_SignalInsertOrderDeterministic(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{OverallSkinType: "normal", AcneStatus: "few_whiteheads"}
	for i := 0; i < 100; i++ {
		_ = i
		got, _, _ := autofillOnboardingIssues(autofillOnboardingIssuesParams{
			RawConcernTypes: []string{"comedones", "redness_irritation"},
			Locale:          "vi",
			Obs:             obs,
		})
		if len(got) != 1 || got[0].ID != "acne" {
			t.Fatalf("comedones+redness: %+v", got)
		}
	}
	for i := 0; i < 100; i++ {
		_ = i
		got, _, _ := autofillOnboardingIssues(autofillOnboardingIssuesParams{
			RawConcernTypes: []string{"pih", "uneven_tone"},
			Locale:          "vi",
			Obs:             obs,
		})
		if len(got) != 1 || got[0].ID != "dark_spots" {
			t.Fatalf("pih+uneven_tone: %+v", got)
		}
	}
}
