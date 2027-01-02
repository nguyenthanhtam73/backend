package ai

import (
	"strings"

	"github.com/dadiary/backend/internal/dto"
)

type onboardingProductGuidanceOpts struct {
	GentleSkin bool
	HasAcne    bool
}

func onboardingProductGuidanceOptsFrom(out *dto.OnboardingSkinAnalyzeResponse, answers OnboardingCoachUserAnswers) onboardingProductGuidanceOpts {
	if out == nil {
		return onboardingProductGuidanceOpts{}
	}
	sensitive, rednessLight := onboardingSensitiveSkinSignal(out, answers)
	if !sensitive && !rednessLight {
		return onboardingProductGuidanceOpts{}
	}
	return onboardingProductGuidanceOpts{
		GentleSkin: true,
		HasAcne:    onboardingIssuesHasAcne(out.Issues),
	}
}

func applyOnboardingGentleProductGuidance(
	out *dto.OnboardingSkinAnalyzeResponse,
	locale string,
	answers OnboardingCoachUserAnswers,
) {
	if out == nil || len(out.ProductGuidance) == 0 {
		return
	}
	opts := onboardingProductGuidanceOptsFrom(out, answers)
	if !opts.GentleSkin {
		return
	}
	out.ProductGuidance, out.ProductSuggestions = polishOnboardingGentleProductGuidance(
		out.ProductGuidance,
		out.ProductSuggestions,
		out.Phase,
		out.SkinTypeGuess,
		out.Concerns,
		out.ConcernTypes,
		locale,
		opts,
	)
}

func polishOnboardingGentleProductGuidance(
	items []dto.ProductGuidanceItem,
	suggestions []dto.ProductSuggestion,
	phase, skinType string,
	concerns, concernTypes []string,
	locale string,
	opts onboardingProductGuidanceOpts,
) ([]dto.ProductGuidanceItem, []dto.ProductSuggestion) {
	if len(items) == 0 || !opts.GentleSkin {
		return items, suggestions
	}
	rows, _ := loadAffiliateCatalog()
	byID := map[string]affiliateCatalogEntry{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	usedIDs := map[string]struct{}{}
	en := strings.EqualFold(locale, "en")

	for i := range items {
		id := strings.TrimSpace(items[i].AffiliateProductID)
		if id != "" {
			entry, ok := byID[id]
			if !ok || !catalogEntryAllowedForGentleGuidanceStep(entry, items[i].Step, opts.HasAcne) {
				clearOnboardingProductGuidanceAffiliateFields(&items[i])
			} else {
				usedIDs[id] = struct{}{}
			}
		}
		if items[i].Step == "treat" {
			if strings.TrimSpace(items[i].AffiliateProductID) == "" {
				if entry, ok := matchGentleTreatGuidanceCatalog(rows, phase, skinType, concerns, concernTypes, usedIDs, opts.HasAcne); ok {
					attachCatalogEntryToGuidanceItem(&items[i], entry, concerns, concernTypes, locale)
					usedIDs[entry.ID] = struct{}{}
				}
			}
			applyGentleTreatGuidanceCopy(&items[i], en, opts.HasAcne)
		} else {
			items[i].Caution = appendOnboardingGentleSkinCaution(items[i].Caution, opts.HasAcne, en)
		}
	}

	suggestions = rebuildOnboardingProductSuggestionsFromGuidance(items, locale)
	return items, suggestions
}

func catalogEntryAllowedForGentleGuidanceStep(entry affiliateCatalogEntry, step string, hasAcne bool) bool {
	if isActiveHeavyCatalogEntry(entry) {
		return false
	}
	if _, ban := calmFirstBannedCatalogIDs[entry.ID]; ban {
		return false
	}
	if normLower(step) == "treat" {
		return catalogEntryMatchesGentleTreatRole(entry, hasAcne)
	}
	ak := normLower(entry.ActiveKind)
	if ak == "bha" || ak == "bp" || ak == "aha" {
		return false
	}
	return true
}

func catalogEntryMatchesGentleTreatRole(entry affiliateCatalogEntry, hasAcne bool) bool {
	if isActiveHeavyCatalogEntry(entry) {
		return false
	}
	blob := strings.ToLower(entry.ProductName + " " + entry.Brand + " " + entry.Category + " " + entry.ActiveKind)
	if hasAcne && strings.Contains(blob, "azelaic") {
		return true
	}
	if strings.Contains(blob, "niacinamide") || strings.Contains(blob, "vitamin c") || strings.Contains(blob, "melano") {
		return false
	}
	soothingMarkers := []string{
		"centella", "cica", "madagascar", "rau má", "panthenol", "b5+",
		"cicaplast", "ceramide", "snail", "mucin", "làm dịu", "sooth",
	}
	for _, m := range soothingMarkers {
		if strings.Contains(blob, m) {
			return normLower(entry.ActiveKind) == "none" || entry.ActiveKind == "" || catalogStep(entry) == "soothe"
		}
	}
	return false
}

func matchGentleTreatGuidanceCatalog(
	rows []affiliateCatalogEntry,
	phase, skinType string,
	concerns, concernTypes []string,
	used map[string]struct{},
	hasAcne bool,
) (affiliateCatalogEntry, bool) {
	skin := mapSkinForCatalog(skinType)
	concernSet := guidanceConcernSet(concerns, concernTypes)
	var best affiliateCatalogEntry
	bestScore := 0
	for _, r := range rows {
		if _, dup := used[r.ID]; dup {
			continue
		}
		if !catalogEntryMatchesGentleTreatRole(r, hasAcne) {
			continue
		}
		if len(r.Phases) > 0 && !phaseAllowedOnEntry(r.Phases, phase) && !phaseAllowedOnEntry(r.Phases, PhaseCalmFirst) {
			continue
		}
		score := 2
		if skinMatchesCatalog(r.SkinTypes, skin) {
			score += 2
		}
		score += concernOverlapScore(r.Concerns, concernSet)
		if score > bestScore {
			bestScore = score
			best = r
		}
	}
	if bestScore < 2 || best.ID == "" {
		return affiliateCatalogEntry{}, false
	}
	return best, true
}

func clearOnboardingProductGuidanceAffiliateFields(it *dto.ProductGuidanceItem) {
	it.AffiliateProductID = ""
	it.ProductName = ""
	it.Brand = ""
	it.AffiliateLink = ""
	it.PriceRange = ""
}

func attachCatalogEntryToGuidanceItem(
	it *dto.ProductGuidanceItem,
	entry affiliateCatalogEntry,
	concerns, concernTypes []string,
	locale string,
) {
	it.AffiliateProductID = entry.ID
	it.ProductName = entry.ProductName
	it.Brand = entry.Brand
	it.AffiliateLink = entry.AffiliateLink
	it.PriceRange = entry.PriceRange
	if strings.TrimSpace(it.Why) == "" {
		it.Why = applyReasonTemplate(entry.ReasonTemplate, concerns, concernTypes, locale)
	}
}

func applyGentleTreatGuidanceCopy(it *dto.ProductGuidanceItem, en bool, hasAcne bool) {
	if en {
		it.NameOrCategory = "One soothing step (pick one — no acids yet)"
		it.Why = "Skin looks redness-prone — calm first; skip acids and retinol for now."
		it.Benefits = []string{"Supports calming", "One gentle add at a time", "Skip if skin stings"}
		it.HowToUse = "Pat a thin layer on irritated areas; stop if stinging increases."
	} else {
		it.NameOrCategory = "Một bước làm dịu (chọn 1 loại, chưa dùng acid)"
		it.Why = "Da đang dễ đỏ nên ưu tiên làm dịu trước, chưa cần acid hay retinol."
		it.Benefits = []string{"Hỗ trợ làm dịu", "Thêm từng bước nhẹ", "Bỏ qua nếu da đang rát"}
		it.HowToUse = "Vỗ lớp mỏng lên vùng dễ đỏ; ngưng nếu càng châm chích."
	}
	if hasAcne {
		it.Caution = appendOnboardingGentleSkinCaution(it.Caution, true, en)
	} else if en {
		it.Caution = "Stop if redness or stinging increases. One soothing product at night only."
	} else {
		it.Caution = "Ngưng nếu càng đỏ hoặc châm chích. Tối đa một sản phẩm làm dịu mỗi đêm."
	}
}

// appendOnboardingGentleSkinCaution adds at most one short no-acid line; never replaces existing copy.
func appendOnboardingGentleSkinCaution(caution string, hasAcne, en bool) string {
	caution = strings.TrimSpace(caution)
	if onboardingCautionAlreadyMentionsNoStrongActives(caution) {
		return caution
	}
	var extra string
	if hasAcne {
		if en {
			extra = "Skip acids, retinol, and strong acne treatments this week."
		} else {
			extra = "Tuần này chưa dùng acid, retinol hay thuốc trị mụn mạnh."
		}
	} else if en {
		extra = "Skip acids and retinol this week."
	} else {
		extra = "Tuần này chưa dùng acid hay retinol."
	}
	if extra == "" {
		return caution
	}
	if caution == "" {
		return extra
	}
	if strings.HasSuffix(caution, ".") || strings.HasSuffix(caution, "。") {
		return caution + " " + extra
	}
	return caution + ". " + extra
}

func onboardingCautionAlreadyMentionsNoStrongActives(caution string) bool {
	if strings.TrimSpace(caution) == "" {
		return false
	}
	low := strings.ToLower(caution)
	key := onboardingIssueListMatchKey(caution)
	markers := []string{
		"acid", "retinol",
		"trị mạnh", "trị mụn mạnh", "thuốc trị mụn",
		"tri manh", "tri mun manh", "thuoc tri mun",
		"strong acne", "strong treatment",
		"sản phẩm trị mụn mạnh", "san pham tri mun manh",
		"tạm bỏ sản phẩm trị mạnh", "tam bo san pham tri manh",
		"chưa dùng acid", "chua dung acid",
		"skip acids", "skip strong",
	}
	for _, m := range markers {
		mFold := onboardingIssueListMatchKey(m)
		if strings.Contains(low, m) || (mFold != "" && strings.Contains(key, mFold)) {
			return true
		}
	}
	return false
}

func rebuildOnboardingProductSuggestionsFromGuidance(items []dto.ProductGuidanceItem, locale string) []dto.ProductSuggestion {
	var suggestions []dto.ProductSuggestion
	for _, it := range items {
		if strings.TrimSpace(it.AffiliateLink) == "" || strings.TrimSpace(it.AffiliateProductID) == "" {
			continue
		}
		reason := strings.TrimSpace(it.Why)
		if reason == "" {
			reason = it.NameOrCategory
		}
		suggestions = append(suggestions, dto.ProductSuggestion{
			ProductName:   it.ProductName,
			Brand:         it.Brand,
			Reason:        reason,
			AffiliateLink: it.AffiliateLink,
			PriceRange:    it.PriceRange,
			Priority:      "high",
			ProductID:     it.AffiliateProductID,
			Step:          it.Step,
		})
		if len(suggestions) >= maxProductSuggestions {
			break
		}
	}
	return SanitizeProductSuggestionsLocale(suggestions, locale)
}

func scrubOnboardingProductGuidanceCatalogBrands(items []dto.ProductGuidanceItem, locale string) []dto.ProductGuidanceItem {
	if len(items) == 0 {
		return items
	}
	out := make([]dto.ProductGuidanceItem, len(items))
	for i, it := range items {
		out[i] = it
		out[i].NameOrCategory = scrubBrandMentionsFromOnboardingLine(it.NameOrCategory, locale, false)
		out[i].Why = scrubBrandMentionsFromOnboardingLine(it.Why, locale, false)
		out[i].HowToUse = scrubBrandMentionsFromOnboardingLine(it.HowToUse, locale, false)
		out[i].Caution = scrubBrandMentionsFromOnboardingLine(it.Caution, locale, false)
		if len(it.Benefits) > 0 {
			clean := make([]string, 0, len(it.Benefits))
			for _, b := range it.Benefits {
				if s := scrubBrandMentionsFromOnboardingLine(b, locale, false); s != "" {
					clean = append(clean, s)
				}
			}
			out[i].Benefits = clean
		}
	}
	return out
}
