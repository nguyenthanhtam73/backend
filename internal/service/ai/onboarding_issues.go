package ai

import (
	"strings"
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

func finalizeOnboardingIssues(
	rawIssues []onboardingIssueRaw,
	concernTypes []string,
	severityLevel string,
	locale string,
) []dto.OnboardingSkinIssue {
	out := normalizeOnboardingIssuesFromModel(rawIssues, locale)
	if len(out) == 0 {
		out = synthesizeOnboardingIssuesFromConcernTypes(concernTypes, severityLevel, locale)
	}
	if len(out) > maxOnboardingIssues {
		out = out[:maxOnboardingIssues]
	}
	return out
}

func normalizeOnboardingIssuesFromModel(raw []onboardingIssueRaw, locale string) []dto.OnboardingSkinIssue {
	if len(raw) == 0 {
		return nil
	}
	out := make([]dto.OnboardingSkinIssue, 0, len(raw))
	seen := map[string]struct{}{}
	for i := range raw {
		r := raw[i]
		id := normLower(r.ID)
		if _, ok := allowedOnboardingIssueIDs[id]; !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		level := normLower(r.Level)
		if _, ok := allowedOnboardingIssueLevels[level]; !ok {
			level = SeverityMild
		}
		if level == SeverityDense {
			level = "marked"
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

func synthesizeOnboardingIssuesFromConcernTypes(concernTypes []string, severity string, locale string) []dto.OnboardingSkinIssue {
	level := severityToIssueLevel(severity)
	out := make([]dto.OnboardingSkinIssue, 0, len(concernTypes))
	seen := map[string]struct{}{}
	for _, ct := range concernTypes {
		id := MapConcernTypeToOnboardingIssueID(ct)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, dto.OnboardingSkinIssue{
			ID:    id,
			Level: level,
			Zones: nil,
			Why:   defaultIssueWhy(id, locale),
			Use:   defaultIssueUse(id, locale),
			Avoid: defaultIssueAvoid(id, locale),
		})
		if len(out) >= maxOnboardingIssues {
			break
		}
	}
	return out
}

// MapConcernTypeToOnboardingIssueID maps one vision concern_types entry to an issue id.
func MapConcernTypeToOnboardingIssueID(concernType string) string {
	return concernTypeToOnboardingIssueID[normLower(concernType)]
}

func severityToIssueLevel(severity string) string {
	switch normLower(severity) {
	case SeverityModerate:
		return SeverityModerate
	case SeverityDense:
		return "marked"
	default:
		return SeverityMild
	}
}

func normalizeOnboardingIssueZones(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	seen := map[string]struct{}{}
	for _, z := range raw {
		id := mapRegionLabel(z)
		if id == "" {
			id = normLower(strings.TrimSpace(z))
		}
		if _, ok := allowedOnboardingIssueZones[id]; !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func scrubOnboardingIssueItems(items []string, locale string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, maxOnboardingIssueListItems)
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
	if len(out) == 0 {
		return nil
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
	if strings.Contains(low, "mày") || strings.Contains(low, "tao") {
		s = strings.ReplaceAll(s, "mày", "bạn")
		s = strings.ReplaceAll(s, "Mày", "Bạn")
		s = strings.ReplaceAll(s, "tao", "")
		s = strings.Join(strings.Fields(s), " ")
	}
	_ = locale
	return strings.TrimSpace(s)
}

func scrubBrandMentionsFromOnboardingLine(line string) string {
	rows, err := loadAffiliateCatalog()
	if err != nil || len(rows) == 0 {
		return line
	}
	low := strings.ToLower(line)
	for _, e := range rows {
		for _, needle := range []string{e.Brand, e.ProductName} {
			n := strings.TrimSpace(strings.ToLower(needle))
			if len(n) < 3 {
				continue
			}
			if strings.Contains(low, n) {
				return ""
			}
		}
	}
	return line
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
	if summary == "" {
		return false
	}
	low := strings.ToLower(summary)
	if !summaryMentionsAnyIssue(low, issues, locale) {
		return false
	}
	for id := range allowedOnboardingIssueIDs {
		for _, kw := range issueSummaryKeywords(id, locale) {
			k := strings.ToLower(kw)
			if !strings.Contains(low, k) {
				continue
			}
			if !issueListContainsID(issues, id) {
				return false
			}
		}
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

func summaryMentionsAnyIssue(low string, issues []dto.OnboardingSkinIssue, locale string) bool {
	for i, iss := range issues {
		if i >= 2 {
			break
		}
		for _, kw := range issueSummaryKeywords(iss.ID, locale) {
			if strings.Contains(low, strings.ToLower(kw)) {
				return true
			}
		}
	}
	return false
}

func issueSummaryKeywords(id, locale string) []string {
	if strings.EqualFold(locale, "en") {
		return issueSummaryKeywordsEN[id]
	}
	return issueSummaryKeywordsVI[id]
}

var issueSummaryKeywordsVI = map[string][]string{
	"acne":        {"mụn", "nốt đỏ", "mụn viêm", "mụn ẩn"},
	"dark_spots":  {"thâm", "sạm", "đốm thâm"},
	"large_pores": {"lỗ chân lông"},
	"dryness":     {"da khô", "khô"},
	"redness":     {"đỏ", "kích ứng", "ửng đỏ"},
	"oily":        {"dầu", "bóng dầu"},
	"uneven_tone": {"không đều màu", "đều màu"},
	"texture":     {"sần", "gồ ghề", "không mịn"},
	"fine_lines":  {"nếp", "nhăn"},
}

var issueSummaryKeywordsEN = map[string][]string{
	"acne":        {"breakout", "pimple", "acne", "bump"},
	"dark_spots":  {"dark spot", "hyperpigmentation", "discoloration"},
	"large_pores": {"pore"},
	"dryness":     {"dry"},
	"redness":     {"red", "irritat"},
	"oily":        {"oily", "shine"},
	"uneven_tone": {"uneven", "tone"},
	"texture":     {"rough", "bumpy", "texture"},
	"fine_lines":  {"line", "wrinkle"},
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
		return "On the photo, the main focuses are " + strings.Join(labels, " and ") + "."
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

func defaultIssueWhy(id, locale string) string {
	en := strings.EqualFold(locale, "en")
	switch id {
	case "acne":
		if en {
			return "Visible bumps or red spots show up on the face in the photo."
		}
		return "Trên ảnh thấy nốt hoặc vùng đỏ liên quan mụn."
	case "dark_spots":
		if en {
			return "Some darker patches or spots are visible on the skin."
		}
		return "Trên ảnh thấy vài vùng thâm hoặc sạm nhẹ."
	case "oily":
		if en {
			return "Some areas look shinier from oil in the photo."
		}
		return "Trên ảnh một số vùng da trông bóng dầu."
	default:
		if en {
			return "This sign is visible in the photo."
		}
		return "Dấu hiệu này nhìn thấy trên ảnh."
	}
}

func defaultIssueUse(id, locale string) []string {
	en := strings.EqualFold(locale, "en")
	switch id {
	case "acne", "redness":
		if en {
			return []string{"gentle gel cleanser", "light moisturizer"}
		}
		return []string{"gel rửa mặt dịu nhẹ", "kem dưỡng mỏng nhẹ"}
	case "oily", "large_pores":
		if en {
			return []string{"gentle foaming cleanser"}
		}
		return []string{"sữa rửa mặt dịu nhẹ"}
	default:
		if en {
			return []string{"gentle cleanser", "light moisturizer"}
		}
		return []string{"sữa rửa mặt dịu", "kem dưỡng mỏng"}
	}
}

func defaultIssueAvoid(id, locale string) []string {
	en := strings.EqualFold(locale, "en")
	switch id {
	case "acne":
		if en {
			return []string{"picking at bumps"}
		}
		return []string{"nặn mụn"}
	case "redness":
		if en {
			return []string{"harsh scrubs"}
		}
		return []string{"tẩy da chết hạt to"}
	default:
		return nil
	}
}

func scrubOnboardingResponseVoice(out *dto.OnboardingSkinAnalyzeResponse, locale string) {
	if out == nil {
		return
	}
	out.Summary = scrubOnboardingUserText(out.Summary, locale)
	out.DetailedObservations = scrubOnboardingUserText(out.DetailedObservations, locale)
	out.CoachingNotes = scrubOnboardingUserText(out.CoachingNotes, locale)
	for i := range out.VisualObservations {
		out.VisualObservations[i] = scrubOnboardingUserText(out.VisualObservations[i], locale)
	}
	for i := range out.Issues {
		out.Issues[i].Why = scrubOnboardingUserText(out.Issues[i].Why, locale)
		out.Issues[i].Use = scrubOnboardingIssueItems(out.Issues[i].Use, locale)
		out.Issues[i].Avoid = scrubOnboardingIssueItems(out.Issues[i].Avoid, locale)
	}
}
