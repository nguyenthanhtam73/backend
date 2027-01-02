package ai

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/dto"
	"golang.org/x/text/unicode/norm"
)

const minOnboardingIssueListTableCandidates = 4

type onboardingUseAvoidPolishParams struct {
	Locale        string
	SkinType      string
	SensitiveSkin bool
}

func onboardingUseAvoidPolishParamsFromIssues(issues []dto.OnboardingSkinIssue, locale string) onboardingUseAvoidPolishParams {
	p := onboardingUseAvoidPolishParams{Locale: locale}
	for _, iss := range issues {
		if iss.ID == "redness" {
			p.SensitiveSkin = true
			break
		}
	}
	return p
}

func onboardingUseAvoidPolishParamsFromResponse(out *dto.OnboardingSkinAnalyzeResponse, locale string) onboardingUseAvoidPolishParams {
	p := onboardingUseAvoidPolishParams{Locale: locale}
	if out == nil {
		return p
	}
	p.SkinType = out.SkinTypeGuess
	if normLower(out.SkinTypeGuess) == "sensitive" {
		p.SensitiveSkin = true
	}
	for _, iss := range out.Issues {
		if iss.ID == "redness" {
			p.SensitiveSkin = true
			break
		}
	}
	return p
}

func polishOnboardingIssuesUseAvoidLists(issues *[]dto.OnboardingSkinIssue, p onboardingUseAvoidPolishParams) {
	if issues == nil || len(*issues) == 0 {
		return
	}
	locale := p.Locale
	for i := range *issues {
		(*issues)[i].Use = stripBannedOnboardingIssueItems((*issues)[i].Use, locale)
		(*issues)[i].Avoid = stripBannedOnboardingIssueItems((*issues)[i].Avoid, locale)
	}
	for i := range *issues {
		(*issues)[i].Use = applyOnboardingUseListSafety((*issues)[i].Use, p)
	}
	dedupeOnboardingIssueListItemsAcrossTiles(*issues, locale)
	for i := range *issues {
		(*issues)[i].Use = normalizeOnboardingIssueListItemCasing((*issues)[i].Use)
		(*issues)[i].Avoid = normalizeOnboardingIssueListItemCasing((*issues)[i].Avoid)
		(*issues)[i].Use = ensureOnboardingIssueUseListCount((*issues)[i].ID, (*issues)[i].Use, p)
		(*issues)[i].Avoid = ensureOnboardingIssueListCount((*issues)[i].ID, (*issues)[i].Avoid, false, p)
	}
}

func ensureOnboardingIssueUseListCount(issueID string, items []string, p onboardingUseAvoidPolishParams) []string {
	items = ensureOnboardingIssueListCount(issueID, items, true, p)
	items = onboardingEnsureSingleExfoliantAcid(items, p.Locale)
	if len(items) > maxOnboardingIssueListItems {
		items = items[:maxOnboardingIssueListItems]
	}
	for len(items) < minOnboardingIssueListItems {
		prev := len(items)
		items = topUpOnboardingIssueListFiltered(issueID, items, nil, true, p, nil)
		items = onboardingEnsureSingleExfoliantAcid(items, p.Locale)
		if len(items) == prev {
			break
		}
	}
	if len(items) > maxOnboardingIssueListItems {
		items = items[:maxOnboardingIssueListItems]
	}
	return items
}

func ensureOnboardingIssueListCount(issueID string, items []string, isUse bool, p onboardingUseAvoidPolishParams) []string {
	if len(items) > maxOnboardingIssueListItems {
		items = items[:maxOnboardingIssueListItems]
	}
	for len(items) < minOnboardingIssueListItems {
		prev := len(items)
		items = topUpOnboardingIssueListFiltered(issueID, items, nil, isUse, p, nil)
		if len(items) == prev {
			break
		}
	}
	if len(items) > maxOnboardingIssueListItems {
		items = items[:maxOnboardingIssueListItems]
	}
	return items
}

func topUpOnboardingIssueListFiltered(issueID string, items, removed []string, isUse bool, p onboardingUseAvoidPolishParams, seen []string) []string {
	return topUpOnboardingIssueListWithRemoved(issueID, items, removed, isUse, p.Locale, seen, p.SensitiveSkin && isUse)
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
	return topUpOnboardingIssueListWithRemoved(issueID, items, nil, isUse, locale, seen, false)
}

func topUpOnboardingIssueListWithRemoved(issueID string, items, removed []string, isUse bool, locale string, seen []string, sensitiveUseOnly bool) []string {
	items = append([]string(nil), items...)
	for len(items) < maxOnboardingIssueListItems {
		added := false
		for _, cand := range onboardingIssueUseAvoidCandidates(issueID, isUse, locale) {
			cand = scrubOnboardingListItemText(cand, locale)
			if cand == "" || onboardingIssueListItemIsBanned(cand, locale) {
				continue
			}
			if sensitiveUseOnly && onboardingIssueListItemIsStrongActive(cand, locale) {
				continue
			}
			if isUse && onboardingIssueListHasExfoliantAcid(items) && onboardingIssueListItemIsExfoliantAcid(cand) {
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
		if sensitiveUseOnly && isUse && len(items) < maxOnboardingIssueListItems {
			for _, cand := range onboardingSensitiveGentleCandidates(locale) {
				if itemSeenOrDuplicate(cand, append(seen, items...)) {
					continue
				}
				items = append(items, cand)
				added = true
				if len(items) >= maxOnboardingIssueListItems {
					break
				}
			}
		}
		if added {
			continue
		}
		for len(removed) > 0 && len(items) < maxOnboardingIssueListItems {
			cand := removed[0]
			removed = removed[1:]
			if itemInList(cand, items) {
				continue
			}
			items = append(items, cand)
			added = true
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

func itemInList(item string, list []string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(item)) {
			return true
		}
	}
	return false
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
	if onboardingIssueListMatchKeyIsAlcohol(n) {
		return "alcohol_ref"
	}
	if onboardingIssueListItemLooksLikeCleanser(n) && strings.Contains(n, "gel") {
		return "gel_cleanser"
	}
	return n
}

func onboardingIssueListMatchKeyIsAlcohol(n string) bool {
	if n == "co con" || n == "chua con" || strings.Contains(n, "con manh") {
		return true
	}
	if strings.Contains(n, "alcohol") {
		if strings.Contains(n, "free") || strings.Contains(n, "without") {
			return false
		}
		return strings.Contains(n, "product") || strings.Contains(n, "toner") ||
			strings.Contains(n, "with alcohol") || strings.Contains(n, "strong alcohol") || n == "alcohol"
	}
	return strings.Contains(n, "san pham") && strings.Contains(n, "con")
}

func onboardingIssueListItemLooksLikeCleanser(n string) bool {
	return strings.Contains(n, "rua mat") || strings.Contains(n, "sua rua") ||
		strings.Contains(n, "cleanser") || strings.Contains(n, "face wash") ||
		strings.Contains(n, "rửa mặt")
}

func onboardingIssueListItemsSemanticallyDuplicate(a, b string) bool {
	ka := onboardingIssueListItemDedupeKey(a)
	kb := onboardingIssueListItemDedupeKey(b)
	if ka != "" && kb != "" && ka == kb {
		if ka == "gel_cleanser" {
			na := onboardingIssueListMatchKey(a)
			nb := onboardingIssueListMatchKey(b)
			return onboardingIssueListItemLooksLikeCleanser(na) && onboardingIssueListItemLooksLikeCleanser(nb)
		}
		return true
	}
	na := normalizeOnboardingIssueListItemNFC(a)
	nb := normalizeOnboardingIssueListItemNFC(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	return strings.HasPrefix(nb, na) || strings.HasPrefix(na, nb)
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
