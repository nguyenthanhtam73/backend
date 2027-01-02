package ai

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/dto"
	"golang.org/x/text/unicode/norm"
)

var (
	onboardingSkinTypeVIOilyLean   = regexp.MustCompile(`(?i)da\s+hỗn\s+hợp\s+thiên\s+dầu`)
	onboardingSkinTypeVIDryLean    = regexp.MustCompile(`(?i)da\s+hỗn\s+hợp\s+thiên\s+khô`)
	onboardingSkinTypeVIOverallOil = regexp.MustCompile(`(?i)(là|thuộc|loại)(\s+)da(\s+)dầu\b`)
	onboardingSkinTypeENOverallOil = regexp.MustCompile(`(?i)\b(you have|your skin type is)(\s+)oily(\s+skin)\b`)
	onboardingSkinTypeENOilyLean1  = regexp.MustCompile(`(?i)\boily-leaning\s+combination\s+skin\b`)
	onboardingSkinTypeENOilyLean2  = regexp.MustCompile(`(?i)\bcombination\s+skin\s+leaning\s+oily\b`)
	onboardingSkinTypeENDryLean1   = regexp.MustCompile(`(?i)\bdry-leaning\s+combination\s+skin\b`)
	onboardingSkinTypeENDryLean2   = regexp.MustCompile(`(?i)\bcombination\s+skin\s+leaning\s+dry\b`)
)

func polishOnboardingIssuesUseAvoidLists(issues *[]dto.OnboardingSkinIssue, locale string) {
	if issues == nil || len(*issues) == 0 {
		return
	}
	for i := range *issues {
		(*issues)[i].Use = stripBannedOnboardingIssueItems((*issues)[i].Use, locale)
		(*issues)[i].Avoid = stripBannedOnboardingIssueItems((*issues)[i].Avoid, locale)
	}
	dedupeOnboardingIssueListItemsAcrossTiles(*issues, locale)
	for i := range *issues {
		(*issues)[i].Use = normalizeOnboardingIssueListItemCasing((*issues)[i].Use)
		(*issues)[i].Avoid = normalizeOnboardingIssueListItemCasing((*issues)[i].Avoid)
	}
}

func normalizeOnboardingIssueListItemCasing(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, capitalizeOnboardingIssueListItem(item))
	}
	return out
}

func capitalizeOnboardingIssueListItem(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	r, sz := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	if unicode.IsUpper(r) {
		return s
	}
	return string(unicode.ToUpper(r)) + s[sz:]
}

func stripBannedOnboardingIssueItems(items []string, locale string) []string {
	if len(items) == 0 {
		return items
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || onboardingIssueListItemIsBanned(item, locale) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func topUpOnboardingIssueList(issueID string, items []string, isUse bool, locale string, seen []string) []string {
	items = append([]string(nil), items...)
	for len(items) < maxOnboardingIssueListItems {
		added := false
		for _, cand := range onboardingIssueUseAvoidCandidates(issueID, isUse, locale) {
			cand = scrubOnboardingListItemText(cand, locale)
			if cand == "" || onboardingIssueListItemIsBanned(cand, locale) {
				continue
			}
			if itemSeenOrDuplicate(cand, append(seen, items...)) {
				continue
			}
			items = append(items, cand)
			added = true
			if len(items) >= maxOnboardingIssueListItems {
				break
			}
		}
		if !added {
			break
		}
	}
	if len(items) > maxOnboardingIssueListItems {
		items = items[:maxOnboardingIssueListItems]
	}
	return items
}

func itemSeenOrDuplicate(item string, seen []string) bool {
	for _, prev := range seen {
		if onboardingIssueListItemsSemanticallyDuplicate(item, prev) {
			return true
		}
	}
	return false
}

func onboardingIssueUseAvoidCandidates(issueID string, isUse bool, locale string) []string {
	row, ok := onboardingAutofillCopyTable()[issueID]
	if !ok {
		return nil
	}
	if stringsEqualFoldLocale(locale, "en") {
		if isUse {
			return append([]string(nil), row.useEN...)
		}
		return append([]string(nil), row.avoidEN...)
	}
	if isUse {
		return append([]string(nil), row.useVI...)
	}
	return append([]string(nil), row.avoidVI...)
}

func onboardingIssueListMatchKey(s string) string {
	s = norm.NFC.String(strings.TrimSpace(s))
	s = strings.TrimRight(s, ".,;:!?…")
	return foldMatch(s)
}

func normalizeOnboardingIssueListItemNFC(s string) string {
	return onboardingIssueListMatchKey(s)
}

func onboardingIssueListItemIsBanned(s, locale string) bool {
	key := onboardingIssueListMatchKey(s)
	for _, b := range onboardingBannedIssueListKeys(locale) {
		if key == b {
			return true
		}
	}
	return false
}

func onboardingBannedIssueListKeys(locale string) []string {
	if stringsEqualFoldLocale(locale, "en") {
		return []string{
			foldMatch("irritating products"),
			foldMatch("moisturizer"),
			foldMatch("soothing products"),
			foldMatch("oily products"),
		}
	}
	return []string{
		"san pham gay kich ung",
		"kem duong am",
		"san pham lam diu da",
		"san pham dau",
		"san pham chua dau",
		"san pham co dau",
	}
}

func onboardingIssueListItemDedupeKey(s string) string {
	n := onboardingIssueListMatchKey(s)
	if n == "" {
		return ""
	}
	if strings.Contains(n, "kem chong nang") {
		return "kem_chong_nang"
	}
	if strings.Contains(n, "san pham") && strings.Contains(n, "con") {
		return "san_pham_con"
	}
	if strings.Contains(n, "alcohol") && strings.Contains(n, "product") {
		return "alcohol_products"
	}
	if strings.Contains(n, "gel") && strings.Contains(n, "rua") {
		return "gel_cleanser"
	}
	return n
}

func scrubOnboardingCoachingNotesSkinType(notes, skinType, locale string) string {
	notes = strings.TrimSpace(notes)
	if notes == "" {
		return notes
	}
	st := normLower(skinType)
	if stringsEqualFoldLocale(locale, "en") {
		switch st {
		case "oily":
			notes = onboardingSkinTypeENOilyLean1.ReplaceAllString(notes, "oily skin")
			notes = onboardingSkinTypeENOilyLean2.ReplaceAllString(notes, "oily skin")
			notes = replaceOnboardingPhraseCasePreserving(notes, "combination skin", "oily skin")
		case "dry":
			notes = onboardingSkinTypeENDryLean1.ReplaceAllString(notes, "dry skin")
			notes = onboardingSkinTypeENDryLean2.ReplaceAllString(notes, "dry skin")
			notes = replaceOnboardingPhraseCasePreserving(notes, "combination skin", "dry skin")
		case "combo", "combination":
			notes = onboardingSkinTypeENOverallOil.ReplaceAllStringFunc(notes, func(m string) string {
				sub := onboardingSkinTypeENOverallOil.FindStringSubmatch(m)
				if len(sub) < 4 {
					return m
				}
				return sub[1] + sub[2] + "combination" + sub[3]
			})
		}
		return notes
	}
	switch st {
	case "oily":
		notes = onboardingSkinTypeVIOilyLean.ReplaceAllString(notes, "da dầu")
		notes = replaceOnboardingPhraseCasePreserving(notes, "da hỗn hợp", "da dầu")
	case "dry":
		notes = onboardingSkinTypeVIDryLean.ReplaceAllString(notes, "da khô")
		notes = replaceOnboardingPhraseCasePreserving(notes, "da hỗn hợp", "da khô")
	case "combo", "combination":
		notes = onboardingSkinTypeVIOverallOil.ReplaceAllStringFunc(notes, func(m string) string {
			sub := onboardingSkinTypeVIOverallOil.FindStringSubmatch(m)
			if len(sub) < 4 {
				return m
			}
			return sub[1] + sub[2] + "da" + sub[3] + "hỗn hợp"
		})
	}
	return notes
}

func replaceOnboardingPhraseCasePreserving(s, old, new string) string {
	lower := strings.ToLower(s)
	oldLow := strings.ToLower(old)
	var b strings.Builder
	for i := 0; i < len(s); {
		idx := strings.Index(lower[i:], oldLow)
		if idx < 0 {
			b.WriteString(s[i:])
			break
		}
		idx += i
		if !onboardingPhraseReplaceBoundary(s, idx, idx+len(oldLow)) {
			b.WriteString(s[i : idx+1])
			_, sz := utf8.DecodeRuneInString(s[idx:])
			i = idx + sz
			continue
		}
		b.WriteString(s[i:idx])
		rep := new
		if unicode.IsUpper(rune(s[idx])) {
			rep = capitalizeFirstRune(new)
		}
		b.WriteString(rep)
		i = idx + len(oldLow)
	}
	return b.String()
}

func onboardingPhraseReplaceBoundary(s string, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(s[:start])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	if end < len(s) {
		r, _ := utf8.DecodeRuneInString(s[end:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func onboardingCoachFinalSkinTypeRule(skinType, locale string) string {
	label := friendlySkinType(skinType, locale)
	st := normLower(skinType)
	if stringsEqualFoldLocale(locale, "en") {
		switch st {
		case "oily":
			return "**Final skin type (server):** " + label + ". Paragraph 2 must NOT call it combination skin."
		case "combo", "combination":
			return "**Final skin type (server):** " + label + ". Paragraph 2 must NOT use oily skin as the overall type."
		case "dry":
			return "**Final skin type (server):** " + label + "."
		default:
			return "**Final skin type (server):** " + label + "."
		}
	}
	switch st {
	case "oily":
		return "**Loại da chốt (server):** " + label + ". Đoạn 2 **CẤM** gọi là da hỗn hợp."
	case "combo", "combination":
		return "**Loại da chốt (server):** " + label + ". Đoạn 2 **CẤM** gọi da dầu là loại da tổng thể."
	case "dry":
		return "**Loại da chốt (server):** " + label + "."
	default:
		return "**Loại da chốt (server):** " + label + "."
	}
}
