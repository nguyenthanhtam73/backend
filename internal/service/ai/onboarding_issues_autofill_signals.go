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

// mapAutofillMainConcernLabel maps one vision main_concerns entry to an onboarding issue id for autofill only.
func mapAutofillMainConcernLabel(label string) string {
	if strings.TrimSpace(label) == "" {
		return ""
	}
	if id := autofillExceptionIssueForLabel(label); id != "" {
		return id
	}
	if autofillMainConcernLabelIsNegated(label) {
		return ""
	}
	tokens := tokenizeAutofillMainConcernLabel(label)
	if len(tokens) == 0 {
		return ""
	}

	if tokensContainSeq(tokens, "bong", "dau") ||
		tokensContainSeq(tokens, "da", "bong") ||
		tokensContainSeq(tokens, "da", "dau") ||
		tokensContainWord(tokens, "oily") ||
		tokensContainWord(tokens, "shiny") {
		return "oily"
	}
	if tokensContainWord(tokens, "kho") {
		return "dryness"
	}
	if tokensContainWord(tokens, "mun") || tokensContainWord(tokens, "acne") {
		return "acne"
	}
	if tokensContainWord(tokens, "tham") || tokensContainWord(tokens, "nam") {
		return "dark_spots"
	}
	if tokensContainSeq(tokens, "deu", "mau") {
		return "uneven_tone"
	}
	if tokensContainWord(tokens, "do") || tokensContainWord(tokens, "redness") {
		return "redness"
	}
	if tokensContainSeq(tokens, "lo", "chan", "long") ||
		tokensContainSeq(tokens, "chan", "long") ||
		tokensContainWord(tokens, "pores") {
		return "large_pores"
	}
	if tokensContainWord(tokens, "san") || tokensContainWord(tokens, "texture") {
		return "texture"
	}
	if tokensContainWord(tokens, "nhan") || tokensContainWord(tokens, "wrinkle") || tokensContainWord(tokens, "wrinkles") {
		return "fine_lines"
	}
	return ""
}

func autofillIssueSignalsFromRawMainConcerns(rawMain []string) map[string]struct{} {
	want := map[string]struct{}{}
	for _, label := range rawMain {
		if id := mapAutofillMainConcernLabel(label); id != "" {
			want[id] = struct{}{}
		}
	}
	return want
}
