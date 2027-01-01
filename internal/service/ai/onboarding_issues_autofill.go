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
	dedupeOnboardingIssueListItemsAcrossTiles(out)
	sort.Strings(added)
	return out, added, oilyRaised
}

func concernTypesFromRawVisionJSON(rawConcernTypes, rawMainConcerns []string) []string {
	out := make([]string, 0, len(rawConcernTypes)+len(rawMainConcerns))
	seen := map[string]struct{}{}
	add := func(label string) {
		id := mapConcernTypeLabel(label)
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, r := range rawConcernTypes {
		add(r)
	}
	for _, r := range rawMainConcerns {
		add(r)
	}
	return out
}

func profileConcernsFromRawMainConcerns(rawMain []string) []string {
	out := make([]string, 0, len(rawMain))
	seen := map[string]struct{}{}
	for _, label := range rawMain {
		id := mapOnboardingConcernLabel(label)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func collectVisionAutofillIssueSignals(rawConcernTypes, rawMainConcerns []string, obs dto.OnboardingSkinObservations) map[string]struct{} {
	want := map[string]struct{}{}
	add := func(signal string) {
		id := MapConcernTypeToOnboardingIssueID(signal)
		if id == "" {
			id = mapVisionConcernLabelToIssueID(signal)
		}
		if id == "" {
			id = userConcernToOnboardingIssueID(signal)
		}
		if id != "" {
			want[id] = struct{}{}
		}
	}
	for _, ct := range concernTypesFromRawVisionJSON(rawConcernTypes, rawMainConcerns) {
		add(ct)
	}
	for _, c := range profileConcernsFromRawMainConcerns(rawMainConcerns) {
		add(c)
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
	if concernTypesIncludeOiliness(concernTypesFromRawVisionJSON(rawConcernTypes, rawMainConcerns)) {
		return true
	}
	for _, id := range profileConcernsFromRawMainConcerns(rawMainConcerns) {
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

func dedupeOnboardingIssueListItemsAcrossTiles(issues []dto.OnboardingSkinIssue) {
	var seenUse, seenAvoid []string
	for i := range issues {
		if issues[i].AutoFilled {
			issues[i].Use, seenUse = dedupeOnboardingIssueItemsAgainstSeen(issues[i].Use, seenUse)
			issues[i].Avoid, seenAvoid = dedupeOnboardingIssueItemsAgainstSeen(issues[i].Avoid, seenAvoid)
		} else {
			seenUse = appendUniqueOnboardingIssueItems(seenUse, issues[i].Use)
			seenAvoid = appendUniqueOnboardingIssueItems(seenAvoid, issues[i].Avoid)
		}
		if issues[i].Use == nil {
			issues[i].Use = []string{}
		}
		if issues[i].Avoid == nil {
			issues[i].Avoid = []string{}
		}
	}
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

func onboardingIssueListFirstWords(norm string, n int) string {
	fields := strings.Fields(norm)
	if len(fields) > n {
		fields = fields[:n]
	}
	return strings.Join(fields, " ")
}

func onboardingIssueListItemsSemanticallyDuplicate(a, b string) bool {
	na := normalizeOnboardingIssueListItem(a)
	nb := normalizeOnboardingIssueListItem(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	if strings.HasPrefix(nb, na) || strings.HasPrefix(na, nb) {
		return true
	}
	if len(strings.Fields(na)) >= 4 && len(strings.Fields(nb)) >= 4 {
		if onboardingIssueListFirstWords(na, 4) == onboardingIssueListFirstWords(nb, 4) {
			return true
		}
	}
	return false
}
