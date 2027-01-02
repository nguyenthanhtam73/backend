package ai

import (
	"strings"
	"unicode/utf8"
)

var onboardingSensitiveGentleUseVI = []string{
	"Kem dưỡng có ceramide",
	"Sữa rửa mặt dịu nhẹ không hương liệu",
	"Kem chống nắng khoáng cho da nhạy cảm",
	"Tinh chất B5 panthenol làm dịu",
	"Gel rau má làm dịu da",
}
var onboardingSensitiveGentleUseEN = []string{
	"Moisturizer with ceramides",
	"Fragrance-free gentle cleanser",
	"Mineral sunscreen for sensitive skin",
	"Panthenol B5 soothing serum",
	"Centella soothing gel",
}

func applyOnboardingUseListSafety(items []string, p onboardingUseAvoidPolishParams) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if p.SensitiveSkin && onboardingIssueListItemIsStrongActive(item, p.Locale) {
			if repl := onboardingSensitiveReplacementUse(p.Locale, out); repl != "" {
				item = repl
			} else {
				continue
			}
		}
		out = append(out, item)
	}
	if !p.SensitiveSkin {
		for i := range out {
			out[i] = onboardingEnsureRetinolPregnancyNote(out[i], p.Locale)
		}
	}
	return out
}

func onboardingIssueListHasExfoliantAcid(items []string) bool {
	for _, item := range items {
		key := onboardingIssueListMatchKey(item)
		if strings.Contains(key, "bha") || strings.Contains(key, "aha") ||
			strings.Contains(key, "salicylic") || strings.Contains(key, "glycolic") ||
			strings.Contains(key, "lactic acid") {
			return true
		}
	}
	return false
}

func onboardingIssueListItemIsExfoliantAcid(item string) bool {
	key := onboardingIssueListMatchKey(item)
	return strings.Contains(key, "bha") || strings.Contains(key, "aha") ||
		strings.Contains(key, "salicylic") || strings.Contains(key, "glycolic") ||
		strings.Contains(key, "lactic acid")
}

func onboardingIssueListItemIsStrongActive(item, locale string) bool {
	key := onboardingIssueListMatchKey(item)
	if strings.Contains(key, "bha") || strings.Contains(key, "aha") ||
		strings.Contains(key, "retinol") || strings.Contains(key, "benzoyl") ||
		strings.Contains(key, "salicylic") || strings.Contains(key, "glycolic") ||
		strings.Contains(key, "lactic acid") {
		return true
	}
	return false
}

func onboardingSensitiveGentleCandidates(locale string) []string {
	if stringsEqualFoldLocale(locale, "en") {
		return append([]string(nil), onboardingSensitiveGentleUseEN...)
	}
	return append([]string(nil), onboardingSensitiveGentleUseVI...)
}

func onboardingSensitiveReplacementUse(locale string, already []string) string {
	pool := onboardingSensitiveGentleUseVI
	if stringsEqualFoldLocale(locale, "en") {
		pool = onboardingSensitiveGentleUseEN
	}
	for _, g := range pool {
		if !itemSeenOrDuplicate(g, already) {
			return g
		}
	}
	if len(pool) > 0 {
		return pool[0]
	}
	return ""
}

func onboardingListItemHasRetinolPregnancyCaveat(item string) bool {
	low := strings.ToLower(item)
	return strings.Contains(low, "mang thai") || strings.Contains(low, "pregnan") ||
		strings.Contains(low, "not in pregnancy")
}

func onboardingListItemHasRetinolCaveat(item string) bool {
	return onboardingListItemHasRetinolPregnancyCaveat(item)
}

func onboardingListItemHasRetinolSchedule(item string) bool {
	low := strings.ToLower(item)
	return strings.Contains(low, "2-3") || strings.Contains(low, "2–3") ||
		strings.Contains(low, "tối/tuần") || strings.Contains(low, "tối mỗi tuần") ||
		strings.Contains(low, "mỗi tuần") || strings.Contains(low, "nights/week") ||
		strings.Contains(low, "nights per week") || strings.Contains(low, "nights")
}

func onboardingRetinolCaveatSuffix(locale string) string {
	if stringsEqualFoldLocale(locale, "en") {
		return " (2–3 nights/week, not in pregnancy)"
	}
	return " (2–3 tối mỗi tuần, không dùng khi mang thai)"
}

func onboardingRetinolPregnancyOnlySuffix(locale string) string {
	if stringsEqualFoldLocale(locale, "en") {
		return " (not in pregnancy)"
	}
	return " (không dùng khi mang thai)"
}

func onboardingEnsureRetinolPregnancyNote(item, locale string) string {
	key := onboardingIssueListMatchKey(item)
	if !strings.Contains(key, "retinol") {
		return item
	}
	if onboardingListItemHasRetinolPregnancyCaveat(item) {
		return item
	}
	caveat := onboardingRetinolCaveatSuffix(locale)
	if onboardingListItemHasRetinolSchedule(item) {
		caveat = onboardingRetinolPregnancyOnlySuffix(locale)
	}
	head := strings.TrimSpace(strings.TrimRight(item, "."))
	maxHead := maxOnboardingIssueItemRunes - utf8.RuneCountInString(caveat)
	if maxHead < 8 {
		maxHead = 8
	}
	if utf8.RuneCountInString(head) > maxHead {
		head = trimRunes(head, maxHead)
		head = strings.TrimRight(strings.TrimSpace(head), ",;:")
	}
	out := head + caveat
	return onboardingClampOnboardingListItemLength(out)
}

func onboardingClampOnboardingListItemLength(item string) string {
	if onboardingListItemHasRetinolCaveat(item) {
		return item
	}
	if utf8.RuneCountInString(item) <= maxOnboardingIssueItemRunes {
		return item
	}
	return trimRunes(item, maxOnboardingIssueItemRunes)
}

func onboardingIssueListItemIsRetinol(item string) bool {
	return strings.Contains(onboardingIssueListMatchKey(item), "retinol")
}

func onboardingIssueListHasRetinol(items []string) bool {
	for _, item := range items {
		if onboardingIssueListItemIsRetinol(item) {
			return true
		}
	}
	return false
}

func onboardingEnsureSingleRetinol(items []string) []string {
	found := false
	out := make([]string, 0, len(items))
	for _, item := range items {
		if onboardingIssueListItemIsRetinol(item) {
			if found {
				continue
			}
			found = true
		}
		out = append(out, item)
	}
	return out
}

func onboardingEnsureSingleExfoliantAcid(items []string, locale string) []string {
	var bhaIdx, ahaIdx = -1, -1
	for i, item := range items {
		key := onboardingIssueListMatchKey(item)
		if strings.Contains(key, "bha") || strings.Contains(key, "salicylic") {
			bhaIdx = i
		}
		if strings.Contains(key, "aha") || strings.Contains(key, "glycolic") || strings.Contains(key, "lactic acid") {
			ahaIdx = i
		}
	}
	if bhaIdx >= 0 && ahaIdx >= 0 {
		out := append([]string(nil), items[:ahaIdx]...)
		out = append(out, items[ahaIdx+1:]...)
		return out
	}
	return items
}
