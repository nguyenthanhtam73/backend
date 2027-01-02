package ai

import (
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/dto"
)

const maxOnboardingIssues = 4
const (
	minOnboardingIssueListItems = 2
	maxOnboardingIssueListItems = 2
)
const maxOnboardingIssueWhyRunes = 200
const maxOnboardingIssueItemRunes = 80

var allowedOnboardingIssueIDs = map[string]struct{}{
	"acne": {}, "dark_spots": {}, "large_pores": {}, "dryness": {}, "redness": {},
	"oily": {}, "uneven_tone": {}, "texture": {}, "fine_lines": {},
}

var allowedOnboardingIssueZones = map[string]struct{}{
	"forehead": {}, "nose": {}, "cheeks": {}, "chin": {}, "jaw": {},
	"perioral": {}, "temples": {}, "t_zone": {},
}

var allowedOnboardingIssueLevels = map[string]struct{}{
	"mild": {}, "moderate": {}, "marked": {},
}

// concernTypeToOnboardingIssueID maps vision concern_types → stable issue ids (single source of truth).
var concernTypeToOnboardingIssueID = map[string]string{
	"inflammatory_acne":  "acne",
	"comedones":          "acne",
	"pih":                "dark_spots",
	"hyperpigmentation":  "dark_spots",
	"redness_irritation": "redness",
	"redness":            "redness",
	"dryness":            "dryness",
	"oiliness":           "oily",
	"large_pores":        "large_pores",
	"uneven_tone":        "uneven_tone",
	"texture":            "texture",
	"uneven_texture":     "texture",
	"rough_texture":      "texture",
	"wrinkles":           "fine_lines",
	"dry_lips":           "",
}

type onboardingIssueRaw struct {
	ID    string   `json:"id"`
	Kind  string   `json:"kind"`
	Level string   `json:"level"`
	Zones []string `json:"zones"`
	Why   string   `json:"why"`
	Use   []string `json:"use"`
	Avoid []string `json:"avoid"`
}

type issuePhraseRule struct {
	id     string
	phrase string
}

func finalizeOnboardingIssues(rawIssues []onboardingIssueRaw, photoSufficient bool, locale string, userConcerns []string) []dto.OnboardingSkinIssue {
	if !photoSufficient {
		return []dto.OnboardingSkinIssue{}
	}
	modelOrder := modelOrderFromRawIssues(rawIssues)
	out := normalizeOnboardingIssuesFromModel(rawIssues, locale)
	sortOnboardingIssues(out, userConcerns, modelOrder)
	if len(out) > maxOnboardingIssues {
		out = out[:maxOnboardingIssues]
	}
	return out
}

func modelOrderFromRawIssues(raw []onboardingIssueRaw) map[string]int {
	order := map[string]int{}
	for i := range raw {
		id := normLower(strings.TrimSpace(raw[i].ID))
		if _, ok := allowedOnboardingIssueIDs[id]; !ok {
			id = MapConcernTypeToOnboardingIssueID(raw[i].ID)
		}
		if id == "" {
			continue
		}
		if _, seen := order[id]; !seen {
			order[id] = i
		}
	}
	return order
}

func onboardingIssueLevelRank(level string) int {
	switch normLower(level) {
	case "marked":
		return 3
	case "moderate":
		return 2
	case "mild":
		return 1
	default:
		return 0
	}
}

func userConcernToOnboardingIssueID(concern string) string {
	switch normLower(strings.TrimSpace(concern)) {
	case "acne":
		return "acne"
	case "hyperpigmentation":
		return "dark_spots"
	case "oily", "oiliness":
		return "oily"
	case "redness":
		return "redness"
	case "large_pores":
		return "large_pores"
	case "dryness", "dehydration":
		return "dryness"
	case "uneven_texture":
		return "texture"
	case "dullness":
		return "uneven_tone"
	default:
		return ""
	}
}

func userSelectedIssueIDSet(userConcerns []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, c := range userConcerns {
		if id := userConcernToOnboardingIssueID(c); id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}

func sortOnboardingIssues(issues []dto.OnboardingSkinIssue, userConcerns []string, modelOrder map[string]int) {
	if len(issues) < 2 {
		return
	}
	userPick := userSelectedIssueIDSet(userConcerns)
	sort.SliceStable(issues, func(i, j int) bool {
		li := onboardingIssueLevelRank(issues[i].Level)
		lj := onboardingIssueLevelRank(issues[j].Level)
		if li != lj {
			return li > lj
		}
		_, ui := userPick[issues[i].ID]
		_, uj := userPick[issues[j].ID]
		if ui != uj {
			return ui && !uj
		}
		oi, oki := modelOrder[issues[i].ID]
		oj, okj := modelOrder[issues[j].ID]
		if oki && okj && oi != oj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return false
	})
}

func logOnboardingIssuesAutofilled(autofilledIDs []string, oilyRaised bool) {
	if len(autofilledIDs) == 0 && !oilyRaised {
		return
	}
	slog.Info("onboarding_issues_autofilled", "ids", autofilledIDs, "oily_raised", oilyRaised)
}

func visionIssueIDsMissingFromList(concernTypes, concerns []string, issues []dto.OnboardingSkinIssue) []string {
	want := map[string]struct{}{}
	addSignal := func(signal string) {
		switch normLower(strings.TrimSpace(signal)) {
		case "pih", "hyperpigmentation":
			want["dark_spots"] = struct{}{}
		case "large_pores":
			want["large_pores"] = struct{}{}
		case "redness", "redness_irritation":
			want["redness"] = struct{}{}
		case "uneven_texture", "texture", "rough_texture":
			want["texture"] = struct{}{}
		}
	}
	for _, ct := range concernTypes {
		addSignal(ct)
	}
	for _, c := range concerns {
		addSignal(c)
	}
	if len(want) == 0 {
		return nil
	}
	have := map[string]struct{}{}
	for _, iss := range issues {
		have[iss.ID] = struct{}{}
	}
	var missing []string
	for id := range want {
		if _, ok := have[id]; !ok {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	return missing
}

func normalizeOnboardingIssuesFromModel(raw []onboardingIssueRaw, locale string) []dto.OnboardingSkinIssue {
	out := make([]dto.OnboardingSkinIssue, 0, len(raw))
	if len(raw) == 0 {
		return out
	}
	seen := map[string]struct{}{}
	for i := range raw {
		r := raw[i]
		id := normLower(strings.TrimSpace(r.ID))
		if _, ok := allowedOnboardingIssueIDs[id]; !ok {
			id = MapConcernTypeToOnboardingIssueID(r.ID)
		}
		if id == "" {
			continue
		}
		if _, ok := allowedOnboardingIssueIDs[id]; !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		level := normLower(strings.TrimSpace(r.Level))
		if level == "" {
			level = "mild"
		}
		if level == SeverityDense {
			level = "marked"
		}
		if _, ok := allowedOnboardingIssueLevels[level]; !ok {
			continue
		}
		zones := normalizeOnboardingIssueZones(r.Zones)
		why := scrubOnboardingUserText(strings.TrimSpace(r.Why), locale)
		if why == "" {
			continue
		}
		if utf8.RuneCountInString(why) > maxOnboardingIssueWhyRunes {
			why = trimRunes(why, maxOnboardingIssueWhyRunes)
		}
		item := dto.OnboardingSkinIssue{
			ID: id, Level: level, Zones: zones, Why: why,
			Use:   scrubOnboardingIssueItems(r.Use, locale),
			Avoid: scrubOnboardingIssueItems(r.Avoid, locale),
		}
		if id == "dark_spots" {
			applyDarkSpotsKindToIssue(&item, r.Kind, locale)
		}
		out = append(out, item)
	}
	return out
}

// MapConcernTypeToOnboardingIssueID maps one vision concern_types entry to an issue id.
func MapConcernTypeToOnboardingIssueID(concernType string) string {
	return concernTypeToOnboardingIssueID[normLower(concernType)]
}

func normalizeOnboardingIssueZones(raw []string) []string {
	out := make([]string, 0, len(raw))
	if len(raw) == 0 {
		return out
	}
	seen := map[string]struct{}{}
	add := func(id string) {
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, z := range raw {
		for _, id := range issueZoneIDsFromLabel(z) {
			add(id)
		}
	}
	return out
}

func issueZoneIDsFromLabel(label string) []string {
	label = strings.TrimSpace(label)
	if label == "" {
		return nil
	}
	if id := exactOnboardingIssueZoneID(label); id != "" {
		return []string{id}
	}
	var out []string
	for _, part := range splitIssueZonePrimaryParts(label) {
		if id := exactOnboardingIssueZoneID(part); id != "" {
			out = append(out, id)
			continue
		}
		for _, sub := range splitIssueZoneSecondaryParts(part) {
			if id := exactOnboardingIssueZoneID(sub); id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}

// splitIssueZonePrimaryParts splits combined region labels (before hyphen/chữ T compound parsing).
func splitIssueZonePrimaryParts(label string) []string {
	s := strings.TrimSpace(label)
	if s == "" {
		return nil
	}
	repl := strings.NewReplacer(" và ", "|", " and ", "|", ",", "|", "/", "|", " & ", "|")
	s = repl.Replace(s)
	var parts []string
	for _, p := range strings.Split(s, "|") {
		p = strings.TrimSpace(p)
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

func splitIssueZoneSecondaryParts(part string) []string {
	s := strings.TrimSpace(part)
	if s == "" {
		return nil
	}
	repl := strings.NewReplacer("–", "|", "-", "|")
	s = repl.Replace(s)
	var parts []string
	for _, p := range strings.Split(s, "|") {
		p = strings.TrimSpace(p)
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

func exactOnboardingIssueZoneID(label string) string {
	s := strings.TrimSpace(label)
	s = strings.NewReplacer("–", " ", "-", " ", "/", " ", ",", " ").Replace(s)
	n := normalizeConcernLabel(s)
	if id, ok := regionAliases[n]; ok {
		return id
	}
	raw := normLower(s)
	if _, ok := allowedOnboardingIssueZones[raw]; ok {
		return raw
	}
	return ""
}

func scrubOnboardingIssueItems(items []string, locale string) []string {
	out := make([]string, 0, maxOnboardingIssueListItems)
	if len(items) == 0 {
		return out
	}
	for _, s := range items {
		if len(out) >= maxOnboardingIssueListItems {
			break
		}
		s = scrubOnboardingListItemText(strings.TrimSpace(s), locale)
		if s == "" {
			continue
		}
		if !onboardingListItemHasRetinolCaveat(s) && utf8.RuneCountInString(s) > maxOnboardingIssueItemRunes {
			s = trimRunes(s, maxOnboardingIssueItemRunes)
		}
		out = append(out, s)
	}
	return out
}

func scrubOnboardingUserText(s, locale string) string {
	return scrubOnboardingText(s, locale, false)
}

func scrubOnboardingListItemText(s, locale string) string {
	return scrubOnboardingText(s, locale, true)
}

func scrubOnboardingText(s, locale string, listItem bool) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = scrubBrandMentionsFromOnboardingLine(s, locale, listItem)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	banned := []string{"hàng rào", "hang rao", "kỵ nhau", "ky nhau"}
	for _, b := range banned {
		if strings.Contains(low, b) {
			return ""
		}
	}
	if containsWholeWordFold(s, "beta") {
		return ""
	}
	s = replaceOnboardingPronouns(s)
	if strings.EqualFold(locale, "vi") {
		s = replaceWholeWordFold(s, "routine", "các bước chăm da")
		s = scrubOnboardingMiliaTerm(s, locale)
	}
	return strings.TrimSpace(s)
}

// knownOnboardingBrandNames — whole-word brand scrub (not catalog product titles).
var knownOnboardingBrandNames = []string{
	"Paula's Choice", "Paulas Choice",
	"innisfree", "Innisfree",
	"La Roche-Posay", "La Roche Posay", "Laroche Posay",
	"CeraVe", "Cetaphil",
	"The Ordinary",
	"Bioderma", "Some By Mi", "SomebyMi",
	"Cocoon Vietnam",
	"Klairs", "Senka", "Hada Labo", "HadaLabo",
	"Cosrx", "COSRX", "Neutrogena", "Vichy", "Avene", "Avène",
	"Skin1004", "Torriden", "Anua", "Beauty of Joseon",
}

var onboardingBrandNamesVietnameseOnly = []string{
	"Cocoon",
}

func scrubBrandMentionsFromOnboardingLine(line, locale string, listItem bool) string {
	line = strings.TrimSpace(line)
	if line == "" {
		return ""
	}
	brands := onboardingBrandNamesForLocale(locale)
	if onboardingLineContainsAnyBrand(line, brands) {
		if listItem {
			return ""
		}
		return strings.TrimSpace(dropBrandSentencesFromProse(line, brands))
	}
	return line
}

func onboardingBrandNamesForLocale(locale string) []string {
	brands := append([]string(nil), knownOnboardingBrandNames...)
	if strings.EqualFold(locale, "vi") {
		brands = append(brands, onboardingBrandNamesVietnameseOnly...)
	}
	if rows, err := loadAffiliateCatalog(); err == nil {
		for _, e := range rows {
			b := strings.TrimSpace(e.Brand)
			if len(b) >= 3 {
				brands = append(brands, b)
			}
		}
	}
	return brands
}

func onboardingLineContainsAnyBrand(line string, brands []string) bool {
	for _, brand := range brands {
		if containsWholeWordFold(line, brand) {
			return true
		}
	}
	return false
}

func dropBrandSentencesFromProse(line string, brands []string) string {
	var b strings.Builder
	for _, sp := range splitOnboardingSentenceSpans(line) {
		chunk := line[sp[0]:sp[1]]
		if strings.TrimSpace(chunk) == "" {
			continue
		}
		if onboardingLineContainsAnyBrand(chunk, brands) {
			continue
		}
		b.WriteString(chunk)
	}
	return strings.TrimSpace(b.String())
}

// splitOnboardingSentenceSpans returns [start,end) byte spans in s (original spacing preserved).
func splitOnboardingSentenceSpans(s string) [][2]int {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var spans [][2]int
	start := 0
	for i := 0; i < len(s); {
		switch s[i] {
		case ';':
			spans = append(spans, [2]int{start, i + 1})
			i++
			start = i
			continue
		case '!', '?', '\n':
			spans = append(spans, [2]int{start, i + 1})
			i++
			start = i
			continue
		case '.':
			if isDecimalPointAt(s, i) || inEllipsisRun(s, i) || isDotInVVAbbrevAt(s, i) || isHonorificAbbrevDotAt(s, i) {
				i++
				continue
			}
			spans = append(spans, [2]int{start, i + 1})
			i++
			start = i
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		i += sz
	}
	if start < len(s) {
		spans = append(spans, [2]int{start, len(s)})
	}
	return spans
}

func isDecimalPointAt(s string, dotIdx int) bool {
	if dotIdx <= 0 || !isASCIIDigit(s[dotIdx-1]) {
		return false
	}
	j := dotIdx + 1
	for j < len(s) && isASCIIDigit(s[j]) {
		j++
	}
	return j > dotIdx+1
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func inEllipsisRun(s string, dotIdx int) bool {
	if s[dotIdx] != '.' {
		return false
	}
	start := dotIdx
	for start > 0 && s[start-1] == '.' {
		start--
	}
	end := dotIdx
	for end+1 < len(s) && s[end+1] == '.' {
		end++
	}
	return end-start+1 >= 3
}

func isHonorificAbbrevDotAt(s string, dotIdx int) bool {
	if dotIdx <= 0 || dotIdx >= len(s) || s[dotIdx] != '.' {
		return false
	}
	word := wordBeforeByteIndex(s, dotIdx)
	switch strings.ToLower(word) {
	case "dr", "ts", "bs", "mr", "ms", "mrs", "pgs", "ths":
		return true
	default:
		return false
	}
}

func wordBeforeByteIndex(s string, idx int) string {
	if idx <= 0 {
		return ""
	}
	end := idx
	start := end
	for start > 0 {
		r, sz := utf8.DecodeLastRuneInString(s[:start])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			break
		}
		start -= sz
	}
	return s[start:end]
}

func isDotInVVAbbrevAt(s string, dotIdx int) bool {
	if dotIdx <= 0 || dotIdx+1 >= len(s) {
		return false
	}
	lo := strings.ToLower(s)
	// Only the first dot in "v.v." — the closing dot ends the sentence span.
	if lo[dotIdx-1] == 'v' && lo[dotIdx] == '.' && lo[dotIdx+1] == 'v' {
		return true
	}
	return false
}

func containsWholeWordFold(s, word string) bool {
	return indexWholeWordFold(s, word) >= 0
}

func indexWholeWordFold(s, word string) int {
	for i := 0; i < len(s); {
		if _, ok := atWholeWordFold(s, i, word); ok {
			return i
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		i += sz
	}
	return -1
}

func replaceWholeWordFold(s, word, repl string) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		if end, ok := atWholeWordFold(s, i, word); ok {
			b.WriteString(repl)
			i = end
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		b.WriteRune(r)
		i += sz
	}
	return b.String()
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func countWords(s string) int {
	if strings.TrimSpace(s) == "" {
		return 0
	}
	return len(strings.Fields(s))
}

func removeWholeWordsFold(s, word string) string {
	if word == "" {
		return s
	}
	var b strings.Builder
	i := 0
	for i < len(s) {
		if end, ok := atWholeWordFold(s, i, word); ok {
			j := end
			for j < len(s) {
				r, _ := utf8.DecodeRuneInString(s[j:])
				if !unicode.IsSpace(r) {
					break
				}
				_, sz := utf8.DecodeRuneInString(s[j:])
				j += sz
			}
			if b.Len() > 0 {
				last, _ := utf8.DecodeLastRuneInString(b.String())
				if last != 0 && !unicode.IsSpace(last) {
					b.WriteByte(' ')
				}
			}
			i = j
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		b.WriteRune(r)
		i += sz
	}
	return b.String()
}

func atWholeWordFold(s string, i int, word string) (end int, ok bool) {
	if i >= len(s) {
		return 0, false
	}
	j := i
	for _, wr := range word {
		if j >= len(s) {
			return 0, false
		}
		sr, sz := utf8.DecodeRuneInString(s[j:])
		if unicode.ToLower(sr) != unicode.ToLower(wr) {
			return 0, false
		}
		j += sz
	}
	if i > 0 {
		if r, _ := utf8.DecodeLastRuneInString(s[:i]); unicode.IsLetter(r) || unicode.IsDigit(r) {
			return 0, false
		}
	}
	if j < len(s) {
		if r, _ := utf8.DecodeRuneInString(s[j:]); unicode.IsLetter(r) || unicode.IsDigit(r) {
			return 0, false
		}
	}
	return j, true
}

func replaceOnboardingPronouns(s string) string {
	s = replaceOnboardingPronounWord(s, "mày", "bạn")
	s = replaceOnboardingPronounWord(s, "tao", "mình")
	return s
}

func replaceOnboardingPronounWord(s, old, new string) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		if end, ok := atWholeWordFold(s, i, old); ok {
			rep := new
			if isAllCapsWordAt(s, i, end) {
				rep = strings.ToUpper(new)
			} else if shouldCapitalizeReplacement(s, i) {
				rep = capitalizeFirst(rep)
			}
			b.WriteString(rep)
			i = end
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		b.WriteRune(r)
		i += sz
	}
	return b.String()
}

func isAllCapsWordAt(s string, start, end int) bool {
	for _, r := range s[start:end] {
		if unicode.IsLetter(r) && !unicode.IsUpper(r) {
			return false
		}
	}
	return true
}

func shouldCapitalizeReplacement(s string, start int) bool {
	if start == 0 {
		return true
	}
	prefix := strings.TrimSpace(s[:start])
	if prefix == "" {
		return true
	}
	last := rune(0)
	for _, r := range prefix {
		last = r
	}
	return last == '.' || last == '!' || last == '?' || last == '\n'
}

func trimRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	n := 0
	for i := range s {
		if n >= max {
			return strings.TrimSpace(s[:i])
		}
		n++
	}
	return s
}

func alignOnboardingSummaryWithIssues(summary string, issues []dto.OnboardingSkinIssue, locale string, photoSufficient bool, insufficientPhotoTips []string) string {
	if !photoSufficient {
		return insufficientPhotoOnboardingSummary(locale, insufficientPhotoTips)
	}
	summary = strings.TrimSpace(summary)
	if summary == "" && len(issues) == 0 {
		return neutralEmptyOnboardingSummary(locale)
	}
	if len(issues) == 0 {
		if summary == "" {
			return summary
		}
		if len(issueIDsAffirmativelyMentionedInOnboardingSummary(summary, locale)) > 0 {
			return neutralEmptyOnboardingSummary(locale)
		}
		return summary
	}
	alignIssues := onboardingIssuesForSummaryAlignment(issues)
	if len(alignIssues) == 0 {
		return summary
	}
	if summary == "" {
		return deterministicOnboardingSummaryFromIssues(issues, locale)
	}
	filtered := filterOnboardingSummarySentences(summary, issues, alignIssues, locale)
	if filtered == "" || !onboardingSummaryMatchesIssues(filtered, issues, alignIssues, locale) {
		return deterministicOnboardingSummaryFromIssues(issues, locale)
	}
	return filtered
}

func filterOnboardingSummarySentences(summary string, allIssues, _ []dto.OnboardingSkinIssue, locale string) string {
	sents := splitOnboardingSummarySentences(summary)
	if len(sents) == 0 {
		return strings.TrimSpace(summary)
	}
	kept := make([]string, 0, len(sents))
	for _, sent := range sents {
		if onboardingSummarySentenceContradictsTiles(sent, allIssues, locale) {
			continue
		}
		if onboardingSummarySentenceMentionsIssueOutsideTiles(sent, allIssues, locale) {
			continue
		}
		kept = append(kept, sent)
	}
	return joinOnboardingSummarySentences(kept)
}

func splitOnboardingSummarySentences(summary string) []string {
	summary = strings.ReplaceAll(summary, "\r\n", "\n")
	var out []string
	var b strings.Builder
	rs := []rune(summary)
	flush := func() {
		if seg := strings.TrimSpace(b.String()); seg != "" {
			out = append(out, seg)
		}
		b.Reset()
	}
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == '\n' {
			flush()
			continue
		}
		if r != '.' && r != '!' && r != '?' {
			b.WriteRune(r)
			continue
		}
		if r == '.' && i > 0 && i+1 < len(rs) && unicode.IsDigit(rs[i-1]) && unicode.IsDigit(rs[i+1]) {
			b.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return out
}

func joinOnboardingSummarySentences(sents []string) string {
	parts := make([]string, 0, len(sents))
	for _, s := range sents {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "!") && !strings.HasSuffix(s, "?") {
			s += "."
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

func onboardingSummarySentenceContradictsTiles(sentence string, issues []dto.OnboardingSkinIssue, locale string) bool {
	if sentence == "" || len(issues) == 0 {
		return false
	}
	tileIDs := onboardingTileIssueIDSet(issues)
	clauses := splitOnboardingSummaryClauses(sentence, locale)
	if len(clauses) == 0 {
		clauses = []string{sentence}
	}
	negated := map[string]struct{}{}
	affirmed := map[string]struct{}{}
	for _, clause := range clauses {
		clauseNeg, clauseAff := issueMentionPolarityInClause(clause, locale)
		for id := range clauseNeg {
			negated[id] = struct{}{}
		}
		for id := range clauseAff {
			affirmed[id] = struct{}{}
		}
	}
	for id := range tileIDs {
		if _, n := negated[id]; !n {
			continue
		}
		if _, a := affirmed[id]; a {
			continue
		}
		return true
	}
	return false
}

var (
	onboardingClauseSplitPunctRE    = regexp.MustCompile(`[,;:]`)
	onboardingClauseSplitContrastRE = regexp.MustCompile(`(?i)\s+(?:nhưng|mà|tuy|song|but|while|although)\s+`)
	onboardingClauseSplitConViRE    = regexp.MustCompile(`(?i)\s+còn\s+`)
	onboardingClauseSplitAffAndViRE = regexp.MustCompile(`(?i)\s+và\s+`)
	onboardingClauseSplitAffAndEnRE = regexp.MustCompile(`(?i)\s+and\s+`)
)

func splitOnboardingSummaryClauses(sentence, locale string) []string {
	sentence = strings.TrimSpace(sentence)
	if sentence == "" {
		return nil
	}
	return splitOnboardingSummaryClausesRecursive(sentence, locale)
}

func splitOnboardingSummaryClausesRecursive(sentence, locale string) []string {
	sentence = strings.TrimSpace(sentence)
	if sentence == "" {
		return nil
	}
	idx, sepLen := earliestOnboardingClauseSplit(sentence, locale)
	if idx < 0 {
		return []string{sentence}
	}
	left := strings.TrimSpace(sentence[:idx])
	right := strings.TrimSpace(sentence[idx+sepLen:])
	var out []string
	out = append(out, splitOnboardingSummaryClausesRecursive(left, locale)...)
	out = append(out, splitOnboardingSummaryClausesRecursive(right, locale)...)
	return out
}

func earliestOnboardingClauseSplit(sentence, locale string) (index, length int) {
	best, bestLen := -1, 0
	record := func(i, l int) {
		if i < 0 {
			return
		}
		if best < 0 || i < best {
			best, bestLen = i, l
		}
	}
	lower := strings.ToLower(sentence)
	for _, m := range onboardingClauseSplitPunctRE.FindAllStringIndex(sentence, -1) {
		record(m[0], m[1]-m[0])
	}
	for _, m := range onboardingClauseSplitContrastRE.FindAllStringIndex(sentence, -1) {
		record(m[0], m[1]-m[0])
	}
	for _, m := range onboardingClauseSplitConViRE.FindAllStringIndex(lower, -1) {
		if viConPrecededByNegationWord(lower[:m[0]]) {
			continue
		}
		record(m[0], m[1]-m[0])
	}
	aff := onboardingAffirmativeClauseMarkers(locale)
	var andRE *regexp.Regexp
	if strings.EqualFold(locale, "en") {
		andRE = onboardingClauseSplitAffAndEnRE
	} else {
		andRE = onboardingClauseSplitAffAndViRE
	}
	for _, m := range andRE.FindAllStringSubmatchIndex(lower, -1) {
		after := strings.TrimSpace(lower[m[1]:])
		word := firstTokenLower(after)
		if _, ok := aff[word]; ok {
			record(m[0], m[1]-m[0])
		}
	}
	return best, bestLen
}

var onboardingVINegationWordBeforeCon = map[string]struct{}{
	"không": {}, "chưa": {}, "chẳng": {}, "chả": {}, "hổng": {}, "hông": {}, "ko": {}, "đâu": {}, "hề": {},
}

func viNegationWordBeforeCon(tok string) bool {
	_, ok := onboardingVINegationWordBeforeCon[tok]
	return ok
}

func viConPrecededByNegationWord(before string) bool {
	toks := tokenizeForSummaryMatch(before)
	if len(toks) == 0 {
		return false
	}
	return viNegationWordBeforeCon(toks[len(toks)-1])
}

func firstTokenLower(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	tok := tokenizeForSummaryMatch(s)
	if len(tok) == 0 {
		return ""
	}
	return tok[0]
}

func onboardingAffirmativeClauseMarkers(locale string) map[string]struct{} {
	if strings.EqualFold(locale, "en") {
		return map[string]struct{}{
			"has": {}, "shows": {}, "there": {},
		}
	}
	return map[string]struct{}{
		"có": {}, "bị": {}, "hơi": {}, "thấy": {}, "trông": {}, "lại": {},
	}
}

func issueMentionPolarityInClause(clause, locale string) (negated, affirmed map[string]struct{}) {
	negated = map[string]struct{}{}
	affirmed = map[string]struct{}{}
	tokens := tokenizeForSummaryMatch(clause)
	if len(tokens) == 0 {
		return negated, affirmed
	}
	mask := issueNamePhraseTokenMask(tokens, locale)
	scopes := negationScopeRangesInClause(tokens, locale, mask)
	mentions := issueMentionSpansInTokens(tokens, locale)
	sort.Slice(mentions, func(i, j int) bool { return mentions[i].start < mentions[j].start })
	for _, m := range mentions {
		if mentionPolarityNegated(tokens, m, locale, mask, scopes) {
			negated[m.id] = struct{}{}
		} else {
			affirmed[m.id] = struct{}{}
		}
	}
	return negated, affirmed
}

func mentionPolarityNegated(tokens []string, m summaryIssueMention, locale string, mask []bool, scopes [][2]int) bool {
	if preIssueClearanceBefore(tokens, m, locale) {
		return true
	}
	if postIssueNegationAfter(tokens, m, locale) {
		return true
	}
	for _, rg := range scopes {
		if m.start >= rg[0] && m.start < rg[1] {
			return true
		}
	}
	return false
}

func negationScopeRangesInClause(tokens []string, locale string, mask []bool) [][2]int {
	var ranges [][2]int
	i := 0
	for i < len(tokens) {
		if i < len(mask) && mask[i] {
			i++
			continue
		}
		plen, ok := negationScopeStartAt(tokens, i, locale, mask)
		if !ok {
			i++
			continue
		}
		scopeBegin := i + plen
		end := len(tokens)
		for j := scopeBegin; j < len(tokens); j++ {
			if scopeEndsAtToken(tokens, j, locale, mask) {
				end = j
				break
			}
		}
		if scopeBegin < end {
			ranges = append(ranges, [2]int{scopeBegin, end})
		}
		i = scopeBegin
	}
	return ranges
}

func scopeEndsAtToken(tokens []string, j int, locale string, mask []bool) bool {
	if j < len(mask) && mask[j] {
		return false
	}
	if strings.EqualFold(locale, "en") {
		switch tokens[j] {
		case "but", "while", "although":
			return true
		}
	} else {
		switch tokens[j] {
		case "nhưng", "mà", "tuy", "song":
			return true
		case "còn":
			if j > 0 && viNegationWordBeforeCon(tokens[j-1]) {
				return false
			}
			return true
		}
	}
	tok := tokens[j]
	if tok == "và" || tok == "and" {
		if j+1 < len(tokens) {
			if _, ok := onboardingAffirmativeClauseMarkers(locale)[tokens[j+1]]; ok {
				return true
			}
		}
	}
	return false
}

func negationScopeStartAt(tokens []string, i int, locale string, mask []bool) (length int, ok bool) {
	if i < len(mask) && mask[i] {
		return 0, false
	}
	if strings.EqualFold(locale, "en") {
		return negationScopeStartAtEN(tokens, i)
	}
	return negationScopeStartAtVI(tokens, i)
}

func negationScopeStartAtVI(tokens []string, i int) (int, bool) {
	phrases := []string{
		"không hề", "không thấy", "không có",
	}
	for _, p := range phrases {
		if plen, ok := phraseTokenMatchAt(tokens, i, p); ok {
			return plen, true
		}
	}
	if i+1 < len(tokens) && tokens[i+1] == "còn" && viNegationWordBeforeCon(tokens[i]) {
		return 2, true
	}
	if i+1 < len(tokens) && tokens[i] == "đâu" && tokens[i+1] == "có" {
		return 2, true
	}
	switch tokens[i] {
	case "không", "chẳng", "chả", "chưa", "hề", "ko", "hổng", "hông":
		return 1, true
	}
	return 0, false
}

func negationScopeStartAtEN(tokens []string, i int) (int, bool) {
	if plen, ok := phraseTokenMatchAt(tokens, i, "no signs of"); ok {
		return plen, true
	}
	if plen, ok := phraseTokenMatchAt(tokens, i, "no sign of"); ok {
		return plen, true
	}
	tok := tokens[i]
	switch tok {
	case "no", "not", "none", "never", "without":
		return 1, true
	}
	if strings.HasSuffix(tok, "n't") || strings.HasSuffix(tok, "-free") {
		return 1, true
	}
	if tok == "free" && i+1 < len(tokens) && tokens[i+1] == "of" {
		return 2, true
	}
	if tok == "clear" && i+1 < len(tokens) && tokens[i+1] == "of" {
		return 2, true
	}
	return 0, false
}

func phraseTokenMatchAt(tokens []string, i int, phrase string) (int, bool) {
	pt := tokenizeForSummaryMatch(phrase)
	if len(pt) == 0 || i+len(pt) > len(tokens) {
		return 0, false
	}
	for j := range pt {
		if tokens[i+j] != pt[j] {
			return 0, false
		}
	}
	return len(pt), true
}

func preIssueClearanceBefore(tokens []string, m summaryIssueMention, locale string) bool {
	from := m.start - 3
	if from < 0 {
		from = 0
	}
	for j := from; j < m.start; j++ {
		if sachClearanceAdjacentBeforeIssue(tokens, j, m) {
			return true
		}
		if _, ok := postIssueNonSachClearancePhraseAt(tokens, j, locale); ok {
			return true
		}
	}
	return false
}

func postIssueNegationAfter(tokens []string, m summaryIssueMention, locale string) bool {
	start := m.start + m.width
	for j := start; j < len(tokens); j++ {
		if sachClearanceAdjacentAfterIssue(tokens, j, m) {
			return true
		}
		if _, ok := postIssueNonSachClearancePhraseAt(tokens, j, locale); ok {
			return true
		}
	}
	return false
}

func sachClearanceAdjacentAfterIssue(tokens []string, j int, m summaryIssueMention) bool {
	start := m.start + m.width
	if tokens[j] != "sạch" {
		return false
	}
	if j != start && !(j == start+1 && tokens[start] == "đã") {
		return false
	}
	if j > 0 && tokens[j-1] == "rửa" {
		return false
	}
	if j > 0 && tokens[j-1] == "da" {
		return false
	}
	return true
}

func sachClearanceAdjacentBeforeIssue(tokens []string, j int, m summaryIssueMention) bool {
	return tokens[j] == "sạch" && j == m.start-1
}

func postIssueNonSachClearancePhraseAt(tokens []string, i int, locale string) (int, bool) {
	if strings.EqualFold(locale, "en") {
		switch tokens[i] {
		case "gone", "cleared":
			return 1, true
		}
		return 0, false
	}
	phrases := []string{
		"đã hết", "không còn", "đã lặn", "đã khỏi",
	}
	for _, p := range phrases {
		if plen, ok := phraseTokenMatchAt(tokens, i, p); ok {
			return plen, true
		}
	}
	switch tokens[i] {
	case "hết", "lặn":
		return 1, true
	}
	return 0, false
}

func onboardingSummarySentenceMentionsIssueOutsideTiles(sentence string, issues []dto.OnboardingSkinIssue, locale string) bool {
	if sentence == "" || len(issues) == 0 {
		return false
	}
	mentioned := issueIDsAffirmativelyMentionedInSummary(sentence, locale)
	mentioned = reconcileMentionedWithIssueList(mentioned, issues, sentence, locale)
	if len(mentioned) == 0 {
		return false
	}
	for id := range mentioned {
		if issueListContainsID(issues, id) {
			return false
		}
	}
	return true
}

func issueIDsAffirmativelyMentionedInOnboardingSummary(summary, locale string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, sent := range splitOnboardingSummarySentences(summary) {
		for id := range issueIDsAffirmativelyMentionedInSummary(sent, locale) {
			out[id] = struct{}{}
		}
	}
	if len(out) == 0 && strings.TrimSpace(summary) != "" {
		return issueIDsAffirmativelyMentionedInSummary(summary, locale)
	}
	return out
}

func issueIDsAffirmativelyMentionedInSummary(sentence, locale string) map[string]struct{} {
	out := make(map[string]struct{})
	clauses := splitOnboardingSummaryClauses(sentence, locale)
	if len(clauses) == 0 {
		clauses = []string{sentence}
	}
	for _, clause := range clauses {
		_, aff := issueMentionPolarityInClause(clause, locale)
		for id := range aff {
			out[id] = struct{}{}
		}
	}
	return out
}

func onboardingTileIssueIDSet(issues []dto.OnboardingSkinIssue) map[string]struct{} {
	out := make(map[string]struct{}, len(issues))
	for _, iss := range issues {
		out[iss.ID] = struct{}{}
	}
	return out
}

type summaryIssueMention struct {
	start, width int
	id           string
}

func issueMentionSpansInTokens(tokens []string, locale string) []summaryIssueMention {
	if len(tokens) == 0 {
		return nil
	}
	var spans []summaryIssueMention
	for _, rule := range issuePhraseRules(locale) {
		if start, width, ok := phraseTokenSpanMatch(tokens, rule.phrase, locale); ok {
			spans = append(spans, summaryIssueMention{start: start, width: width, id: rule.id})
		}
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].width != spans[j].width {
			return spans[i].width > spans[j].width
		}
		return spans[i].start < spans[j].start
	})
	used := make([]bool, len(tokens))
	var mentions []summaryIssueMention
	for _, sp := range spans {
		if spanOverlapsUsed(used, sp.start, sp.width) {
			continue
		}
		for k := sp.start; k < sp.start+sp.width; k++ {
			used[k] = true
		}
		mentions = append(mentions, sp)
	}
	for i, tok := range tokens {
		if used[i] {
			continue
		}
		for id, keywords := range singleTokenIssueKeywords(locale) {
			if !summaryTokenMatchesKeywords(tok, keywords, locale) {
				continue
			}
			if id == "acne" && summaryTokenIsDarkSpotMarker(tokens, i) {
				continue
			}
			if id == "fine_lines" && tok == "outline" {
				continue
			}
			mentions = append(mentions, summaryIssueMention{start: i, width: 1, id: id})
			used[i] = true
			break
		}
	}
	return mentions
}

func issueNamePhraseTokenMask(tokens []string, locale string) []bool {
	mask := make([]bool, len(tokens))
	if strings.EqualFold(locale, "en") {
		return mask
	}
	for _, phrase := range onboardingVIIssuePhrasesThatAreNamesNotNegation {
		pt := tokenizeForSummaryMatch(phrase)
		if len(pt) == 0 {
			continue
		}
	outer:
		for i := 0; i <= len(tokens)-len(pt); i++ {
			for j := range pt {
				if tokens[i+j] != pt[j] {
					continue outer
				}
			}
			for k := i; k < i+len(pt); k++ {
				mask[k] = true
			}
		}
	}
	return mask
}

var onboardingVIIssuePhrasesThatAreNamesNotNegation = []string{
	"không mịn màng",
	"không mịn đều",
	"không đều màu",
	"không mịn",
	"chưa mịn",
}

func onboardingIssuesForSummaryAlignment(issues []dto.OnboardingSkinIssue) []dto.OnboardingSkinIssue {
	out := make([]dto.OnboardingSkinIssue, 0, len(issues))
	for _, iss := range issues {
		if !iss.AutoFilled {
			out = append(out, iss)
		}
	}
	if len(out) > 0 {
		return out
	}
	return issues
}

func neutralEmptyOnboardingSummary(locale string) string {
	if strings.EqualFold(locale, "en") {
		return "No clear concern stood out on this photo."
	}
	return "Bé Da chưa thấy vấn đề nổi bật trên ảnh này."
}

func insufficientPhotoLeadSentence(locale string) string {
	if strings.EqualFold(strings.TrimSpace(locale), "en") {
		return "This photo isn't clear enough to read your skin."
	}
	return "Ảnh chưa đủ rõ để đọc da."
}

func firstInsufficientPhotoTip(locale string, tips []string) string {
	if len(tips) > 0 {
		if tip := strings.TrimSpace(tips[0]); tip != "" {
			return tip
		}
	}
	fallback := onboardingPhotoQualityTips(locale, true)
	if len(fallback) > 0 {
		return strings.TrimSpace(fallback[0])
	}
	return ""
}

func insufficientPhotoOnboardingSummary(locale string, photoTips []string) string {
	lead := insufficientPhotoLeadSentence(locale)
	tip := firstInsufficientPhotoTip(locale, photoTips)
	return joinInsufficientPhotoLeadAndTip(lead, tip)
}

func joinInsufficientPhotoLeadAndTip(lead, tip string) string {
	if strings.TrimSpace(tip) == "" {
		return lead
	}
	return lead + " " + strings.TrimSpace(tip)
}

func insufficientPhotoOnboardingCoachingNotes(locale string, tips []string) string {
	tip := ""
	if len(tips) > 0 {
		tip = strings.TrimSpace(tips[0])
	}
	if tip == "" {
		fallback := onboardingPhotoQualityTips(locale, true)
		if len(fallback) > 0 {
			tip = fallback[0]
		}
	}
	if strings.EqualFold(locale, "en") {
		line := "This photo is not clear enough for Bé Da to read your skin."
		if tip != "" {
			line += " " + tip
		}
		return line + " Once you share a clearer photo, Bé Da can suggest gentle next steps."
	}
	line := "Ảnh này chưa đủ rõ để Bé Da đọc da của bạn."
	if tip != "" {
		line += " " + tip
	}
	return line + " Khi bạn gửi ảnh rõ hơn, Bé Da sẽ gợi ý hướng chăm sóc phù hợp."
}

func scrubInsufficientOnboardingAnalyzeResponse(out *dto.OnboardingSkinAnalyzeResponse, locale string) {
	if out == nil {
		return
	}
	out.Concerns = []string{}
	out.ConcernTypes = []string{}
	out.PrimaryRegions = []string{}
	out.MainConcerns = []string{}
	out.VisualObservations = []string{}
	out.Issues = []dto.OnboardingSkinIssue{}
	out.ClarifyQuestions = []string{}
	out.ProductGuidance = []dto.ProductGuidanceItem{}
	out.ProductSuggestions = []dto.ProductSuggestion{}

	out.SeverityLevel = ""
	out.Phase = ""
	out.DetailedObservations = ""
	out.SkinTone = ""
	out.MorphologyGroup = ""
	out.GroupConfidence = ""

	out.SkinObservations = nil
	out.NeedsMoreInfo = false

	out.SkinTypeGuess = "prefer_not"
	out.UndertoneGuess = "prefer_not"
	out.SuggestedGoal = "unsure"
	out.BarrierSignal = "unclear"
	if out.Confidence > 0.4 {
		out.Confidence = 0.4
	}

	out.CoachingNotes = insufficientPhotoOnboardingCoachingNotes(locale, out.PhotoQuality.Tips)
}

func onboardingSummaryMatchesIssues(summary string, allIssues, alignIssues []dto.OnboardingSkinIssue, locale string) bool {
	if summary == "" || len(allIssues) == 0 || len(alignIssues) == 0 {
		return false
	}
	mentioned := issueIDsAffirmativelyMentionedInOnboardingSummary(summary, locale)
	mentioned = reconcileMentionedWithIssueList(mentioned, allIssues, summary, locale)
	if _, ok := mentioned[alignIssues[0].ID]; !ok {
		return false
	}
	return issueMentionOrderMatchesIssues(summary, alignIssues, locale)
}

func issueMentionOrderMatchesIssues(summary string, issues []dto.OnboardingSkinIssue, locale string) bool {
	if len(issues) < 2 {
		return true
	}
	positions := issueFirstMentionTokenIndex(summary, locale)
	last := -1
	for _, iss := range issues {
		pos, ok := positions[iss.ID]
		if !ok {
			continue
		}
		if pos < last {
			return false
		}
		last = pos
	}
	return true
}

func issueFirstMentionTokenIndex(summary, locale string) map[string]int {
	tokens := tokenizeForSummaryMatch(summary)
	if len(tokens) == 0 {
		return map[string]int{}
	}
	var spans []phraseTokenSpan
	for _, rule := range issuePhraseRules(locale) {
		if start, width, ok := phraseTokenSpanMatch(tokens, rule.phrase, locale); ok {
			spans = append(spans, phraseTokenSpan{start: start, width: width, id: rule.id})
		}
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].width != spans[j].width {
			return spans[i].width > spans[j].width
		}
		return spans[i].start < spans[j].start
	})
	used := make([]bool, len(tokens))
	out := map[string]int{}
	record := func(id string, start int) {
		if id == "" {
			return
		}
		if prev, ok := out[id]; !ok || start < prev {
			out[id] = start
		}
	}
	for _, sp := range spans {
		if spanOverlapsUsed(used, sp.start, sp.width) {
			continue
		}
		record(sp.id, sp.start)
		for k := sp.start; k < sp.start+sp.width; k++ {
			used[k] = true
		}
	}
	for i, tok := range tokens {
		if used[i] {
			continue
		}
		for id, keywords := range singleTokenIssueKeywords(locale) {
			if !summaryTokenMatchesKeywords(tok, keywords, locale) {
				continue
			}
			if id == "acne" && summaryTokenIsDarkSpotMarker(tokens, i) {
				continue
			}
			if id == "fine_lines" && tok == "outline" {
				continue
			}
			record(id, i)
		}
	}
	return out
}

func reconcileMentionedWithIssueList(
	mentioned map[string]struct{},
	issues []dto.OnboardingSkinIssue,
	summary, locale string,
) map[string]struct{} {
	if mentioned == nil {
		mentioned = map[string]struct{}{}
	}
	if _, ok := mentioned["texture"]; ok && !issueListContainsID(issues, "texture") && issueListContainsID(issues, "acne") {
		if textureMentionIsGongGheOrSanOnly(summary, locale) {
			delete(mentioned, "texture")
		}
	}
	return mentioned
}

func textureMentionIsGongGheOrSanOnly(summary, locale string) bool {
	if strings.EqualFold(locale, "en") {
		return false
	}
	tokens := tokenizeForSummaryMatch(summary)
	for _, tok := range tokens {
		if tok == "gồ" || tok == "ghề" || tok == "gồghề" || tok == "sần" {
			return true
		}
	}
	low := strings.ToLower(summary)
	return strings.Contains(low, "gồ ghề") || strings.Contains(low, "sần")
}

func issueListContainsID(issues []dto.OnboardingSkinIssue, id string) bool {
	for _, iss := range issues {
		if iss.ID == id {
			return true
		}
	}
	return false
}

type phraseTokenSpan struct {
	start, width int
	id           string
}

func issueIDsMentionedInSummary(summary, locale string) map[string]struct{} {
	tokens := tokenizeForSummaryMatch(summary)
	if len(tokens) == 0 {
		return map[string]struct{}{}
	}
	var spans []phraseTokenSpan
	for _, rule := range issuePhraseRules(locale) {
		if start, width, ok := phraseTokenSpanMatch(tokens, rule.phrase, locale); ok {
			spans = append(spans, phraseTokenSpan{start: start, width: width, id: rule.id})
		}
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].width != spans[j].width {
			return spans[i].width > spans[j].width
		}
		return spans[i].start < spans[j].start
	})
	used := make([]bool, len(tokens))
	out := map[string]struct{}{}
	for _, sp := range spans {
		if spanOverlapsUsed(used, sp.start, sp.width) {
			continue
		}
		for k := sp.start; k < sp.start+sp.width; k++ {
			used[k] = true
		}
		out[sp.id] = struct{}{}
	}
	for i, tok := range tokens {
		if used[i] {
			continue
		}
		for id, keywords := range singleTokenIssueKeywords(locale) {
			if !summaryTokenMatchesKeywords(tok, keywords, locale) {
				continue
			}
			if id == "acne" && summaryTokenIsDarkSpotMarker(tokens, i) {
				continue
			}
			if id == "fine_lines" && tok == "outline" {
				continue
			}
			out[id] = struct{}{}
		}
	}
	return out
}

func summaryTokenIsDarkSpotMarker(tokens []string, i int) bool {
	if i == 0 {
		return false
	}
	prev := tokens[i-1]
	return prev == "dark" || prev == "darker"
}

func singleTokenIssueKeywords(locale string) map[string][]string {
	if strings.EqualFold(locale, "en") {
		return enSingleTokenIssueKeywords
	}
	return viSingleTokenIssueKeywords
}

var viSingleTokenIssueKeywords = map[string][]string{
	"dryness":     {"khô", "bong"},
	"redness":     {"đỏ"},
	"oily":        {"dầu", "nhờn", "bóng"},
	"texture":     {"gồ", "ghề", "gồghề", "sần"},
	"dark_spots":  {"thâm", "sạm", "nám"},
	"acne":        {"mụn"},
	"large_pores": {"lỗ"},
	"fine_lines":  {"nhăn", "nếp"},
}

var enSingleTokenIssueKeywords = map[string][]string{
	"acne":        {"breakout", "pimple", "acne", "blemish", "spot"},
	"redness":     {"red", "redness", "irritated", "irritation"},
	"large_pores": {"pore"},
	"oily":        {"oily", "oiliness", "shine", "shiny", "greasy"},
	"dryness":     {"dry", "dryness", "flaky"},
	"dark_spots":  {"hyperpigmentation", "discoloration"},
	"texture":     {"texture", "rough", "bumpy"},
	"fine_lines":  {"line", "wrinkle"},
	"uneven_tone": {"discoloration"},
}

func spanOverlapsUsed(used []bool, start, width int) bool {
	for k := start; k < start+width; k++ {
		if k < len(used) && used[k] {
			return true
		}
	}
	return false
}

func phraseTokenSpanMatch(tokens []string, phrase, locale string) (start, width int, ok bool) {
	pt := tokenizeForSummaryMatch(phrase)
	if len(pt) == 0 {
		return 0, 0, false
	}
outer:
	for i := 0; i <= len(tokens)-len(pt); i++ {
		for j := range pt {
			if !summaryTokensEqual(tokens[i+j], pt[j], locale) {
				continue outer
			}
		}
		return i, len(pt), true
	}
	return 0, 0, false
}

func summaryTokensEqual(a, b, locale string) bool {
	if a == b {
		return true
	}
	if !strings.EqualFold(locale, "en") {
		return false
	}
	return englishPluralStem(a) == englishPluralStem(b)
}

func summaryTokenMatchesKeywords(tok string, keywords []string, locale string) bool {
	for _, kw := range keywords {
		if summaryTokensEqual(tok, kw, locale) {
			return true
		}
		if strings.EqualFold(locale, "en") && englishPluralStem(tok) == englishPluralStem(kw) {
			return true
		}
	}
	return false
}

func englishPluralStem(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	if len(t) > 3 && strings.HasSuffix(t, "ies") {
		return t[:len(t)-3] + "y"
	}
	if len(t) > 2 && strings.HasSuffix(t, "es") {
		base := t[:len(t)-2]
		if strings.HasSuffix(base, "sh") || strings.HasSuffix(base, "ch") || strings.HasSuffix(base, "s") {
			return base
		}
	}
	if len(t) > 1 && strings.HasSuffix(t, "s") && !strings.HasSuffix(t, "ss") {
		return t[:len(t)-1]
	}
	return t
}

func issuePhraseRules(locale string) []issuePhraseRule {
	if strings.EqualFold(locale, "en") {
		return issuePhraseRulesEN
	}
	return issuePhraseRulesVI
}

// Longer / more specific phrases first (one id per phrase).
var issuePhraseRulesVI = []issuePhraseRule{
	{id: "dark_spots", phrase: "đốm nâu do nắng"},
	{id: "dark_spots", phrase: "mảng sạm"},
	{id: "dark_spots", phrase: "tàn nhang"},
	{id: "dark_spots", phrase: "đốm nắng"},
	{id: "dark_spots", phrase: "đốm nâu"},
	{id: "dark_spots", phrase: "thâm sau mụn"},
	{id: "dark_spots", phrase: "đốm thâm"},
	{id: "uneven_tone", phrase: "không đều màu"},
	{id: "acne", phrase: "nốt đỏ"},
	{id: "acne", phrase: "mụn viêm"},
	{id: "acne", phrase: "mụn ẩn"},
	{id: "texture", phrase: "gồ ghề"},
	{id: "large_pores", phrase: "lỗ chân lông"},
	{id: "oily", phrase: "bóng dầu"},
	{id: "oily", phrase: "da dầu"},
	{id: "dryness", phrase: "da khô"},
	{id: "dryness", phrase: "bong nhẹ"},
	{id: "redness", phrase: "ửng đỏ"},
	{id: "redness", phrase: "kích ứng"},
	{id: "redness", phrase: "đỏ nhẹ"},
	{id: "texture", phrase: "không mịn màng"},
	{id: "texture", phrase: "chưa mịn"},
	{id: "texture", phrase: "không mịn đều"},
	{id: "texture", phrase: "không mịn"},
	{id: "fine_lines", phrase: "nếp nhăn"},
	{id: "acne", phrase: "mụn"},
	{id: "dark_spots", phrase: "thâm"},
	{id: "fine_lines", phrase: "nhăn"},
}

var issuePhraseRulesEN = []issuePhraseRule{
	{id: "dark_spots", phrase: "dark spot"},
	{id: "dark_spots", phrase: "dark mark"},
	{id: "dark_spots", phrase: "hyperpigmentation"},
	{id: "uneven_tone", phrase: "uneven skin tone"},
	{id: "uneven_tone", phrase: "uneven tone"},
	{id: "large_pores", phrase: "enlarged pore"},
	{id: "large_pores", phrase: "visible pore"},
	{id: "acne", phrase: "breakout"},
	{id: "acne", phrase: "pimple"},
	{id: "fine_lines", phrase: "fine line"},
	{id: "fine_lines", phrase: "wrinkle"},
	{id: "oily", phrase: "oiliness"},
	{id: "texture", phrase: "skin texture"},
	{id: "redness", phrase: "mild redness"},
	{id: "dryness", phrase: "dry skin"},
	{id: "texture", phrase: "rough"},
	{id: "texture", phrase: "bumpy"},
	{id: "oily", phrase: "shine"},
	{id: "oily", phrase: "greasy"},
	{id: "acne", phrase: "acne"},
	{id: "acne", phrase: "blemish"},
	{id: "redness", phrase: "irritation"},
	{id: "redness", phrase: "irritated"},
	{id: "dryness", phrase: "flaky"},
	{id: "dark_spots", phrase: "discoloration"},
}

func tokenizeForSummaryMatch(s string) []string {
	tokens, _ := tokenizeForSummaryMatchWithOffsets(s)
	return tokens
}

func tokenizeForSummaryMatchWithOffsets(s string) ([]string, []int) {
	lower := strings.ToLower(s)
	var tokens []string
	var offsets []int
	var b strings.Builder
	tokenStart := -1
	flush := func() {
		if b.Len() == 0 {
			return
		}
		tokens = append(tokens, b.String())
		offsets = append(offsets, tokenStart)
		b.Reset()
		tokenStart = -1
	}
	byteIdx := 0
	for byteIdx < len(lower) {
		r, sz := utf8.DecodeRuneInString(lower[byteIdx:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if tokenStart < 0 {
				tokenStart = byteIdx
			}
			b.WriteRune(r)
		} else if (r == '\'' || r == '\u2019') && b.Len() > 0 {
			if tokenStart < 0 {
				tokenStart = byteIdx
			}
			b.WriteRune('\'')
		} else if r == '-' && b.Len() > 0 && byteIdx+sz < len(lower) {
			nr, _ := utf8.DecodeRuneInString(lower[byteIdx+sz:])
			if unicode.IsLetter(nr) || unicode.IsDigit(nr) {
				if tokenStart < 0 {
					tokenStart = byteIdx
				}
				b.WriteRune('-')
			} else {
				flush()
			}
		} else {
			flush()
		}
		byteIdx += sz
	}
	flush()
	return tokens, offsets
}

func deterministicOnboardingSummaryFromIssues(issues []dto.OnboardingSkinIssue, locale string) string {
	if len(issues) == 0 {
		return ""
	}
	en := strings.EqualFold(locale, "en")
	label1 := onboardingIssueSummaryLabel(issues[0], locale)
	zones1 := onboardingZonesPlainPhrase(issues[0].Zones, locale)
	if len(issues) == 1 {
		if en {
			if zones1 != "" {
				return "On the photo, the main thing Bé Da sees is " + label1 + " " + zones1 + "."
			}
			return "On the photo, the main thing Bé Da sees is " + label1 + "."
		}
		if zones1 != "" {
			return "Trên ảnh, Bé Da thấy rõ nhất là " + label1 + " ở " + zones1 + "."
		}
		return "Trên ảnh, Bé Da thấy rõ nhất là " + label1 + "."
	}
	label2 := onboardingIssueSummaryLabel(issues[1], locale)
	if en {
		var b strings.Builder
		b.WriteString("On the photo, the main thing Bé Da sees is ")
		b.WriteString(label1)
		if zones1 != "" {
			b.WriteString(" ")
			b.WriteString(zones1)
		}
		b.WriteString(", with ")
		b.WriteString(label2)
		b.WriteString(".")
		return b.String()
	}
	if zones1 != "" {
		return "Trên ảnh, Bé Da thấy rõ nhất là " + label1 + " ở " + zones1 + ", kèm " + label2 + "."
	}
	return "Trên ảnh, Bé Da thấy rõ nhất là " + label1 + ", kèm " + label2 + "."
}

func onboardingZonesPlainPhrase(zones []string, locale string) string {
	zones = onboardingZonesCollapseTZone(zones)
	if len(zones) == 0 {
		return ""
	}
	if strings.EqualFold(locale, "en") {
		phrases := make([]string, 0, 2)
		for _, z := range zones {
			if len(phrases) >= 2 {
				break
			}
			if _, ok := allowedOnboardingIssueZones[z]; !ok {
				continue
			}
			p := onboardingZoneEnglishPhrase(z)
			if p == "" {
				continue
			}
			dup := false
			for _, existing := range phrases {
				if existing == p {
					dup = true
					break
				}
			}
			if !dup {
				phrases = append(phrases, p)
			}
		}
		if len(phrases) == 0 {
			return ""
		}
		if len(phrases) == 1 {
			return phrases[0]
		}
		return phrases[0] + " and " + phrases[1]
	}
	names := make([]string, 0, 2)
	seenName := map[string]struct{}{}
	for _, z := range zones {
		if len(names) >= 2 {
			break
		}
		if _, ok := allowedOnboardingIssueZones[z]; !ok {
			continue
		}
		n := onboardingZoneDisplayName(z, locale)
		if n == "" {
			continue
		}
		if _, ok := seenName[n]; ok {
			continue
		}
		seenName[n] = struct{}{}
		names = append(names, n)
	}
	if len(names) == 0 {
		return ""
	}
	if len(names) == 1 {
		return names[0]
	}
	return names[0] + " và " + names[1]
}

func onboardingZonesCollapseTZone(zones []string) []string {
	if len(zones) == 0 {
		return zones
	}
	hasTZone := false
	for _, z := range zones {
		if z == "t_zone" {
			hasTZone = true
			break
		}
	}
	if !hasTZone {
		return zones
	}
	out := make([]string, 0, len(zones))
	seen := map[string]struct{}{}
	for _, z := range zones {
		if z == "forehead" || z == "nose" || z == "chin" {
			continue
		}
		if _, ok := seen[z]; ok {
			continue
		}
		seen[z] = struct{}{}
		out = append(out, z)
	}
	return out
}

func onboardingZoneEnglishPhrase(zoneID string) string {
	switch zoneID {
	case "perioral":
		return "around the mouth"
	case "forehead":
		return "on the forehead"
	case "nose":
		return "on the nose"
	case "cheeks":
		return "on the cheeks"
	case "chin":
		return "on the chin"
	case "jaw":
		return "on the jawline"
	case "temples":
		return "on the temples"
	case "t_zone":
		return "on the T-zone"
	default:
		return ""
	}
}

func onboardingZoneDisplayName(zoneID, locale string) string {
	switch zoneID {
	case "forehead":
		return ternaryLocale(locale, "forehead", "trán")
	case "nose":
		return ternaryLocale(locale, "nose", "mũi")
	case "cheeks":
		return ternaryLocale(locale, "cheeks", "hai má")
	case "chin":
		return ternaryLocale(locale, "chin", "cằm")
	case "jaw":
		return ternaryLocale(locale, "jawline", "quai hàm")
	case "perioral":
		return ternaryLocale(locale, "around the mouth", "quanh miệng")
	case "temples":
		return ternaryLocale(locale, "temples", "thái dương")
	case "t_zone":
		return ternaryLocale(locale, "T-zone", "vùng chữ T")
	default:
		return ""
	}
}

func onboardingIssueSummaryLabel(iss dto.OnboardingSkinIssue, locale string) string {
	if iss.ID == "dark_spots" {
		if l := strings.TrimSpace(iss.Label); l != "" {
			return l
		}
	}
	return friendlyOnboardingIssueLabel(iss.ID, locale)
}

func friendlyOnboardingIssueLabel(id, locale string) string {
	en := strings.EqualFold(locale, "en")
	switch id {
	case "acne":
		return ternaryLocale(locale, "breakouts", "mụn")
	case "dark_spots":
		return ternaryLocale(locale, "dark spots", "vết thâm")
	case "large_pores":
		return ternaryLocale(locale, "visible pores", "lỗ chân lông to")
	case "dryness":
		return ternaryLocale(locale, "dryness", "da khô")
	case "redness":
		return ternaryLocale(locale, "redness and sensitivity", "da ửng đỏ, dễ kích ứng")
	case "oily":
		return ternaryLocale(locale, "oily shine", "da bóng dầu")
	case "uneven_tone":
		return ternaryLocale(locale, "uneven tone", "da không đều màu")
	case "texture":
		return ternaryLocale(locale, "uneven texture", "bề mặt da hơi sần")
	case "fine_lines":
		return ternaryLocale(locale, "fine lines", "nếp nhăn nhẹ")
	default:
		if en {
			return id
		}
		return id
	}
}

func stripOilyFromLegacyOnboardingConcerns(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "oily" {
			continue
		}
		out = append(out, id)
	}
	return out
}

// EnsureOnboardingSkinAnalyzeSlices makes nil issue slices JSON-marshal as [] for older stored payloads.
func EnsureOnboardingSkinAnalyzeSlices(a *dto.OnboardingSkinAnalyzeResponse) {
	if a == nil {
		return
	}
	if a.Issues == nil {
		a.Issues = []dto.OnboardingSkinIssue{}
	}
	for i := range a.Issues {
		if a.Issues[i].Zones == nil {
			a.Issues[i].Zones = []string{}
		}
		if a.Issues[i].Use == nil {
			a.Issues[i].Use = []string{}
		}
		if a.Issues[i].Avoid == nil {
			a.Issues[i].Avoid = []string{}
		}
	}
}

func applyOnboardingPostVisionScrubAndAlign(out *dto.OnboardingSkinAnalyzeResponse, locale string, answers ...OnboardingCoachUserAnswers) {
	if out == nil {
		return
	}
	var coachAnswers OnboardingCoachUserAnswers
	if len(answers) > 0 {
		coachAnswers = answers[0]
	}
	scrubOnboardingResponseVoice(out, locale)
	if !out.PhotoQuality.Sufficient {
		scrubInsufficientOnboardingAnalyzeResponse(out, locale)
	} else {
		applyAveragePhotoQualityCautiousCopy(out, locale)
		applyOnboardingLightMakeupCautiousCopy(out, locale)
	}
	polishOnboardingIssuesUseAvoidLists(&out.Issues, onboardingUseAvoidPolishParamsFromResponse(out, locale, coachAnswers))
	if out.PhotoQuality.Sufficient {
		applyOnboardingGentleProductGuidance(out, locale, coachAnswers)
		out.ProductGuidance = scrubOnboardingProductGuidanceCatalogBrands(out.ProductGuidance, locale)
	}
	postProcessOnboardingIssues(&out.Issues, &out.Summary, locale)
	out.Summary = alignOnboardingSummaryWithIssues(out.Summary, out.Issues, locale, out.PhotoQuality.Sufficient, out.PhotoQuality.Tips)
	EnsureOnboardingSkinAnalyzeSlices(out)
}

func scrubOnboardingResponseVoice(out *dto.OnboardingSkinAnalyzeResponse, locale string) {
	if out == nil {
		return
	}
	out.NonDiagnostic = scrubOnboardingUserText(out.NonDiagnostic, locale)
	out.Summary = scrubOnboardingUserText(out.Summary, locale)
	out.DetailedObservations = scrubOnboardingUserText(out.DetailedObservations, locale)
	out.CoachingNotes = scrubOnboardingCoachingNotesSkinType(
		scrubOnboardingUserText(out.CoachingNotes, locale),
		out.SkinTypeGuess,
		locale,
	)
	for i := range out.VisualObservations {
		out.VisualObservations[i] = scrubOnboardingUserText(out.VisualObservations[i], locale)
	}
	for i := range out.MainConcerns {
		out.MainConcerns[i] = scrubOnboardingUserText(out.MainConcerns[i], locale)
	}
	for i := range out.PhotoQuality.Tips {
		out.PhotoQuality.Tips[i] = scrubOnboardingUserText(out.PhotoQuality.Tips[i], locale)
	}
	kept := make([]dto.OnboardingSkinIssue, 0, len(out.Issues))
	for i := range out.Issues {
		out.Issues[i].Why = scrubOnboardingUserText(out.Issues[i].Why, locale)
		out.Issues[i].Use = scrubOnboardingIssueItems(out.Issues[i].Use, locale)
		out.Issues[i].Avoid = scrubOnboardingIssueItems(out.Issues[i].Avoid, locale)
		if strings.TrimSpace(out.Issues[i].Why) == "" {
			continue
		}
		kept = append(kept, out.Issues[i])
	}
	out.Issues = kept
}
