package ai

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/dto"
)

const maxOnboardingIssues = 6
const maxOnboardingIssueListItems = 2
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
	"redness_irritation": "redness",
	"dryness":            "dryness",
	"oiliness":           "oily",
	"large_pores":        "large_pores",
	"uneven_tone":        "uneven_tone",
	"texture":            "texture",
	"wrinkles":           "fine_lines",
	"dry_lips":           "",
}

type onboardingIssueRaw struct {
	ID    string   `json:"id"`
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

func finalizeOnboardingIssues(rawIssues []onboardingIssueRaw, photoSufficient bool, locale string) []dto.OnboardingSkinIssue {
	if !photoSufficient {
		return []dto.OnboardingSkinIssue{}
	}
	out := normalizeOnboardingIssuesFromModel(rawIssues, locale)
	if len(out) > maxOnboardingIssues {
		out = out[:maxOnboardingIssues]
	}
	return out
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
		level := normLower(r.Level)
		if level == SeverityDense {
			level = "marked"
		}
		if _, ok := allowedOnboardingIssueLevels[level]; !ok {
			level = SeverityMild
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
	for _, z := range raw {
		for _, part := range splitIssueZoneParts(z) {
			id := exactOnboardingIssueZoneID(part)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

func splitIssueZoneParts(label string) []string {
	s := strings.TrimSpace(label)
	if s == "" {
		return nil
	}
	repl := strings.NewReplacer(" và ", "|", ",", "|", "/", "|", " & ", "|", "–", "|", "-", "|")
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
	n := normalizeConcernLabel(label)
	if id, ok := regionAliases[n]; ok {
		return id
	}
	raw := normLower(strings.TrimSpace(label))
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
		s = scrubOnboardingUserText(strings.TrimSpace(s), locale)
		if s == "" {
			continue
		}
		if utf8.RuneCountInString(s) > maxOnboardingIssueItemRunes {
			s = trimRunes(s, maxOnboardingIssueItemRunes)
		}
		out = append(out, s)
	}
	return out
}

func scrubOnboardingUserText(s, locale string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = scrubBrandMentionsFromOnboardingLine(s)
	low := strings.ToLower(s)
	banned := []string{"hàng rào", "hang rao", "kỵ nhau", "ky nhau", "beta"}
	for _, b := range banned {
		if strings.Contains(low, b) {
			return ""
		}
	}
	s = replaceOnboardingPronouns(s)
	_ = locale
	return strings.TrimSpace(s)
}

// knownOnboardingBrandNames — whole-word brand scrub only (not catalog product titles).
var knownOnboardingBrandNames = []string{
	"Paula's Choice", "Paulas Choice",
	"innisfree", "Innisfree",
	"La Roche-Posay", "La Roche Posay", "Laroche Posay",
	"CeraVe", "Cetaphil",
	"The Ordinary", "Ordinary",
	"Bioderma", "Some By Mi", "SomebyMi",
	"Cocoon", "Klairs", "Senka", "Hada Labo", "HadaLabo",
	"Cosrx", "COSRX", "Neutrogena", "Vichy", "Avene", "Avène",
	"Skin1004", "Torriden", "Anua", "Beauty of Joseon",
}

func scrubBrandMentionsFromOnboardingLine(line string) string {
	line = strings.TrimSpace(line)
	if line == "" {
		return ""
	}
	brands := append([]string(nil), knownOnboardingBrandNames...)
	if rows, err := loadAffiliateCatalog(); err == nil {
		for _, e := range rows {
			b := strings.TrimSpace(e.Brand)
			if len(b) >= 3 {
				brands = append(brands, b)
			}
		}
	}
	out := line
	for _, brand := range brands {
		out = removeWholeWordsFold(out, brand)
		out = strings.TrimSpace(strings.Join(strings.Fields(out), " "))
	}
	if utf8.RuneCountInString(out) < 3 {
		return ""
	}
	return out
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

func alignOnboardingSummaryWithIssues(summary string, issues []dto.OnboardingSkinIssue, locale string) string {
	summary = strings.TrimSpace(summary)
	if len(issues) == 0 {
		return summary
	}
	if onboardingSummaryMatchesIssues(summary, issues, locale) {
		return summary
	}
	return deterministicOnboardingSummaryFromIssues(issues, locale)
}

func onboardingSummaryMatchesIssues(summary string, issues []dto.OnboardingSkinIssue, locale string) bool {
	if summary == "" || len(issues) == 0 {
		return false
	}
	mentioned := issueIDsMentionedInSummary(summary, locale)
	for id := range mentioned {
		if !issueListContainsID(issues, id) {
			return false
		}
	}
	if _, ok := mentioned[issues[0].ID]; !ok {
		return false
	}
	return true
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
		return nil
	}
	var spans []phraseTokenSpan
	for _, rule := range issuePhraseRules(locale) {
		if start, width, ok := phraseTokenSpanMatch(tokens, rule.phrase); ok {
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
	return out
}

func spanOverlapsUsed(used []bool, start, width int) bool {
	for k := start; k < start+width; k++ {
		if k < len(used) && used[k] {
			return true
		}
	}
	return false
}

func phraseTokenSpanMatch(tokens []string, phrase string) (start, width int, ok bool) {
	pt := tokenizeForSummaryMatch(phrase)
	if len(pt) == 0 {
		return 0, 0, false
	}
outer:
	for i := 0; i <= len(tokens)-len(pt); i++ {
		for j := range pt {
			if tokens[i+j] != pt[j] {
				continue outer
			}
		}
		return i, len(pt), true
	}
	return 0, 0, false
}

func issuePhraseRules(locale string) []issuePhraseRule {
	if strings.EqualFold(locale, "en") {
		return issuePhraseRulesEN
	}
	return issuePhraseRulesVI
}

// Longer / more specific phrases first (one id per phrase).
var issuePhraseRulesVI = []issuePhraseRule{
	{id: "dark_spots", phrase: "thâm sau mụn"},
	{id: "dark_spots", phrase: "đốm thâm"},
	{id: "uneven_tone", phrase: "không đều màu"},
	{id: "acne", phrase: "nốt đỏ"},
	{id: "acne", phrase: "mụn viêm"},
	{id: "acne", phrase: "mụn ẩn"},
	{id: "large_pores", phrase: "lỗ chân lông"},
	{id: "oily", phrase: "bóng dầu"},
	{id: "dryness", phrase: "da khô"},
	{id: "redness", phrase: "ửng đỏ"},
	{id: "redness", phrase: "kích ứng"},
	{id: "texture", phrase: "không mịn"},
	{id: "texture", phrase: "sần"},
	{id: "fine_lines", phrase: "nếp nhăn"},
	{id: "acne", phrase: "mụn"},
	{id: "dark_spots", phrase: "thâm"},
	{id: "fine_lines", phrase: "nhăn"},
}

var issuePhraseRulesEN = []issuePhraseRule{
	{id: "dark_spots", phrase: "dark spot"},
	{id: "dark_spots", phrase: "hyperpigmentation"},
	{id: "acne", phrase: "breakout"},
	{id: "acne", phrase: "pimple"},
	{id: "large_pores", phrase: "large pore"},
	{id: "fine_lines", phrase: "fine line"},
	{id: "fine_lines", phrase: "wrinkle"},
	{id: "uneven_tone", phrase: "uneven tone"},
	{id: "oily", phrase: "oily"},
	{id: "oily", phrase: "shine"},
	{id: "dryness", phrase: "dry skin"},
	{id: "redness", phrase: "irritat"},
	{id: "texture", phrase: "rough"},
	{id: "texture", phrase: "bumpy"},
	{id: "acne", phrase: "acne"},
	{id: "dryness", phrase: "dry"},
}

func tokenizeForSummaryMatch(s string) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	var tokens []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			tokens = append(tokens, b.String())
			b.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func tokensContainPhrase(tokens []string, phrase string) bool {
	pt := tokenizeForSummaryMatch(phrase)
	if len(pt) == 0 {
		return false
	}
	if len(pt) == 1 {
		for _, t := range tokens {
			if t == pt[0] {
				return true
			}
		}
		return false
	}
outer:
	for i := 0; i <= len(tokens)-len(pt); i++ {
		for j := range pt {
			if tokens[i+j] != pt[j] {
				continue outer
			}
		}
		return true
	}
	return false
}

func deterministicOnboardingSummaryFromIssues(issues []dto.OnboardingSkinIssue, locale string) string {
	if len(issues) == 0 {
		return ""
	}
	en := strings.EqualFold(locale, "en")
	labels := make([]string, 0, 2)
	for i := range issues {
		if i >= 2 {
			break
		}
		labels = append(labels, friendlyOnboardingIssueLabel(issues[i].ID, locale))
	}
	if en {
		if len(labels) == 1 {
			return "On the photo, the main focus is " + labels[0] + "."
		}
		return "On the photo, the main concerns are " + strings.Join(labels, " and ") + "."
	}
	if len(labels) == 1 {
		return "Trên ảnh, vấn đề nổi bật nhất là " + labels[0] + "."
	}
	return "Trên ảnh, vấn đề nổi bật nhất là " + labels[0] + " và " + labels[1] + "."
}

func friendlyOnboardingIssueLabel(id, locale string) string {
	en := strings.EqualFold(locale, "en")
	switch id {
	case "acne":
		return ternaryLocale(locale, "breakouts", "mụn")
	case "dark_spots":
		return ternaryLocale(locale, "dark spots", "thâm")
	case "large_pores":
		return ternaryLocale(locale, "visible pores", "lỗ chân lông to")
	case "dryness":
		return ternaryLocale(locale, "dryness", "da khô")
	case "redness":
		return ternaryLocale(locale, "redness / irritation", "da đỏ / dễ kích ứng")
	case "oily":
		return ternaryLocale(locale, "oily shine", "da dầu / bóng dầu")
	case "uneven_tone":
		return ternaryLocale(locale, "uneven tone", "da không đều màu")
	case "texture":
		return ternaryLocale(locale, "uneven texture", "da sần / không mịn")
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

func scrubOnboardingResponseVoice(out *dto.OnboardingSkinAnalyzeResponse, locale string) {
	if out == nil {
		return
	}
	out.NonDiagnostic = scrubOnboardingUserText(out.NonDiagnostic, locale)
	out.Summary = scrubOnboardingUserText(out.Summary, locale)
	out.DetailedObservations = scrubOnboardingUserText(out.DetailedObservations, locale)
	out.CoachingNotes = scrubOnboardingUserText(out.CoachingNotes, locale)
	for i := range out.VisualObservations {
		out.VisualObservations[i] = scrubOnboardingUserText(out.VisualObservations[i], locale)
	}
	for i := range out.MainConcerns {
		out.MainConcerns[i] = scrubOnboardingUserText(out.MainConcerns[i], locale)
	}
	for i := range out.PhotoQuality.Tips {
		out.PhotoQuality.Tips[i] = scrubOnboardingUserText(out.PhotoQuality.Tips[i], locale)
	}
	for i := range out.Issues {
		out.Issues[i].Why = scrubOnboardingUserText(out.Issues[i].Why, locale)
		out.Issues[i].Use = scrubOnboardingIssueItems(out.Issues[i].Use, locale)
		out.Issues[i].Avoid = scrubOnboardingIssueItems(out.Issues[i].Avoid, locale)
	}
}
