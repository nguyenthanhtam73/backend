package ai

import (
	"strings"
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

func onboardingEnsureRetinolPregnancyNote(item, locale string) string {
	key := onboardingIssueListMatchKey(item)
	if !strings.Contains(key, "retinol") {
		return item
	}
	if stringsEqualFoldLocale(locale, "en") {
		if strings.Contains(strings.ToLower(item), "pregnancy") {
			return item
		}
		return strings.TrimRight(item, ".") + " (start 2–3 nights/week, avoid during pregnancy)"
	}
	if strings.Contains(strings.ToLower(item), "mang thai") {
		return item
	}
	return strings.TrimRight(item, ".") + " (bắt đầu 2–3 tối/tuần, không dùng khi mang thai)"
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
