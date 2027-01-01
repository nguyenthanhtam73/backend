package ai

import (
	"strings"
	"unicode"
)

var autofillVietnameseAccentFold = strings.NewReplacer(
	"à", "a", "á", "a", "ả", "a", "ã", "a", "ạ", "a",
	"ă", "a", "ằ", "a", "ắ", "a", "ẳ", "a", "ẵ", "a", "ặ", "a",
	"â", "a", "ầ", "a", "ấ", "a", "ẩ", "a", "ẫ", "a", "ậ", "a",
	"è", "e", "é", "e", "ẻ", "e", "ẽ", "e", "ẹ", "e",
	"ê", "e", "ề", "e", "ế", "e", "ể", "e", "ễ", "e", "ệ", "e",
	"ì", "i", "í", "i", "ỉ", "i", "ĩ", "i", "ị", "i",
	"ò", "o", "ó", "o", "ỏ", "o", "õ", "o", "ọ", "o",
	"ô", "o", "ồ", "o", "ố", "o", "ổ", "o", "ỗ", "o", "ộ", "o",
	"ơ", "o", "ờ", "o", "ớ", "o", "ở", "o", "ỡ", "o", "ợ", "o",
	"ù", "u", "ú", "u", "ủ", "u", "ũ", "u", "ụ", "u",
	"ư", "u", "ừ", "u", "ứ", "u", "ử", "u", "ữ", "u", "ự", "u",
	"ỳ", "y", "ý", "y", "ỷ", "y", "ỹ", "y", "ỵ", "y",
	"đ", "d",
)

func autofillFoldToken(s string) string {
	s = normalizeConcernLabel(s)
	return autofillVietnameseAccentFold.Replace(s)
}

// autofillNegationExceptionPhrases are main_concerns labels where «không» is part of the concern name, not negation.
var autofillNegationExceptionPhrases = []struct {
	norm    string
	issueID string
}{
	{norm: "khong deu mau", issueID: "uneven_tone"},
	{norm: "da khong deu mau", issueID: "uneven_tone"},
	{norm: "uneven tone", issueID: "uneven_tone"},
	{norm: "uneven_tone", issueID: "uneven_tone"},
}

var autofillNegationTokenSeqs = [][]string{
	{"khong", "co"},
	{"chua", "thay"},
	{"khong", "thay"},
}
var autofillNegationSingleTokens = map[string]struct{}{
	"khong": {}, "chua": {}, "no": {}, "not": {}, "without": {},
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
		t := autofillFoldToken(b.String())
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

func autofillExceptionIssueForLabel(label string) string {
	norm := strings.Join(tokenizeAutofillMainConcernLabel(label), " ")
	if norm == "" {
		return ""
	}
	for _, ex := range autofillNegationExceptionPhrases {
		if norm == ex.norm || strings.Contains(norm, ex.norm) {
			return ex.issueID
		}
	}
	return ""
}

func autofillMainConcernLabelIsNegated(label string) bool {
	if id := autofillExceptionIssueForLabel(label); id != "" {
		return false
	}
	tokens := tokenizeAutofillMainConcernLabel(label)
	if len(tokens) == 0 {
		return false
	}
	for i := 0; i < len(tokens); i++ {
		for _, seq := range autofillNegationTokenSeqs {
			if tokensMatchSeq(tokens, i, seq) {
				return true
			}
		}
		if _, ok := autofillNegationSingleTokens[tokens[i]]; ok {
			return true
		}
	}
	return false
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
	word = autofillFoldToken(word)
	for _, t := range tokens {
		if t == word {
			return true
		}
	}
	return false
}

var autofillClauseConnectorTokens = map[string]struct{}{
	"va": {}, "nhung": {}, "and": {}, "but": {},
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

func autofillClauseSignalsDarkSpotsOnly(tokens []string) bool {
	if tokensContainWord(tokens, "tham") || tokensContainWord(tokens, "nam") {
		return true
	}
	if tokensContainSeq(tokens, "dark", "spots") || tokensContainSeq(tokens, "post", "acne", "marks") {
		return true
	}
	return false
}

func autofillClauseSignalsTextureScarOnly(tokens []string) bool {
	if tokensContainWord(tokens, "seo") {
		if tokensContainWord(tokens, "ro") || tokensContainWord(tokens, "mun") {
			return true
		}
	}
	return tokensContainSeq(tokens, "seo", "ro")
}

func mapAutofillMainConcernClauseSignals(clause string) map[string]struct{} {
	out := map[string]struct{}{}
	clause = strings.TrimSpace(clause)
	if clause == "" {
		return out
	}
	if id := autofillExceptionIssueForLabel(clause); id != "" {
		out[id] = struct{}{}
		return out
	}
	if autofillMainConcernLabelIsNegated(clause) {
		return out
	}
	tokens := tokenizeAutofillMainConcernLabel(clause)
	if len(tokens) == 0 {
		return out
	}

	if autofillClauseSignalsTextureScarOnly(tokens) {
		out["texture"] = struct{}{}
		return out
	}
	if autofillClauseSignalsDarkSpotsOnly(tokens) {
		out["dark_spots"] = struct{}{}
		return out
	}

	add := func(id string) {
		if id != "" {
			out[id] = struct{}{}
		}
	}
	if tokensContainSeq(tokens, "bong", "dau") ||
		tokensContainSeq(tokens, "da", "bong") ||
		tokensContainSeq(tokens, "da", "dau") ||
		tokensContainWord(tokens, "oily") ||
		tokensContainWord(tokens, "shiny") {
		add("oily")
	}
	if tokensContainWord(tokens, "kho") {
		add("dryness")
	}
	if tokensContainWord(tokens, "mun") || tokensContainWord(tokens, "acne") {
		add("acne")
	}
	if tokensContainSeq(tokens, "deu", "mau") {
		add("uneven_tone")
	}
	if tokensContainWord(tokens, "do") || tokensContainWord(tokens, "redness") {
		add("redness")
	}
	if tokensContainSeq(tokens, "lo", "chan", "long") ||
		tokensContainSeq(tokens, "chan", "long") ||
		tokensContainWord(tokens, "pores") {
		add("large_pores")
	}
	if tokensContainWord(tokens, "san") || tokensContainWord(tokens, "texture") {
		add("texture")
	}
	if tokensContainWord(tokens, "nhan") || tokensContainWord(tokens, "wrinkle") || tokensContainWord(tokens, "wrinkles") {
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
