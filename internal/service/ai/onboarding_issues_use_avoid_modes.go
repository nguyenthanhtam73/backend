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

func onboardingUseAvoidPolishParamsFromIssues(issues []dto.OnboardingSkinIssue, locale string, answers OnboardingCoachUserAnswers) onboardingUseAvoidPolishParams {
	out := &dto.OnboardingSkinAnalyzeResponse{Issues: issues}
	return onboardingUseAvoidPolishParamsFromResponse(out, locale, answers)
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
	if p.RednessLight {
		if issueID == "acne" && onboardingIssueListItemIsAzelaic(item) {
			return false
		}
		return onboardingIssueListItemBlockedFullSensitive(item)
	}
	return false
}

func onboardingAcnePreferredTreatmentProduct(locale string, sensitive bool) string {
	if sensitive {
		if stringsEqualFoldLocale(locale, "en") {
			return "Gentle azelaic acid gel (calms spots and redness)"
		}
		return "Gel azelaic acid nhẹ (giảm mụn và đỏ)"
	}
	if stringsEqualFoldLocale(locale, "en") {
		return "BHA gel cleanser (helps clear pores)"
	}
	return "Gel rửa mặt có BHA (giúp thông thoáng lỗ chân lông)"
}

func onboardingIssueListItemIsBenzoyl(item string) bool {
	return strings.Contains(onboardingIssueListMatchKey(item), "benzoyl")
}

func onboardingAcnePreferredMoisturizer(locale string) string {
	if stringsEqualFoldLocale(locale, "en") {
		return "Oil-free non-comedogenic moisturizer"
	}
	return "Kem dưỡng không dầu, không gây bít tắc"
}

func onboardingIssueListItemIsCleanser(item string) bool {
	return onboardingIssueListItemLooksLikeCleanser(onboardingIssueListMatchKey(item))
}

func onboardingAcneListAlreadyHasCleanser(items []string) bool {
	for _, it := range items {
		if onboardingIssueListItemIsCleanser(it) {
			return true
		}
	}
	return false
}

func onboardingAcneUseTopUpCandidateOrder(items []string, locale string, p onboardingUseAvoidPolishParams) []string {
	hasTreatment := onboardingIssueListHasAcneTreatment(items)
	var ordered []string
	if !hasTreatment {
		treat := onboardingAcnePreferredTreatmentProduct(locale, p.SensitiveSkin)
		ordered = append(ordered, treat)
		if onboardingIssueListItemIsCleanser(treat) {
			ordered = append(ordered, onboardingAcnePreferredMoisturizer(locale))
		}
	}
	for _, cand := range onboardingIssueUseAvoidCandidates("acne", true, locale) {
		key := onboardingIssueListMatchKey(cand)
		if strings.Contains(key, "duong") || strings.Contains(key, "moisturizer") || strings.Contains(key, "ceramide") {
			ordered = append(ordered, cand)
		}
	}
	for _, cand := range onboardingIssueUseAvoidCandidates("acne", true, locale) {
		if !onboardingIssueListItemIsAcneTreatment(cand) {
			continue
		}
		if onboardingIssueListItemsSemanticallyDuplicate(cand, onboardingAcnePreferredTreatmentProduct(locale, p.SensitiveSkin)) {
			continue
		}
		ordered = append(ordered, cand)
	}
	return ordered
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
