package ai

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	onboardingSkinTypeVIBlockTail = []string{
		"không phải", "không hẳn", "chẳng phải", "trông như", "giống", "như", "tưởng là",
	}
	onboardingSkinTypeENBlockTail = []string{
		"not", "isn't", "is not", "looks like", "like", "seems", "seem like",
	}
	onboardingSkinTypeVIThienStrip = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\s*\(thiên\s+dầu\)`),
		regexp.MustCompile(`(?i)\s*\(thiên\s+khô\)`),
		regexp.MustCompile(`(?i)\s+thiên\s+dầu\b`),
		regexp.MustCompile(`(?i)\s+thiên\s+khô\b`),
	}
	onboardingSkinTypeENThienStrip = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\s*\(oily-leaning\)`),
		regexp.MustCompile(`(?i)\s*\(dry-leaning\)`),
		regexp.MustCompile(`(?i)\s+leaning\s+oily\b`),
		regexp.MustCompile(`(?i)\s+leaning\s+dry\b`),
	}
)

func scrubOnboardingCoachingNotesSkinType(notes, skinType, locale string) string {
	notes = strings.TrimSpace(notes)
	if notes == "" {
		return notes
	}
	if stringsEqualFoldLocale(locale, "en") {
		return scrubOnboardingCoachingNotesSkinTypeEN(notes, skinType)
	}
	return scrubOnboardingCoachingNotesSkinTypeVI(notes, skinType)
}

func scrubOnboardingCoachingNotesSkinTypeVI(notes, skinType string) string {
	st := normLower(skinType)
	switch st {
	case "oily":
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp thiên khô", "da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp thiên dầu", "da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "đang hỗn hợp", "đang dầu")
		notes = onboardingSkinTypeReplaceRegexGuardedVI(notes, `(?i)thuộc\s+kiểu(\s+)(da\s+)?hỗn\s+hợp\b`, "thuộc kiểu${1}da dầu")
		notes = onboardingSkinTypeReplaceRegexGuardedVI(notes, `(?i)thuộc(\s+)(loại\s+)?(da\s+)?hỗn\s+hợp\b`, "thuộc${1}da dầu")
		notes = onboardingSkinTypeReplaceRegexGuardedVI(notes, `(?i)\blà(\s+)(da\s+)?hỗn\s+hợp\b`, "là${1}da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp", "da dầu")
		notes = onboardingSkinTypeStripThienAttachmentsVI(notes)
	case "dry":
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp thiên dầu", "da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp thiên khô", "da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "đang hỗn hợp", "đang khô")
		notes = onboardingSkinTypeReplaceRegexGuardedVI(notes, `(?i)thuộc\s+kiểu(\s+)(da\s+)?hỗn\s+hợp\b`, "thuộc kiểu${1}da khô")
		notes = onboardingSkinTypeReplaceRegexGuardedVI(notes, `(?i)thuộc(\s+)(loại\s+)?(da\s+)?hỗn\s+hợp\b`, "thuộc${1}da khô")
		notes = onboardingSkinTypeReplaceRegexGuardedVI(notes, `(?i)\blà(\s+)(da\s+)?hỗn\s+hợp\b`, "là${1}da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp", "da khô")
		notes = onboardingSkinTypeStripThienAttachmentsVI(notes)
	case "combo", "combination":
		notes = onboardingSkinTypeReplaceRegexGuardedVI(notes, `(?i)\b(là|thuộc)(\s+)da(\s+)dầu\b`, "${1}${2}da hỗn hợp")
		notes = onboardingSkinTypeReplaceRegexGuardedVI(notes, `(?i)thuộc\s+kiểu(\s+)(da\s+)?dầu\b`, "thuộc kiểu${1}da hỗn hợp")
	}
	return notes
}

func scrubOnboardingCoachingNotesSkinTypeEN(notes, skinType string) string {
	st := normLower(skinType)
	switch st {
	case "oily":
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "oily-leaning combination skin", "oily skin")
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "combination skin leaning oily", "oily skin")
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "dry-leaning combination skin", "oily skin")
		notes = onboardingSkinTypeReplaceRegexGuardedEN(notes, `(?i)\b(your\s+skin\s+type\s+is|you\s+have)(\s+)combination\b`, "${1}${2}oily")
		notes = onboardingSkinTypeReplaceRegexGuardedEN(notes, `(?i)\b(is|are)(\s+)combination(\s+skin)?\b`, "${1}${2}oily${3}")
		notes = onboardingSkinTypeReplaceRegexGuardedEN(notes, `(?i)\bcombination\s+skin\s+type\b`, "oily skin")
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "combination skin", "oily skin")
		notes = onboardingSkinTypeStripThienAttachmentsEN(notes)
	case "dry":
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "dry-leaning combination skin", "dry skin")
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "combination skin leaning dry", "dry skin")
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "combination skin", "dry skin")
		notes = onboardingSkinTypeStripThienAttachmentsEN(notes)
	case "combo", "combination":
		notes = onboardingSkinTypeReplaceRegexGuardedEN(notes, `(?i)\b(you have|your skin type is)(\s+)oily(\s+skin)\b`, "${1}${2}combination${3}")
		notes = onboardingSkinTypeReplaceRegexGuardedEN(notes, `(?i)\b(is|are)(\s+)combination\b`, "${1}${2}combination")
	}
	return notes
}

func onboardingSkinTypeReplaceAllGuardedVI(s, old, new string) string {
	return onboardingSkinTypeReplaceAllGuarded(s, old, new, onboardingSkinTypeVIBlockTail)
}

func onboardingSkinTypeReplaceAllGuardedEN(s, old, new string) string {
	return onboardingSkinTypeReplaceAllGuarded(s, old, new, onboardingSkinTypeENBlockTail)
}

func onboardingSkinTypeReplaceAllGuarded(s, old, new string, blockTails []string) string {
	lower := strings.ToLower(s)
	oldLow := strings.ToLower(old)
	var b strings.Builder
	for i := 0; i < len(s); {
		idx := strings.Index(lower[i:], oldLow)
		if idx < 0 {
			b.WriteString(s[i:])
			break
		}
		idx += i
		end := idx + len(oldLow)
		if !onboardingPhraseReplaceBoundary(s, idx, end) || onboardingSkinTypeReplaceBlocked(s, idx, blockTails) {
			b.WriteString(s[i : idx+1])
			_, sz := utf8.DecodeRuneInString(s[idx:])
			i = idx + sz
			continue
		}
		b.WriteString(s[i:idx])
		rep := new
		if r, _ := utf8.DecodeRuneInString(s[idx:]); unicode.IsUpper(r) {
			rep = capitalizeFirstRune(new)
		}
		b.WriteString(rep)
		i = end
	}
	return b.String()
}

func onboardingSkinTypeReplaceRegexGuardedVI(s, pattern, repl string) string {
	return onboardingSkinTypeReplaceRegexGuarded(s, pattern, repl, onboardingSkinTypeVIBlockTail)
}

func onboardingSkinTypeReplaceRegexGuardedEN(s, pattern, repl string) string {
	return onboardingSkinTypeReplaceRegexGuarded(s, pattern, repl, onboardingSkinTypeENBlockTail)
}

func onboardingSkinTypeReplaceRegexGuarded(s, pattern, repl string, blockTails []string) string {
	re := regexp.MustCompile(pattern)
	locs := re.FindAllStringSubmatchIndex(s, -1)
	if len(locs) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	applied := false
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		if onboardingSkinTypeReplaceBlocked(s, start, blockTails) {
			continue
		}
		b.WriteString(s[last:start])
		b.WriteString(re.ReplaceAllString(s[start:end], repl))
		last = end
		applied = true
	}
	if !applied {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

func onboardingSkinTypeReplaceBlocked(s string, matchStart int, blockTails []string) bool {
	before := strings.ToLower(strings.TrimSpace(s[:matchStart]))
	if before == "" {
		return false
	}
	for _, tail := range blockTails {
		tail = strings.ToLower(strings.TrimSpace(tail))
		if tail == "" {
			continue
		}
		if strings.HasSuffix(before, tail) {
			return true
		}
		if strings.Contains(before, tail+" ") {
			return true
		}
	}
	return false
}

func onboardingSkinTypeStripThienAttachmentsVI(s string) string {
	out := s
	for _, re := range onboardingSkinTypeVIThienStrip {
		out = re.ReplaceAllString(out, "")
	}
	return strings.TrimSpace(out)
}

func onboardingSkinTypeStripThienAttachmentsEN(s string) string {
	out := s
	for _, re := range onboardingSkinTypeENThienStrip {
		out = re.ReplaceAllString(out, "")
	}
	return strings.TrimSpace(out)
}
