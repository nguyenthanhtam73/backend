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
	onboardingSkinTypeBlockOptionalBeforeMatch = []string{
		"", "là", "da", "là da", "a", "an", "the",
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
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "đang hỗn hợp", "là da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "thuộc loại da hỗn hợp", "thuộc loại da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "thuộc loại hỗn hợp", "thuộc loại da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "thuộc kiểu da hỗn hợp", "thuộc kiểu da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "thuộc kiểu hỗn hợp", "thuộc kiểu da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "là da hỗn hợp", "là da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "là hỗn hợp", "là da dầu")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp", "da dầu")
	case "dry":
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp thiên dầu", "da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp thiên khô", "da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "đang hỗn hợp", "là da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "thuộc loại da hỗn hợp", "thuộc loại da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "thuộc loại hỗn hợp", "thuộc loại da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "thuộc kiểu da hỗn hợp", "thuộc kiểu da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "thuộc kiểu hỗn hợp", "thuộc kiểu da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "là da hỗn hợp", "là da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "là hỗn hợp", "là da khô")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "da hỗn hợp", "da khô")
	case "combo", "combination":
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "là da dầu", "là da hỗn hợp")
		notes = onboardingSkinTypeReplaceAllGuardedVI(notes, "thuộc kiểu da dầu", "thuộc kiểu da hỗn hợp")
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
		notes = onboardingSkinTypeReplaceRegexGuardedEN(notes, `(?i)(your\s+skin\s+type\s+is|you\s+have)(\s+)combination\b`, "${1}${2}oily")
		notes = onboardingSkinTypeReplaceRegexGuardedEN(notes, `(?i)\b(is|are)(\s+)combination(\s+skin)?\b`, "${1}${2}oily${3}")
		notes = onboardingSkinTypeReplaceRegexGuardedEN(notes, `(?i)\bcombination\s+skin\s+type\b`, "oily skin")
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "combination skin", "oily skin")
	case "dry":
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "dry-leaning combination skin", "dry skin")
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "combination skin leaning dry", "dry skin")
		notes = onboardingSkinTypeReplaceAllGuardedEN(notes, "combination skin", "dry skin")
	case "combo", "combination":
		notes = onboardingSkinTypeReplaceRegexGuardedEN(notes, `(?i)\b(you have|your skin type is)(\s+)oily(\s+skin)\b`, "${1}${2}combination${3}")
	}
	return notes
}

func onboardingSkinTypeReplaceAllGuardedVI(s, old, new string) string {
	return onboardingSkinTypeReplaceAllGuarded(s, old, new, onboardingSkinTypeVIBlockTail, true)
}

func onboardingSkinTypeReplaceAllGuardedEN(s, old, new string) string {
	return onboardingSkinTypeReplaceAllGuarded(s, old, new, onboardingSkinTypeENBlockTail, false)
}

func onboardingSkinTypeReplaceAllGuarded(s, old, new string, blockTails []string, stripThienVI bool) string {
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
		if stripThienVI {
			i = onboardingSkinTypeSkipThienSuffixVI(s, i)
		} else {
			i = onboardingSkinTypeSkipThienSuffixEN(s, i)
		}
	}
	return b.String()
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
	ctx := strings.ToLower(onboardingSkinTypeLocalContextBefore(s, matchStart))
	if ctx == "" {
		return false
	}
	for _, tail := range blockTails {
		if onboardingSkinTypeImmediateBlockedByTail(ctx, strings.ToLower(strings.TrimSpace(tail))) {
			return true
		}
	}
	return false
}

func onboardingSkinTypeLocalContextBefore(s string, matchStart int) string {
	if matchStart <= 0 {
		return ""
	}
	segment := s[:matchStart]
	lowSeg := strings.ToLower(segment)
	cut := 0
	if i := strings.LastIndex(lowSeg, " nhưng mà "); i >= 0 {
		cut = i + len(" nhưng mà ")
	}
	for i := cut; i < len(segment); i++ {
		switch segment[i] {
		case '.', ',', ';', ':', '!', '?':
			cut = i + 1
		}
	}
	return strings.TrimSpace(segment[cut:])
}

func onboardingSkinTypeImmediateBlockedByTail(ctx, tail string) bool {
	ctx = strings.TrimSpace(ctx)
	if tail == "" || ctx == "" {
		return false
	}
	if ctx == tail {
		return true
	}
	if !strings.HasSuffix(ctx, tail) {
		return false
	}
	if len(ctx) > len(tail) && ctx[len(ctx)-len(tail)-1] != ' ' {
		return false
	}
	for _, opt := range onboardingSkinTypeBlockOptionalBeforeMatch {
		if opt == "" {
			return true
		}
		if ctx == tail+" "+opt {
			return true
		}
		if strings.HasSuffix(ctx, " "+tail+" "+opt) {
			return true
		}
	}
	return true
}

func onboardingSkinTypeSkipThienSuffixVI(s string, pos int) int {
	if pos < 0 || pos >= len(s) {
		return pos
	}
	rest := s[pos:]
	prefixes := []string{" thiên dầu", " thiên khô", " (thiên dầu)", " (thiên khô)"}
	for _, p := range prefixes {
		if len(rest) >= len(p) && strings.EqualFold(rest[:len(p)], p) {
			end := pos + len(p)
			if end >= len(s) || !unicode.IsLetter(rune(s[end])) {
				return end
			}
		}
	}
	return pos
}

func onboardingSkinTypeSkipThienSuffixEN(s string, pos int) int {
	if pos < 0 || pos >= len(s) {
		return pos
	}
	rest := s[pos:]
	prefixes := []string{" leaning oily", " leaning dry", " (oily-leaning)", " (dry-leaning)"}
	for _, p := range prefixes {
		if len(rest) >= len(p) && strings.EqualFold(rest[:len(p)], p) {
			end := pos + len(p)
			if end >= len(s) || !unicode.IsLetter(rune(s[end])) {
				return end
			}
		}
	}
	return pos
}
