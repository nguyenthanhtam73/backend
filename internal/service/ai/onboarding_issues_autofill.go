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
	Issues         []dto.OnboardingSkinIssue
	ConcernTypes   []string
	Concerns       []string
	PrimaryRegions []string
	Obs            dto.OnboardingSkinObservations
	Locale         string
	UserConcerns   []string
	ModelOrder     map[string]int
}

func autofillOnboardingIssues(p autofillOnboardingIssuesParams) ([]dto.OnboardingSkinIssue, []string, bool) {
	out := append([]dto.OnboardingSkinIssue(nil), p.Issues...)
	oilyRaised, oilyAdded := applyOnboardingOilyAutofillRule(&out, p.ConcernTypes, p.Obs, p.Locale)
	have := issueIDSet(out)
	var added []string
	if oilyAdded {
		added = append(added, "oily")
	}

	signals := collectVisionAutofillIssueSignals(p.ConcernTypes, p.Concerns)

	for _, id := range onboardingAutoIssuePriorityOrder {
		if _, ok := signals[id]; !ok {
			continue
		}
		if _, ok := have[id]; ok {
			continue
		}
		if shouldSkipAutofillIssue(id, have) {
			continue
		}
		tile := buildAutofillOnboardingIssue(id, p.Locale, zonesForAutofillIssue(id, p.PrimaryRegions, p.Obs))
		if tile == nil {
			continue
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

func collectVisionAutofillIssueSignals(concernTypes, concerns []string) map[string]struct{} {
	want := map[string]struct{}{}
	add := func(signal string) {
		id := MapConcernTypeToOnboardingIssueID(signal)
		if id == "" {
			id = mapVisionConcernLabelToIssueID(signal)
		}
		if id != "" {
			want[id] = struct{}{}
		}
	}
	for _, ct := range concernTypes {
		add(ct)
	}
	for _, c := range concerns {
		add(c)
	}
	return want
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

func onboardingVisionMediumOiliness(concernTypes []string, obs dto.OnboardingSkinObservations) bool {
	if !concernTypesIncludeOiliness(concernTypes) {
		return false
	}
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

func applyOnboardingOilyAutofillRule(issues *[]dto.OnboardingSkinIssue, concernTypes []string, obs dto.OnboardingSkinObservations, locale string) (raised bool, added bool) {
	high := onboardingVisionHighOiliness(obs)
	medium := onboardingVisionMediumOiliness(concernTypes, obs)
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
		tile := buildAutofillOnboardingIssue("oily", locale, zonesForAutofillIssue("oily", nil, obs))
		if tile != nil {
			tile.Level = minLevel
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

func buildAutofillOnboardingIssue(id, locale string, zones []string) *dto.OnboardingSkinIssue {
	why, use, avoid := autofillCopyForIssue(id, locale)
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
	return &dto.OnboardingSkinIssue{
		ID:         id,
		Level:      "mild",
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
	seenUse := map[string]struct{}{}
	seenAvoid := map[string]struct{}{}
	for i := range issues {
		issues[i].Use = dedupeIssueItemsKeepingFirst(issues[i].Use, seenUse)
		issues[i].Avoid = dedupeIssueItemsKeepingFirst(issues[i].Avoid, seenAvoid)
	}
}

func dedupeIssueItemsKeepingFirst(items []string, seen map[string]struct{}) []string {
	if len(items) == 0 {
		return items
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		key := strings.ToLower(strings.TrimSpace(item))
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}
	return out
}
