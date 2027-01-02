package ai

import (
	"sort"
	"strings"

	"github.com/dadiary/backend/internal/dto"
)

var onboardingAutoIssuePriority = map[string]int{
	"acne": 0, "oily": 1, "dark_spots": 2, "redness": 3, "large_pores": 4,
	"dryness": 5, "uneven_tone": 6, "fine_lines": 7, "texture": 8,
}

// onboardingAutoIssuePriorityOrder is the deterministic insert order for autofill (also defines skip precedence).
var onboardingAutoIssuePriorityOrder = []string{
	"acne", "oily", "dark_spots", "redness", "large_pores", "dryness", "uneven_tone", "fine_lines", "texture",
}

type autofillOnboardingIssuesParams struct {
	Issues          []dto.OnboardingSkinIssue
	RawConcernTypes []string
	RawMainConcerns []string
	PrimaryRegions  []string
	Obs             dto.OnboardingSkinObservations
	Locale          string
	UserConcerns    []string
	ModelOrder      map[string]int
}

func autofillOnboardingIssues(p autofillOnboardingIssuesParams) ([]dto.OnboardingSkinIssue, []string, bool) {
	out := append([]dto.OnboardingSkinIssue(nil), p.Issues...)
	oilyRaised, oilyAdded := applyOnboardingOilyAutofillRule(&out, p.RawConcernTypes, p.RawMainConcerns, p.Obs, p.Locale)
	have := issueIDSet(out)
	var added []string
	if oilyAdded {
		added = append(added, "oily")
	}

	signals := collectVisionAutofillIssueSignals(p.RawConcernTypes, p.RawMainConcerns, p.Obs)

	for _, id := range onboardingAutoIssuePriorityOrder {
		if _, ok := signals[id]; !ok {
			continue
		}
		if id == "acne" && obsBlocksAutofillAcneTile(p.Obs) {
			continue
		}
		if _, ok := have[id]; ok {
			continue
		}
		if shouldSkipAutofillIssue(id, have) {
			continue
		}
		tile := buildAutofillOnboardingIssue(id, p.Locale, zonesForAutofillIssue(id, p.PrimaryRegions, p.Obs), "mild")
		if tile == nil {
			continue
		}
		if id == "oily" {
			tile.Why = oilyAutofillWhy(tile.Level, p.Locale)
		}
		out = append(out, *tile)
		have[id] = struct{}{}
		added = append(added, id)
	}

	sortAutofillOnboardingIssues(&out, p.UserConcerns, p.ModelOrder)
	out = capOnboardingIssuesPreservingAI(out)
	polishOnboardingIssuesUseAvoidLists(&out, onboardingUseAvoidPolishParamsFromIssues(out, p.Locale))
	sort.Strings(added)
	return out, added, oilyRaised
}

func collectVisionAutofillIssueSignals(rawConcernTypes, rawMainConcerns []string, obs dto.OnboardingSkinObservations) map[string]struct{} {
	want := map[string]struct{}{}
	addIssue := func(id string) {
		if id != "" {
			want[id] = struct{}{}
		}
	}
	for _, ct := range concernTypeEnumsFromRaw(rawConcernTypes) {
		addIssue(MapConcernTypeToOnboardingIssueID(ct))
	}
	for id := range autofillIssueSignalsFromRawMainConcerns(rawMainConcerns) {
		addIssue(id)
	}
	if obsBlocksAutofillAcneTile(obs) {
		delete(want, "acne")
	}
	return want
}

func obsBlocksAutofillAcneTile(obs dto.OnboardingSkinObservations) bool {
	switch normLower(strings.TrimSpace(obs.AcneStatus)) {
	case "clear", "none", "no_acne":
		return true
	default:
		return false
	}
}

func visionRawSignalsIncludeOiliness(rawConcernTypes, rawMainConcerns []string) bool {
	if concernTypesIncludeOiliness(concernTypeEnumsFromRaw(rawConcernTypes)) {
		return true
	}
	for id := range autofillIssueSignalsFromRawMainConcerns(rawMainConcerns) {
		if id == "oily" {
			return true
		}
	}
	return false
}

func mapVisionConcernLabelToIssueID(label string) string {
	switch normLower(strings.TrimSpace(label)) {
	case "hyperpigmentation":
		return "dark_spots"
	case "redness":
		return "redness"
	case "uneven_texture", "rough_texture":
		return "texture"
	default:
		return ""
	}
}

func issueIDSet(issues []dto.OnboardingSkinIssue) map[string]struct{} {
	out := map[string]struct{}{}
	for _, iss := range issues {
		out[iss.ID] = struct{}{}
	}
	return out
}

func shouldSkipAutofillIssue(id string, have map[string]struct{}) bool {
	switch id {
	case "redness":
		_, ok := have["acne"]
		return ok
	case "uneven_tone":
		_, ok := have["dark_spots"]
		return ok
	case "texture":
		_, ok := have["acne"]
		return ok
	default:
		return false
	}
}

func onboardingVisionHighOiliness(obs dto.OnboardingSkinObservations) bool {
	return obsHighOilinessLevels.has(obs.OilinessLevel) || normLower(obs.TZone) == "very_oily"
}

func onboardingVisionMediumOiliness(obs dto.OnboardingSkinObservations) bool {
	return normLower(obs.OilinessLevel) == "medium" || normLower(obs.TZone) == "slightly_oily"
}

func concernTypesIncludeOiliness(concernTypes []string) bool {
	for _, ct := range concernTypes {
		if normLower(ct) == "oiliness" {
			return true
		}
	}
	return false
}

func applyOnboardingOilyAutofillRule(issues *[]dto.OnboardingSkinIssue, rawConcernTypes, rawMainConcerns []string, obs dto.OnboardingSkinObservations, locale string) (raised bool, added bool) {
	if !visionRawSignalsIncludeOiliness(rawConcernTypes, rawMainConcerns) {
		return false, false
	}
	high := onboardingVisionHighOiliness(obs)
	medium := onboardingVisionMediumOiliness(obs)
	if !high && !medium {
		return false, false
	}
	minLevel := "mild"
	if high {
		minLevel = "moderate"
	}
	minRank := onboardingIssueLevelRank(minLevel)
	for i := range *issues {
		if (*issues)[i].ID != "oily" {
			continue
		}
		if onboardingIssueLevelRank((*issues)[i].Level) < minRank {
			(*issues)[i].Level = minLevel
			raised = true
		}
		return raised, false
	}
	if high || medium {
		tile := buildAutofillOnboardingIssue("oily", locale, zonesForAutofillIssue("oily", nil, obs), minLevel)
		if tile != nil {
			tile.Level = minLevel
			tile.Why = oilyAutofillWhy(minLevel, locale)
			*issues = append(*issues, *tile)
			return raised, true
		}
	}
	return raised, false
}

func zonesForAutofillIssue(id string, primaryRegions []string, obs dto.OnboardingSkinObservations) []string {
	if id == "oily" && normLower(obs.TZone) == "very_oily" {
		return []string{"t_zone"}
	}
	_ = primaryRegions
	return nil
}

func buildAutofillOnboardingIssue(id, locale string, zones []string, level string) *dto.OnboardingSkinIssue {
	why, use, avoid := autofillCopyForIssue(id, locale)
	if id == "oily" {
		why = oilyAutofillWhy(level, locale)
	}
	why = scrubOnboardingUserText(why, locale)
	if why == "" {
		return nil
	}
	use = scrubOnboardingIssueItems(use, locale)
	avoid = scrubOnboardingIssueItems(avoid, locale)
	if len(use) > maxOnboardingIssueListItems {
		use = use[:maxOnboardingIssueListItems]
	}
	if len(avoid) > maxOnboardingIssueListItems {
		avoid = avoid[:maxOnboardingIssueListItems]
	}
	zones = normalizeOnboardingIssueZones(zones)
	if level == "" {
		level = "mild"
	}
	return &dto.OnboardingSkinIssue{
		ID:         id,
		Level:      level,
		Zones:      zones,
		Why:        why,
		Use:        use,
		Avoid:      avoid,
		AutoFilled: true,
	}
}

func sortAutofillOnboardingIssues(issues *[]dto.OnboardingSkinIssue, userConcerns []string, modelOrder map[string]int) {
	var ai, auto []dto.OnboardingSkinIssue
	for _, iss := range *issues {
		if iss.AutoFilled {
			auto = append(auto, iss)
		} else {
			ai = append(ai, iss)
		}
	}
	sortOnboardingIssues(ai, userConcerns, modelOrder)
	sort.SliceStable(auto, func(i, j int) bool {
		pi, oki := onboardingAutoIssuePriority[auto[i].ID]
		pj, okj := onboardingAutoIssuePriority[auto[j].ID]
		if !oki {
			pi = 99
		}
		if !okj {
			pj = 99
		}
		return pi < pj
	})
	*issues = append(ai, auto...)
}

func capOnboardingIssuesPreservingAI(issues []dto.OnboardingSkinIssue) []dto.OnboardingSkinIssue {
	for len(issues) > maxOnboardingIssues {
		last := issues[len(issues)-1]
		if last.AutoFilled {
			issues = issues[:len(issues)-1]
			continue
		}
		issues = issues[:maxOnboardingIssues]
		break
	}
	return issues
}

func dedupeOnboardingIssueListItemsAcrossTiles(issues []dto.OnboardingSkinIssue, locale string) {
	idx := onboardingIssueTileProcessOrder(issues)
	var seenUse, seenAvoid []string
	for _, i := range idx {
		if issues[i].AutoFilled {
			issues[i].Use, seenUse = dedupeAutoOnboardingListForTile(issues[i].ID, issues[i].Use, seenUse, true, locale)
			issues[i].Avoid, seenAvoid = dedupeAutoOnboardingListForTile(issues[i].ID, issues[i].Avoid, seenAvoid, false, locale)
		} else {
			issues[i].Use = topUpOnboardingIssueList(issues[i].ID, issues[i].Use, true, locale, seenUse)
			issues[i].Avoid = topUpOnboardingIssueList(issues[i].ID, issues[i].Avoid, false, locale, seenAvoid)
			seenUse = registerOnboardingListItemsSeen(seenUse, issues[i].Use)
			seenAvoid = registerOnboardingListItemsSeen(seenAvoid, issues[i].Avoid)
		}
		if issues[i].Use == nil {
			issues[i].Use = []string{}
		}
		if issues[i].Avoid == nil {
			issues[i].Avoid = []string{}
		}
	}
}

func onboardingIssueTileProcessOrder(issues []dto.OnboardingSkinIssue) []int {
	idx := make([]int, len(issues))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		if issues[idx[a]].AutoFilled != issues[idx[b]].AutoFilled {
			return !issues[idx[a]].AutoFilled
		}
		return idx[a] < idx[b]
	})
	return idx
}

func registerOnboardingListItemsSeen(seen, items []string) []string {
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || itemSeenOrDuplicate(item, seen) {
			continue
		}
		seen = append(seen, item)
	}
	return seen
}

func dedupeAutoOnboardingListForTile(issueID string, items, seen []string, isUse bool, locale string) ([]string, []string) {
	out := make([]string, 0, len(items))
	var removed []string
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if itemSeenOrDuplicate(item, seen) {
			removed = append(removed, item)
			continue
		}
		out = append(out, item)
	}
	out = topUpOnboardingIssueListWithRemoved(issueID, out, removed, isUse, locale, seen, false)
	seen = registerOnboardingListItemsSeen(seen, out)
	return out, seen
}

func appendUniqueOnboardingIssueItems(seen, items []string) []string {
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		dup := false
		for _, prev := range seen {
			if onboardingIssueListItemsSemanticallyDuplicate(item, prev) {
				dup = true
				break
			}
		}
		if !dup {
			seen = append(seen, item)
		}
	}
	return seen
}

func dedupeOnboardingIssueItemsAgainstSeen(items, seen []string) ([]string, []string) {
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		dup := false
		for _, prev := range seen {
			if onboardingIssueListItemsSemanticallyDuplicate(item, prev) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		seen = append(seen, item)
		out = append(out, item)
	}
	return out, seen
}

func normalizeOnboardingIssueListItem(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	repl := strings.NewReplacer(",", " ", ".", " ", "(", " ", ")", " ", "–", " ", "-", " ", "—", " ")
	s = repl.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}
