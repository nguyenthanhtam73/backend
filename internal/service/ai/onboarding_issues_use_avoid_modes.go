package ai

import (
	"strings"

	"github.com/dadiary/backend/internal/dto"
)

var onboardingSensitiveAcneUseVI = []string{
	"Gel azelaic acid nhẹ (giảm mụn và đỏ)",
	"Sữa rửa mặt dịu nhẹ không hương liệu",
	"Kem dưỡng có ceramide",
}
var onboardingSensitiveAcneUseEN = []string{
	"Gentle azelaic acid gel (calms spots and redness)",
	"Fragrance-free gentle cleanser",
	"Moisturizer with ceramides",
}

func onboardingUseAvoidPolishParamsFromIssues(issues []dto.OnboardingSkinIssue, locale string) onboardingUseAvoidPolishParams {
	p := onboardingUseAvoidPolishParams{Locale: locale}
	for _, iss := range issues {
		if iss.ID == "redness" {
			p.RednessPresent = true
			break
		}
	}
	return p
}

func onboardingIssueListItemIsAzelaic(item string) bool {
	return strings.Contains(onboardingIssueListMatchKey(item), "azelaic")
}

func onboardingIssueListItemIsAcneTreatment(item string) bool {
	key := onboardingIssueListMatchKey(item)
	return strings.Contains(key, "bha") || strings.Contains(key, "benzoyl") ||
		strings.Contains(key, "azelaic") || strings.Contains(key, "salicylic")
}

func onboardingIssueListHasAcneTreatment(items []string) bool {
	for _, item := range items {
		if onboardingIssueListItemIsAcneTreatment(item) {
			return true
		}
	}
	return false
}

func onboardingIssueListItemBlockedFullSensitive(item string) bool {
	if onboardingIssueListItemIsAzelaic(item) {
		return false
	}
	key := onboardingIssueListMatchKey(item)
	return strings.Contains(key, "bha") || strings.Contains(key, "aha") ||
		strings.Contains(key, "retinol") || strings.Contains(key, "benzoyl") ||
		strings.Contains(key, "salicylic") || strings.Contains(key, "glycolic") ||
		strings.Contains(key, "lactic acid")
}

func onboardingIssueListItemBlockedRednessLight(item, issueID string) bool {
	if issueID == "acne" {
		return false
	}
	if onboardingIssueListItemIsRetinol(item) {
		return true
	}
	key := onboardingIssueListMatchKey(item)
	return strings.Contains(key, "aha") || strings.Contains(key, "glycolic") ||
		strings.Contains(key, "lactic acid")
}

func onboardingIssueListItemUseBlocked(item, issueID string, p onboardingUseAvoidPolishParams) bool {
	if p.SensitiveSkin {
		return onboardingIssueListItemBlockedFullSensitive(item)
	}
	if p.RednessPresent {
		return onboardingIssueListItemBlockedRednessLight(item, issueID)
	}
	return false
}

func onboardingSensitiveReplacementForIssue(issueID, locale string, already []string) string {
	if issueID == "acne" {
		pool := onboardingSensitiveAcneUseVI
		if stringsEqualFoldLocale(locale, "en") {
			pool = onboardingSensitiveAcneUseEN
		}
		for _, g := range pool {
			if !itemSeenOrDuplicate(g, already) {
				return g
			}
		}
	}
	return onboardingSensitiveReplacementUse(locale, already)
}
