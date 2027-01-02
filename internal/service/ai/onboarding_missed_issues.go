package ai

import (
	"strings"

	"github.com/dadiary/backend/internal/dto"
)

const (
	onboardingLabelMiliaVI      = "hạt kê"
	onboardingLabelBlackheadsVI = "mụn đầu đen"
	onboardingLabelBlackheadsEN = "blackheads"
	onboardingLabelMiliaEN      = "milia bumps"
)

// applyOnboardingMissedIssuesFromVisionProse adds autofilled tiles when AI prose mentions
// oil/milia/blackheads/fine lines but issues[] omitted them (deterministic, onboarding only).
func applyOnboardingMissedIssuesFromVisionProse(
	issues *[]dto.OnboardingSkinIssue,
	detailed string,
	visual []string,
	obs dto.OnboardingSkinObservations,
	locale string,
	userConcerns []string,
	modelOrder map[string]int,
	rawConcernTypes, rawMainConcerns []string,
) []string {
	if issues == nil {
		return nil
	}
	blob := joinOnboardingVisionProseForMissedIssues(detailed, visual)
	if strings.TrimSpace(blob) == "" {
		return nil
	}
	var added []string
	if id, ok := onboardingMissedIssueAddOily(issues, blob, obs, locale); ok {
		added = append(added, id)
	}
	if id, ok := onboardingMissedIssueAddBlackheads(issues, blob, locale); ok {
		added = append(added, id)
	}
	if id, ok := onboardingMissedIssueAddMiliaTexture(issues, blob, locale); ok {
		added = append(added, id)
	}
	if id, ok := onboardingMissedIssueAddFineLines(issues, blob, locale); ok {
		added = append(added, id)
	}
	if len(added) == 0 {
		return nil
	}
	sortAutofillOnboardingIssues(issues, userConcerns, modelOrder)
	*issues = capOnboardingIssuesAfterMissedProse(*issues, added, rawConcernTypes, rawMainConcerns)
	return added
}

func joinOnboardingVisionProseForMissedIssues(detailed string, visual []string) string {
	var b strings.Builder
	b.WriteString(detailed)
	for _, line := range visual {
		b.WriteString(" ")
		b.WriteString(line)
	}
	return b.String()
}

func onboardingMissedIssueClauses(blob string) []string {
	return splitAutofillMainConcernClauses(blob)
}

func splitOnboardingMissedIssueSentences(blob string) []string {
	blob = strings.TrimSpace(blob)
	if blob == "" {
		return nil
	}
	var parts []string
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		parts = append(parts, strings.TrimSpace(b.String()))
		b.Reset()
	}
	for _, r := range blob {
		if r == '.' || r == ';' {
			flush()
			continue
		}
		b.WriteRune(r)
	}
	flush()
	if len(parts) == 0 {
		return []string{blob}
	}
	return parts
}

func onboardingMissedIssueSentenceContaining(blob, clause string) string {
	clause = strings.TrimSpace(clause)
	if clause == "" {
		return clause
	}
	lowClause := autofillLowerNFC(clause)
	for _, sent := range splitOnboardingMissedIssueSentences(blob) {
		if strings.Contains(autofillLowerNFC(sent), lowClause) {
			return sent
		}
	}
	return clause
}

func zonesForMissedIssueFromClause(blob, clause, locale string) []string {
	sent := onboardingMissedIssueSentenceContaining(blob, clause)
	z := zonesFromOnboardingProseClause(sent, locale)
	if len(z) > 0 {
		return z
	}
	if !onboardingClauseUsesDeicticZoneReference(clause) {
		return nil
	}
	sentences := splitOnboardingMissedIssueSentences(blob)
	for i, s := range sentences {
		if s != sent || i <= 0 {
			continue
		}
		return zonesFromOnboardingProseClause(sentences[i-1], locale)
	}
	return nil
}

func onboardingClauseUsesDeicticZoneReference(clause string) bool {
	low := autofillLowerNFC(clause)
	for _, p := range []string{
		"vùng này", "ở đây", "khu vực này", "this area", "this zone", "here",
	} {
		if strings.Contains(low, p) {
			return true
		}
	}
	return false
}

func onboardingFindOnboardingIssue(issues []dto.OnboardingSkinIssue, id string) *dto.OnboardingSkinIssue {
	for i := range issues {
		if issues[i].ID == id {
			return &issues[i]
		}
	}
	return nil
}

func removeOnboardingIssueByID(issues []dto.OnboardingSkinIssue, id string) ([]dto.OnboardingSkinIssue, bool) {
	for i := range issues {
		if issues[i].ID == id {
			return append(issues[:i], issues[i+1:]...), true
		}
	}
	return issues, false
}

func capOnboardingIssuesAfterMissedProse(
	issues []dto.OnboardingSkinIssue,
	proseAdded []string,
	rawConcernTypes, rawMainConcerns []string,
) []dto.OnboardingSkinIssue {
	for len(issues) > maxOnboardingIssues {
		last := issues[len(issues)-1]
		if !last.AutoFilled {
			return issues[:maxOnboardingIssues]
		}
		if onboardingMissedProseCapVictimProtected(last, rawConcernTypes, rawMainConcerns) {
			if next, ok := dropMissedProseTileForCap(issues, proseAdded); ok {
				issues = next
				continue
			}
		}
		issues = issues[:len(issues)-1]
	}
	return issues
}

func onboardingMissedProseCapVictimProtected(
	iss dto.OnboardingSkinIssue,
	rawConcernTypes, rawMainConcerns []string,
) bool {
	switch iss.ID {
	case "acne", "dark_spots", "redness":
	default:
		return false
	}
	if onboardingIssueLevelRank(iss.Level) < onboardingIssueLevelRank("mild") {
		return false
	}
	signals := collectVisionAutofillIssueSignals(rawConcernTypes, rawMainConcerns, dto.OnboardingSkinObservations{})
	_, ok := signals[iss.ID]
	return ok
}

func dropMissedProseTileForCap(issues []dto.OnboardingSkinIssue, proseAdded []string) ([]dto.OnboardingSkinIssue, bool) {
	added := map[string]struct{}{}
	for _, id := range proseAdded {
		added[id] = struct{}{}
	}
	for _, id := range []string{"oily", "large_pores", "fine_lines", "texture"} {
		if _, ok := added[id]; !ok {
			continue
		}
		if next, removed := removeOnboardingIssueByID(issues, id); removed {
			return next, true
		}
	}
	return issues, false
}

func onboardingClauseAffirmsOilSignal(clause string) (level string, ok bool) {
	clause = strings.TrimSpace(clause)
	if clause == "" {
		return "", false
	}
	tokens := tokenizeAutofillMainConcernLabel(clause)
	if autofillClauseIsNegated(clause, tokens) {
		return "", false
	}
	level = "mild"
	if onboardingClauseSignalsStrongOil(clause, tokens) {
		level = "moderate"
	}
	if onboardingClauseSignalsUnconditionalOil(tokens) {
		return level, true
	}
	if onboardingClauseSignalsMildOilWithZone(clause, tokens) {
		return level, true
	}
	return "", false
}

func onboardingClauseSignalsStrongOil(clause string, tokens []string) bool {
	low := autofillLowerNFC(clause)
	for _, m := range []string{
		"nhiều dầu", "bóng dầu rõ", "rất bóng", "very oily", "very_high", "greasy",
	} {
		if strings.Contains(low, m) {
			return true
		}
	}
	return tokensContainWord(tokens, "greasy")
}

func onboardingClauseSignalsUnconditionalOil(tokens []string) bool {
	if tokensContainSeq(tokens, "bóng", "dầu") ||
		tokensContainSeq(tokens, "đổ", "dầu") ||
		tokensContainWord(tokens, "nhờn") ||
		tokensContainSeq(tokens, "da", "dầu") ||
		tokensContainWord(tokens, "oily") ||
		tokensContainWord(tokens, "oiliness") {
		return true
	}
	return tokensContainSeq(tokens, "da", "bóng") && tokensContainWord(tokens, "dầu")
}

func onboardingClauseSignalsMildOilWithZone(clause string, tokens []string) bool {
	if !onboardingProseClauseMentionsFaceZone(clause) {
		return false
	}
	low := autofillLowerNFC(clause)
	if strings.Contains(low, "bóng nhẹ") || strings.Contains(low, "hơi bóng") {
		return true
	}
	return tokensContainSeq(tokens, "slightly", "oily") ||
		(tokensContainWord(tokens, "shiny") && (tokensContainWord(tokens, "forehead") || tokensContainWord(tokens, "nose")))
}

func onboardingProseClauseMentionsFaceZone(clause string) bool {
	if len(zonesFromOnboardingProseClause(clause, "vi")) > 0 {
		return true
	}
	return len(zonesFromOnboardingProseClause(clause, "en")) > 0
}

func zonesFromOnboardingProseClause(clause, locale string) []string {
	clause = strings.TrimSpace(clause)
	if clause == "" {
		return nil
	}
	en := strings.EqualFold(locale, "en")
	have := map[string]struct{}{}
	var zones []string
	add := func(z string) {
		if z == "" {
			return
		}
		if _, ok := have[z]; ok {
			return
		}
		have[z] = struct{}{}
		zones = append(zones, z)
	}
	for _, rule := range onboardingWhyZoneRules {
		if zoneMentionedInOnboardingWhy(clause, rule, en) {
			add(rule.zone)
		}
	}
	low := autofillLowerNFC(clause)
	if strings.Contains(low, "chữ t") || strings.Contains(low, "t-zone") || strings.Contains(low, "t zone") {
		add("t_zone")
	}
	return normalizeOnboardingIssueZones(zones)
}

func onboardingIssuesHasID(issues []dto.OnboardingSkinIssue, id string) bool {
	for _, iss := range issues {
		if iss.ID == id {
			return true
		}
	}
	return false
}

func onboardingMissedIssueAddOily(issues *[]dto.OnboardingSkinIssue, blob string, obs dto.OnboardingSkinObservations, locale string) (string, bool) {
	_ = obs
	if onboardingIssuesHasID(*issues, "oily") {
		return "", false
	}
	clauses := onboardingMissedIssueClauses(blob)
	level := ""
	var zones []string
	for _, clause := range clauses {
		lvl, ok := onboardingClauseAffirmsOilSignal(clause)
		if !ok {
			continue
		}
		clauseZones := zonesForMissedIssueFromClause(blob, clause, locale)
		if onboardingIssueLevelRank(lvl) > onboardingIssueLevelRank(level) {
			level = lvl
			zones = clauseZones
		} else if lvl == level || level == "" {
			if level == "" {
				level = lvl
			}
			zones = append(zones, clauseZones...)
		}
	}
	if level == "" {
		return "", false
	}
	zones = normalizeOnboardingIssueZones(zones)
	tile := buildAutofillOnboardingIssue("oily", locale, zones, level)
	if tile == nil {
		return "", false
	}
	*issues = append(*issues, *tile)
	return "oily", true
}

func onboardingIssuesHasBlackheadsTile(issues []dto.OnboardingSkinIssue) bool {
	for _, iss := range issues {
		if iss.ID != "large_pores" {
			continue
		}
		l := autofillLowerNFC(iss.Label + " " + iss.Why)
		if strings.Contains(l, "đầu đen") || strings.Contains(l, "blackhead") {
			return true
		}
	}
	return false
}

func onboardingMissedIssueAddBlackheads(issues *[]dto.OnboardingSkinIssue, blob, locale string) (string, bool) {
	if onboardingIssuesHasBlackheadsTile(*issues) {
		return "", false
	}
	clauses := onboardingMissedIssueClauses(blob)
	var zones []string
	affirmed := false
	for _, clause := range clauses {
		tokens := tokenizeAutofillMainConcernLabel(clause)
		if autofillClauseIsNegated(clause, tokens) {
			continue
		}
		if autofillClauseSignalsBlackheads(tokens) {
			affirmed = true
			zones = append(zones, zonesForMissedIssueFromClause(blob, clause, locale)...)
		}
	}
	if !affirmed {
		return "", false
	}
	zones = normalizeOnboardingIssueZones(zones)
	if existing := onboardingFindOnboardingIssue(*issues, "large_pores"); existing != nil {
		if strings.TrimSpace(existing.Label) != "" {
			return "", false
		}
		applyOnboardingBlackheadsLabel(existing, locale)
		onboardingApplyMissedBlackheadsWhy(existing, locale)
		if len(existing.Zones) == 0 && len(zones) > 0 {
			existing.Zones = zones
		}
		return "large_pores", true
	}
	tile := buildAutofillOnboardingIssue("large_pores", locale, zones, "mild")
	if tile == nil {
		return "", false
	}
	applyOnboardingBlackheadsLabel(tile, locale)
	onboardingApplyMissedBlackheadsWhy(tile, locale)
	*issues = append(*issues, *tile)
	return "large_pores", true
}

func onboardingApplyMissedBlackheadsWhy(issue *dto.OnboardingSkinIssue, locale string) {
	if issue == nil {
		return
	}
	if strings.EqualFold(locale, "en") {
		issue.Why = "The photo shows blackheads — tiny dark spots in pores."
	} else {
		issue.Why = "Trên ảnh có mụn đầu đen — chấm đen nhỏ trong lỗ chân lông."
	}
}

func applyOnboardingBlackheadsLabel(issue *dto.OnboardingSkinIssue, locale string) {
	if issue == nil || issue.ID != "large_pores" {
		return
	}
	if strings.EqualFold(locale, "en") {
		issue.Label = onboardingLabelBlackheadsEN
	} else {
		issue.Label = onboardingLabelBlackheadsVI
	}
}

func onboardingIssuesHasMiliaTextureTile(issues []dto.OnboardingSkinIssue) bool {
	for _, iss := range issues {
		if iss.ID != "texture" {
			continue
		}
		l := autofillLowerNFC(iss.Label + " " + iss.Why)
		if strings.Contains(l, "hạt kê") || strings.Contains(l, "milia") {
			return true
		}
	}
	return false
}

func onboardingClauseAffirmsMilia(clause string, tokens []string) bool {
	if autofillClauseIsNegated(clause, tokens) {
		return false
	}
	if !onboardingClauseNamesMiliaOrHatKe(clause, tokens) {
		return false
	}
	return !onboardingClauseMiliaIsOrAlternative(clause)
}

func onboardingClauseNamesMiliaOrHatKe(clause string, tokens []string) bool {
	low := autofillLowerNFC(clause)
	return tokensContainWord(tokens, "milia") ||
		tokensContainSeq(tokens, "hạt", "kê") ||
		strings.Contains(low, "hạt kê")
}

func onboardingClauseMiliaIsOrAlternative(clause string) bool {
	low := autofillLowerNFC(clause)
	patterns := []string{
		"hoặc milia", "or milia",
		"hoặc hạt kê", "or milia bumps",
		"mụn ẩn hoặc milia", "mụn ẩn hoặc hạt kê",
		"comedones or milia", "closed comedones or milia",
	}
	for _, p := range patterns {
		if strings.Contains(low, p) {
			return true
		}
	}
	if strings.Contains(low, " giống ") && strings.Contains(low, " hoặc ") &&
		(strings.Contains(low, "milia") || strings.Contains(low, "hạt kê")) {
		if strings.Contains(low, "mụn ẩn") || strings.Contains(low, "comedone") {
			return true
		}
	}
	return false
}

func onboardingMissedIssueAddMiliaTexture(issues *[]dto.OnboardingSkinIssue, blob, locale string) (string, bool) {
	if onboardingIssuesHasMiliaTextureTile(*issues) {
		return "", false
	}
	clauses := onboardingMissedIssueClauses(blob)
	affirmed := false
	var zones []string
	for _, clause := range clauses {
		tokens := tokenizeAutofillMainConcernLabel(clause)
		if !onboardingClauseAffirmsMilia(clause, tokens) {
			continue
		}
		affirmed = true
		zones = append(zones, zonesForMissedIssueFromClause(blob, clause, locale)...)
	}
	if !affirmed {
		return "", false
	}
	if !onboardingMiliaTextureEligibleAcneState(*issues) {
		return "", false
	}
	zones = normalizeOnboardingIssueZones(zones)
	if existing := onboardingFindOnboardingIssue(*issues, "texture"); existing != nil {
		if strings.TrimSpace(existing.Label) != "" {
			return "", false
		}
		onboardingApplyMissedMiliaTextureCopy(existing, locale)
		if len(existing.Zones) == 0 && len(zones) > 0 {
			existing.Zones = zones
		}
		return "texture", true
	}
	tile := buildAutofillOnboardingIssue("texture", locale, zones, "mild")
	if tile == nil {
		return "", false
	}
	onboardingApplyMissedMiliaTextureCopy(tile, locale)
	*issues = append(*issues, *tile)
	return "texture", true
}

func onboardingApplyMissedMiliaTextureCopy(issue *dto.OnboardingSkinIssue, locale string) {
	if issue == nil {
		return
	}
	if strings.EqualFold(locale, "en") {
		issue.Label = onboardingLabelMiliaEN
		issue.Why = "The photo shows milia bumps — tiny firm white or skin-colored domes, not red."
	} else {
		issue.Label = onboardingLabelMiliaVI
		issue.Why = "Trên ảnh có hạt kê — nốt trắng nhỏ cứng, không đỏ không mủ."
	}
}

// acne mild-only (or no acne) when prose affirms milia — keep mild acne if already present.
func onboardingMiliaTextureEligibleAcneState(issues []dto.OnboardingSkinIssue) bool {
	hasAcne := false
	for _, iss := range issues {
		if iss.ID != "acne" {
			continue
		}
		hasAcne = true
		if onboardingIssueLevelRank(iss.Level) > onboardingIssueLevelRank("mild") {
			return false
		}
	}
	_ = hasAcne
	return true
}

func onboardingClauseAffirmsFineLines(clause string, tokens []string) bool {
	if autofillClauseIsNegated(clause, tokens) {
		return false
	}
	low := autofillLowerNFC(clause)
	if tokensContainSeq(tokens, "nếp", "nhăn") || strings.Contains(low, "nếp nhăn nhỏ") ||
		strings.Contains(low, "vết chân chim") {
		return true
	}
	if tokensContainSeq(tokens, "fine", "line") || tokensContainWord(tokens, "wrinkles") || tokensContainWord(tokens, "wrinkle") {
		return true
	}
	return tokensContainWord(tokens, "nhăn")
}

func onboardingMissedIssueAddFineLines(issues *[]dto.OnboardingSkinIssue, blob, locale string) (string, bool) {
	if onboardingIssuesHasID(*issues, "fine_lines") {
		return "", false
	}
	clauses := onboardingMissedIssueClauses(blob)
	affirmed := false
	var zones []string
	for _, clause := range clauses {
		tokens := tokenizeAutofillMainConcernLabel(clause)
		if !onboardingClauseAffirmsFineLines(clause, tokens) {
			continue
		}
		affirmed = true
		zones = append(zones, zonesForMissedIssueFromClause(blob, clause, locale)...)
	}
	if !affirmed {
		return "", false
	}
	zones = normalizeOnboardingIssueZones(zones)
	tile := buildAutofillOnboardingIssue("fine_lines", locale, zones, "mild")
	if tile == nil {
		return "", false
	}
	*issues = append(*issues, *tile)
	return "fine_lines", true
}
