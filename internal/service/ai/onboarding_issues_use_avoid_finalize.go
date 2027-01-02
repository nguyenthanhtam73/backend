package ai

import (
	"strings"

	"github.com/dadiary/backend/internal/dto"
)

func finalizeOnboardingIssuesUseAvoidLists(issues *[]dto.OnboardingSkinIssue, p onboardingUseAvoidPolishParams) {
	if issues == nil || len(*issues) == 0 {
		return
	}
	idx := onboardingIssueTileProcessOrder(*issues)
	var seenUse, seenAvoid []string
	for _, i := range idx {
		(*issues)[i].Use = finalizeOnboardingTileUseList((*issues)[i].ID, (*issues)[i].Use, &seenUse, p)
		(*issues)[i].Avoid = finalizeOnboardingTileAvoidList((*issues)[i].ID, (*issues)[i].Avoid, &seenAvoid, p)
	}
}

func finalizeOnboardingTileUseList(issueID string, items []string, seenUse *[]string, p onboardingUseAvoidPolishParams) []string {
	items = onboardingEnforceUseContentRules(issueID, items, p, nil)
	items = onboardingDropItemsDuplicatingSeen(items, *seenUse)
	items = onboardingTopUpUseListToCount(issueID, items, *seenUse, p)
	items = onboardingEnforceUseContentRules(issueID, items, p, nil)
	if !p.SensitiveSkin {
		for i := range items {
			items[i] = onboardingEnsureRetinolPregnancyNote(items[i], p.Locale)
		}
	}
	items = onboardingEnsureSingleRetinol(items)
	items = onboardingEnsureSingleExfoliantAcid(items, p.Locale)
	items = onboardingTopUpUseListToCount(issueID, items, *seenUse, p)
	items = onboardingEnforceUseContentRules(issueID, items, p, *seenUse)
	items = onboardingEnsureAcneTreatmentOnTile(issueID, items, *seenUse, p)
	for i := range items {
		items[i] = onboardingClampOnboardingListItemLength(items[i])
	}
	if len(items) > maxOnboardingIssueListItems {
		items = items[:maxOnboardingIssueListItems]
	}
	if len(items) < maxOnboardingIssueListItems {
		items = onboardingTopUpUseListToCount(issueID, items, *seenUse, p)
	}
	if len(items) > maxOnboardingIssueListItems {
		items = items[:maxOnboardingIssueListItems]
	}
	*seenUse = registerOnboardingListItemsSeen(*seenUse, items)
	return items
}

func finalizeOnboardingTileAvoidList(issueID string, items []string, seenAvoid *[]string, p onboardingUseAvoidPolishParams) []string {
	items = onboardingDropItemsDuplicatingSeen(items, *seenAvoid)
	items = onboardingTopUpAvoidListToCount(issueID, items, *seenAvoid, p)
	for i := range items {
		items[i] = onboardingClampOnboardingListItemLength(items[i])
	}
	if len(items) > maxOnboardingIssueListItems {
		items = items[:maxOnboardingIssueListItems]
	}
	*seenAvoid = registerOnboardingListItemsSeen(*seenAvoid, items)
	return items
}

func onboardingEnforceUseContentRules(issueID string, items []string, p onboardingUseAvoidPolishParams, avoidDupes []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if onboardingIssueListItemUseBlocked(item, issueID, p) {
			if repl := onboardingSensitiveReplacementForIssue(issueID, p.Locale, append(avoidDupes, out...)); repl != "" {
				item = repl
			} else {
				continue
			}
		}
		if itemSeenOrDuplicate(item, append(avoidDupes, out...)) {
			continue
		}
		out = append(out, item)
	}
	out = onboardingEnsureSingleRetinol(out)
	out = onboardingEnsureSingleExfoliantAcid(out, p.Locale)
	return out
}

func onboardingDropItemsDuplicatingSeen(items, seen []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if itemSeenOrDuplicate(item, append(seen, out...)) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func onboardingTopUpUseListToCount(issueID string, items []string, seen []string, p onboardingUseAvoidPolishParams) []string {
	for len(items) < maxOnboardingIssueListItems {
		prev := len(items)
		items = topUpOnboardingIssueListWithRemoved(issueID, items, nil, true, p, seen)
		items = onboardingEnforceUseContentRules(issueID, items, p, seen)
		if len(items) == prev {
			break
		}
	}
	return items
}

func onboardingTopUpAvoidListToCount(issueID string, items []string, seen []string, p onboardingUseAvoidPolishParams) []string {
	for len(items) < maxOnboardingIssueListItems {
		prev := len(items)
		items = topUpOnboardingIssueListWithRemoved(issueID, items, nil, false, p, seen)
		if len(items) == prev {
			items = topUpOnboardingIssueListWithRemoved(issueID, items, nil, false, p, nil)
		}
		if len(items) == prev {
			break
		}
	}
	return items
}

func onboardingEnsureAcneTreatmentOnTile(issueID string, items []string, seen []string, p onboardingUseAvoidPolishParams) []string {
	if issueID != "acne" || onboardingIssueListHasAcneTreatment(items) {
		return items
	}
	repl := ""
	if p.SensitiveSkin {
		repl = onboardingSensitiveReplacementForIssue("acne", p.Locale, append(seen, items...))
	} else {
		for _, cand := range onboardingIssueUseAvoidCandidates(issueID, true, p.Locale) {
			if onboardingIssueListItemIsAcneTreatment(cand) {
				repl = cand
				break
			}
		}
	}
	if repl == "" {
		return items
	}
	if itemSeenOrDuplicate(repl, append(seen, items...)) {
		pool := onboardingSensitiveAcneUseVI
		if stringsEqualFoldLocale(p.Locale, "en") {
			pool = onboardingSensitiveAcneUseEN
		}
		for _, cand := range pool {
			if !itemSeenOrDuplicate(cand, append(seen, items...)) {
				repl = cand
				break
			}
		}
	}
	for i := range items {
		if !onboardingIssueListItemIsAcneTreatment(items[i]) {
			items[i] = repl
			return items
		}
	}
	if len(items) < maxOnboardingIssueListItems {
		return append(items, repl)
	}
	items[len(items)-1] = repl
	return items
}

func onboardingTopUpCandidateAllowed(cand, issueID string, items []string, seen []string, isUse bool, p onboardingUseAvoidPolishParams) bool {
	cand = strings.TrimSpace(cand)
	if cand == "" || onboardingIssueListItemIsBanned(cand, p.Locale) {
		return false
	}
	if isUse && onboardingIssueListItemUseBlocked(cand, issueID, p) {
		return false
	}
	if isUse && onboardingIssueListHasRetinol(items) && onboardingIssueListItemIsRetinol(cand) {
		return false
	}
	if isUse && onboardingIssueListHasExfoliantAcid(items) && onboardingIssueListItemIsExfoliantAcid(cand) {
		return false
	}
	if itemSeenOrDuplicate(cand, append(seen, items...)) {
		return false
	}
	return true
}

func assertOnboardingSensitivePolishInvariants(t interface {
	Helper()
	Errorf(string, ...any)
}, issues []dto.OnboardingSkinIssue, locale string, p onboardingUseAvoidPolishParams) {
	t.Helper()
	var seenUse []string
	for _, iss := range issues {
		if len(iss.Use) != maxOnboardingIssueListItems {
			t.Errorf("issue %q use len=%d want %d: %v", iss.ID, len(iss.Use), maxOnboardingIssueListItems, iss.Use)
		}
		if len(iss.Avoid) != maxOnboardingIssueListItems {
			t.Errorf("issue %q avoid len=%d want %d: %v", iss.ID, len(iss.Avoid), maxOnboardingIssueListItems, iss.Avoid)
		}
		for _, u := range iss.Use {
			if onboardingIssueListItemRunes(u) > maxOnboardingIssueItemRunes {
				t.Errorf("issue %q item too long (%d): %q", iss.ID, onboardingIssueListItemRunes(u), u)
			}
			if p.SensitiveSkin && onboardingIssueListItemBlockedFullSensitive(u) {
				t.Errorf("issue %q blocked active in use: %q", iss.ID, u)
			}
			if p.RednessPresent && !p.SensitiveSkin && iss.ID != "acne" && onboardingIssueListItemBlockedRednessLight(u, iss.ID) {
				t.Errorf("issue %q redness-light blocked in use: %q", iss.ID, u)
			}
		}
		if iss.ID == "acne" && !onboardingIssueListHasAcneTreatment(iss.Use) {
			t.Errorf("acne tile missing acne treatment: %v", iss.Use)
		}
		if countRetinolItems(iss.Use) > 1 {
			t.Errorf("issue %q multiple retinol: %v", iss.ID, iss.Use)
		}
		if countExfoliantAcidsInList(iss.Use) > 1 {
			t.Errorf("issue %q multiple acids: %v", iss.ID, iss.Use)
		}
		for _, u := range iss.Use {
			if itemSeenOrDuplicate(u, seenUse) {
				t.Errorf("cross-tile dup use %q on %q; seen=%v", u, iss.ID, seenUse)
			}
			seenUse = registerOnboardingListItemsSeen(seenUse, []string{u})
		}
	}
}

func countRetinolItems(items []string) int {
	n := 0
	for _, it := range items {
		if onboardingIssueListItemIsRetinol(it) {
			n++
		}
	}
	return n
}

func countExfoliantAcidsInList(items []string) int {
	n := 0
	for _, it := range items {
		if onboardingIssueListItemIsExfoliantAcid(it) {
			n++
		}
	}
	return n
}
