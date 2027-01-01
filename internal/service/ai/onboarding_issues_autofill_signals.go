package ai

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// autofillNegationExceptionSubstrings are phrases where «không» is part of the concern name, not negation.
var autofillNegationExceptionSubstrings = []struct {
	sub     string
	issueID string
}{
	{sub: "không đều màu", issueID: "uneven_tone"},
	{sub: "da không đều màu", issueID: "uneven_tone"},
	{sub: "không mịn đều", issueID: "texture"},
	{sub: "da không mịn đều", issueID: "texture"},
	{sub: "không mịn", issueID: "texture"},
	{sub: "uneven tone", issueID: "uneven_tone"},
	{sub: "uneven_tone", issueID: "uneven_tone"},
}

var autofillVINegationTokenSeqs = [][]string{
	{"không", "có"},
	{"chưa", "thấy"},
	{"không", "thấy"},
}

var autofillVINegationSingleTokens = map[string]struct{}{
	"không": {}, "chưa": {},
}

var autofillEnglishNegationTokens = map[string]struct{}{
	"no": {}, "not": {}, "without": {},
}

var autofillClauseConnectorTokens = map[string]struct{}{
	"và": {}, "nhưng": {}, "and": {}, "but": {},
}

func autofillLowerNFC(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ToLower(s)
	return norm.NFC.String(s)
}

func autofillLabelHasVietnameseDiacritics(label string) bool {
	for _, r := range label {
		if r == 'đ' || r == 'Đ' {
			return true
		}
		if r < 128 {
			continue
		}
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func tokenizeAutofillMainConcernLabel(label string) []string {
	label = strings.TrimSpace(label)
	if label == "" {
		return nil
	}
	var tokens []string
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		t := autofillLowerNFC(b.String())
		if t != "" {
			tokens = append(tokens, t)
		}
		b.Reset()
	}
	for _, r := range label {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return tokens
}

func autofillExceptionIssueForClause(clause string) string {
	low := autofillLowerNFC(clause)
	if low == "" {
		return ""
	}
	for _, ex := range autofillNegationExceptionSubstrings {
		if strings.Contains(low, ex.sub) {
			return ex.issueID
		}
	}
	return ""
}

func autofillClauseIsNegated(clause string, tokens []string) bool {
	if autofillExceptionIssueForClause(clause) != "" {
		return false
	}
	for i := 0; i < len(tokens); i++ {
		for _, seq := range autofillVINegationTokenSeqs {
			if tokensMatchSeq(tokens, i, seq) {
				return true
			}
		}
		if _, ok := autofillVINegationSingleTokens[tokens[i]]; ok {
			return true
		}
		if autofillTokenIsASCII(tokens[i]) {
			if _, ok := autofillEnglishNegationTokens[tokens[i]]; ok {
				return true
			}
		}
	}
	return false
}

func autofillTokenIsASCII(s string) bool {
	for _, r := range s {
		if r >= 128 {
			return false
		}
	}
	return true
}

func concernTypeEnumsFromRaw(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := map[string]struct{}{}
	for _, r := range raw {
		id := normLower(strings.TrimSpace(r))
		if id == "" {
			continue
		}
		if _, ok := allowedConcernTypes[id]; !ok {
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

func tokensMatchSeq(tokens []string, start int, seq []string) bool {
	if start+len(seq) > len(tokens) {
		return false
	}
	for j := range seq {
		if tokens[start+j] != seq[j] {
			return false
		}
	}
	return true
}

func tokensContainSeq(tokens []string, seq ...string) bool {
	if len(seq) == 0 {
		return false
	}
	for i := 0; i <= len(tokens)-len(seq); i++ {
		if tokensMatchSeq(tokens, i, seq) {
			return true
		}
	}
	return false
}

func tokensContainWord(tokens []string, word string) bool {
	word = autofillLowerNFC(word)
	for _, t := range tokens {
		if t == word {
			return true
		}
	}
	return false
}

func splitAutofillMainConcernClauses(label string) []string {
	label = strings.TrimSpace(label)
	if label == "" {
		return nil
	}
	var punctParts []string
	var b strings.Builder
	flushPunct := func() {
		if b.Len() == 0 {
			return
		}
		punctParts = append(punctParts, strings.TrimSpace(b.String()))
		b.Reset()
	}
	for _, r := range label {
		if r == ',' || r == ';' || r == ':' || r == '.' {
			flushPunct()
			continue
		}
		b.WriteRune(r)
	}
	flushPunct()
	if len(punctParts) == 0 {
		punctParts = []string{label}
	}
	var clauses []string
	for _, part := range punctParts {
		clauses = append(clauses, splitAutofillMainConcernOnConnectorTokens(part)...)
	}
	return clauses
}

func splitAutofillMainConcernOnConnectorTokens(part string) []string {
	part = strings.TrimSpace(part)
	if part == "" {
		return nil
	}
	tokens := tokenizeAutofillMainConcernLabel(part)
	if len(tokens) == 0 {
		return []string{part}
	}
	var segments [][]string
	var cur []string
	for _, t := range tokens {
		if _, ok := autofillClauseConnectorTokens[t]; ok {
			if len(cur) > 0 {
				segments = append(segments, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		segments = append(segments, cur)
	}
	if len(segments) == 0 {
		return []string{part}
	}
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		out = append(out, strings.Join(seg, " "))
	}
	return out
}

func onboardingClauseIsDarkCirclesOnly(tokens []string, clause string) bool {
	low := autofillLowerNFC(clause)
	if strings.Contains(low, "quầng thâm") || strings.Contains(low, "quầng mắt") {
		return true
	}
	if containsWholeWordFold(low, "dark circles") || containsWholeWordFold(low, "under-eye") || containsWholeWordFold(low, "under eye") {
		return true
	}
	return false
}

func autofillClauseSignalsBlackheads(tokens []string) bool {
	if tokensContainSeq(tokens, "mụn", "đầu", "đen") {
		return true
	}
	if tokensContainSeq(tokens, "đầu", "đen") {
		return true
	}
	if tokensContainWord(tokens, "blackheads") {
		return true
	}
	return false
}

func autofillClauseSignalsDarkSpotsOnly(tokens []string, clause string) bool {
	if onboardingClauseIsDarkCirclesOnly(tokens, clause) {
		return false
	}
	if tokensContainWord(tokens, "nám") {
		return true
	}
	if tokensContainWord(tokens, "thâm") {
		return true
	}
	if tokensContainSeq(tokens, "dark", "spots") || tokensContainSeq(tokens, "post", "acne", "marks") {
		return true
	}
	return false
}

func autofillClauseSignalsTextureScarOnly(tokens []string) bool {
	if tokensContainWord(tokens, "sẹo") {
		if tokensContainWord(tokens, "rỗ") || tokensContainWord(tokens, "mụn") {
			return true
		}
	}
	return tokensContainSeq(tokens, "sẹo", "rỗ")
}

func mapAutofillMainConcernClauseSignals(clause string) map[string]struct{} {
	out := map[string]struct{}{}
	clause = strings.TrimSpace(clause)
	if clause == "" {
		return out
	}
	if id := autofillExceptionIssueForClause(clause); id != "" {
		out[id] = struct{}{}
		return out
	}
	tokens := tokenizeAutofillMainConcernLabel(clause)
	if autofillClauseIsNegated(clause, tokens) {
		return out
	}
	if len(tokens) == 0 {
		return out
	}

	if autofillClauseSignalsTextureScarOnly(tokens) {
		out["texture"] = struct{}{}
		return out
	}
	if autofillClauseSignalsBlackheads(tokens) {
		out["large_pores"] = struct{}{}
		return out
	}
	if autofillClauseSignalsDarkSpotsOnly(tokens, clause) {
		out["dark_spots"] = struct{}{}
		return out
	}

	add := func(id string) {
		if id != "" {
			out[id] = struct{}{}
		}
	}
	if tokensContainSeq(tokens, "bóng", "dầu") ||
		tokensContainSeq(tokens, "da", "bóng") ||
		tokensContainSeq(tokens, "da", "dầu") ||
		tokensContainWord(tokens, "oily") ||
		tokensContainWord(tokens, "shiny") {
		add("oily")
	}
	if tokensContainWord(tokens, "khô") {
		add("dryness")
	}
	if tokensContainWord(tokens, "mụn") ||
		tokensContainSeq(tokens, "nốt", "mụn") ||
		tokensContainSeq(tokens, "nốt", "sưng") ||
		tokensContainWord(tokens, "acne") {
		add("acne")
	}
	if tokensContainSeq(tokens, "đều", "màu") {
		add("uneven_tone")
	}
	if tokensContainWord(tokens, "đỏ") ||
		tokensContainSeq(tokens, "nốt", "đỏ") ||
		tokensContainSeq(tokens, "dễ", "kích", "ứng") ||
		tokensContainSeq(tokens, "kích", "ứng") ||
		tokensContainWord(tokens, "redness") {
		add("redness")
	}
	if tokensContainSeq(tokens, "lỗ", "chân", "lông") ||
		tokensContainSeq(tokens, "chân", "lông") ||
		tokensContainWord(tokens, "pores") {
		add("large_pores")
	}
	if tokensContainWord(tokens, "sần") || tokensContainWord(tokens, "texture") {
		add("texture")
	}
	if tokensContainWord(tokens, "nhăn") ||
		tokensContainWord(tokens, "wrinkle") ||
		tokensContainWord(tokens, "wrinkles") {
		add("fine_lines")
	}
	return out
}

func mapAutofillMainConcernLabelSignals(label string) map[string]struct{} {
	want := map[string]struct{}{}
	for _, clause := range splitAutofillMainConcernClauses(label) {
		for id := range mapAutofillMainConcernClauseSignals(clause) {
			want[id] = struct{}{}
		}
	}
	return want
}

// mapAutofillMainConcernLabel maps one vision main_concerns entry to an issue id when it implies exactly one signal.
func mapAutofillMainConcernLabel(label string) string {
	sigs := mapAutofillMainConcernLabelSignals(label)
	if len(sigs) != 1 {
		return ""
	}
	for id := range sigs {
		return id
	}
	return ""
}

func autofillIssueSignalsFromRawMainConcerns(rawMain []string) map[string]struct{} {
	want := map[string]struct{}{}
	for _, label := range rawMain {
		for id := range mapAutofillMainConcernLabelSignals(label) {
			want[id] = struct{}{}
		}
	}
	return want
}
