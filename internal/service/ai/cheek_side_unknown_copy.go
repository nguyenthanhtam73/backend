package ai

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/dto"
	"golang.org/x/text/unicode/norm"
)

const (
	oneCheekVI   = "một bên má"
	otherCheekVI = "bên còn lại"
	bothCheeksVI = "hai bên má"
	oneCheekEN   = "one cheek"
	otherCheekEN = "the other"
	bothCheeksEN = "both cheeks"
)

type cheekSideKind int

const (
	cheekSideLeft cheekSideKind = iota
	cheekSideRight
)

type cheekSideMention struct {
	side  cheekSideKind
	start int
	end   int
}

type unknownCheekSegment struct {
	text      string
	delimiter bool
}

type unknownCheekGlobalState struct {
	textHasLeft  bool
	textHasRight bool
	usedOne      bool
	usedOther    bool
}

var unknownCheekSentenceSplit = regexp.MustCompile(`([.!?;\n]+)`)

func softenUnknownCheekSides(s string, en bool) string {
	s = strings.TrimSpace(norm.NFC.String(s))
	if s == "" {
		return s
	}
	mentions := findCheekSideMentions(s, en)
	global := &unknownCheekGlobalState{
		textHasLeft:  sidePresent(mentions, cheekSideLeft),
		textHasRight: sidePresent(mentions, cheekSideRight),
	}
	parts := splitUnknownCheekText(s)
	var b strings.Builder
	for i := 0; i < len(parts); i++ {
		seg := parts[i]
		if seg.delimiter {
			b.WriteString(seg.text)
			continue
		}
		rewritten := softenUnknownCheekSentence(seg.text, en, global)
		rewritten = preserveLeadingSpace(seg.text, rewritten)
		rewritten = capitalizeUnknownLeading(rewritten, en)
		b.WriteString(rewritten)
	}
	out := strings.TrimSpace(b.String())
	repl := cheekAreaVI
	if en {
		repl = cheekAreaEN
	}
	return capitalizeLeadingCheekArea(out, repl)
}

func splitUnknownCheekText(s string) []unknownCheekSegment {
	locs := unknownCheekSentenceSplit.FindAllStringIndex(s, -1)
	if len(locs) == 0 {
		return []unknownCheekSegment{{text: s}}
	}
	var out []unknownCheekSegment
	pos := 0
	for _, loc := range locs {
		if loc[0] > pos {
			out = append(out, unknownCheekSegment{text: s[pos:loc[0]]})
		}
		out = append(out, unknownCheekSegment{text: s[loc[0]:loc[1]], delimiter: true})
		pos = loc[1]
	}
	if pos < len(s) {
		out = append(out, unknownCheekSegment{text: s[pos:]})
	}
	return out
}

func sentenceNeedsCapitalize(soFar string) bool {
	trim := strings.TrimSpace(soFar)
	if trim == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(trim)
	return r == '.' || r == '!' || r == '?' || r == ';' || r == '\n'
}

func sidePresent(ms []cheekSideMention, want cheekSideKind) bool {
	for _, m := range ms {
		if m.side == want {
			return true
		}
	}
	return false
}

func softenUnknownCheekSentence(sentence string, en bool, global *unknownCheekGlobalState) string {
	sentence = norm.NFC.String(sentence)
	mentions := findCheekSideMentions(sentence, en)
	if len(mentions) == 0 {
		return sentence
	}
	left, right := firstMentionsBySide(mentions)
	if left != nil && right != nil {
		if cheekMentionsAdjacent(sentence, *left, *right) {
			both := bothCheeksVI
			if en {
				both = bothCheeksEN
			}
			out := sentence[:left.start] + both + sentence[right.end:]
			global.usedOne = true
			global.usedOther = true
			return out
		}
		return replaceCheekMentionsInOrder(sentence, mentions, en, global, true)
	}
	return replaceCheekMentionsInOrder(sentence, mentions, en, global, false)
}

func firstMentionsBySide(mentions []cheekSideMention) (*cheekSideMention, *cheekSideMention) {
	var left, right *cheekSideMention
	for i := range mentions {
		m := &mentions[i]
		if m.side == cheekSideLeft && left == nil {
			left = m
		}
		if m.side == cheekSideRight && right == nil {
			right = m
		}
	}
	return left, right
}

func cheekMentionsAdjacent(s string, a, b cheekSideMention) bool {
	if a.start > b.start {
		a, b = b, a
	}
	between := strings.TrimSpace(s[a.end:b.start])
	if between == "" {
		return true
	}
	re := regexp.MustCompile(`^(?i)(?:và|,|/|\s)+$`)
	return re.MatchString(between)
}

func replaceCheekMentionsInOrder(sentence string, mentions []cheekSideMention, en bool, global *unknownCheekGlobalState, sameSentenceBoth bool) string {
	sort.Slice(mentions, func(i, j int) bool { return mentions[i].start > mentions[j].start })
	out := sentence
	globalBoth := global.textHasLeft && global.textHasRight
	for _, m := range mentions {
		repl := unknownCheekReplacement(m.side, en, global, globalBoth, sameSentenceBoth)
		out = out[:m.start] + repl + out[m.end:]
	}
	return out
}

func unknownCheekReplacement(side cheekSideKind, en bool, global *unknownCheekGlobalState, globalBoth, sameSentenceBoth bool) string {
	one := oneCheekVI
	other := otherCheekVI
	area := cheekAreaVI
	if en {
		one = oneCheekEN
		other = otherCheekEN
		area = cheekAreaEN
	}
	if sameSentenceBoth {
		if side == cheekSideLeft {
			global.usedOne = true
			return one
		}
		global.usedOther = true
		return other
	}
	if globalBoth {
		if !global.usedOne {
			global.usedOne = true
			return one
		}
		if !global.usedOther {
			global.usedOther = true
			return other
		}
		return area
	}
	return area
}

type cheekPhraseSpec struct {
	phrase string
	side   cheekSideKind
}

func unknownCheekPhraseSpecs(en bool) []cheekPhraseSpec {
	if en {
		return []cheekPhraseSpec{
			{"left side of the image", cheekSideLeft},
			{"right side of the image", cheekSideRight},
			{"left side of the photo", cheekSideLeft},
			{"right side of the photo", cheekSideRight},
			{"left cheek", cheekSideLeft},
			{"right cheek", cheekSideRight},
			{"left-cheek", cheekSideLeft},
			{"right-cheek", cheekSideRight},
		}
	}
	return []cheekPhraseSpec{
		{"má bên trái ảnh", cheekSideLeft},
		{"má bên phải ảnh", cheekSideRight},
		{"vùng má bên trái", cheekSideLeft},
		{"vùng má bên phải", cheekSideRight},
		{"vùng má trái", cheekSideLeft},
		{"vùng má phải", cheekSideRight},
		{"má bên trái", cheekSideLeft},
		{"má bên phải", cheekSideRight},
		{"má trái", cheekSideLeft},
		{"má phải", cheekSideRight},
	}
}

func findCheekSideMentions(s string, en bool) []cheekSideMention {
	s = norm.NFC.String(s)
	var candidates []cheekSideMention
	for _, spec := range unknownCheekPhraseSpecs(en) {
		re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{M}])` + `(` + regexp.QuoteMeta(spec.phrase) + `)` + `($|[^\p{L}\p{M}])`)
		locs := re.FindAllStringSubmatchIndex(s, -1)
		for _, loc := range locs {
			if len(loc) < 8 {
				continue
			}
			phraseStart, phraseEnd := loc[4], loc[5]
			if phraseEnd <= phraseStart {
				continue
			}
			candidates = append(candidates, cheekSideMention{
				side:  spec.side,
				start: phraseStart,
				end:   phraseEnd,
			})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		li := candidates[i].end - candidates[i].start
		lj := candidates[j].end - candidates[j].start
		if li != lj {
			return li > lj
		}
		return candidates[i].start < candidates[j].start
	})
	var out []cheekSideMention
	for _, c := range candidates {
		if overlapsAny(c, out) {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].start < out[j].start })
	return out
}

func overlapsAny(m cheekSideMention, list []cheekSideMention) bool {
	for _, o := range list {
		if m.start < o.end && o.start < m.end {
			return true
		}
	}
	return false
}

func preserveLeadingSpace(orig, rewritten string) string {
	i := 0
	for i < len(orig) && (orig[i] == ' ' || orig[i] == '\t') {
		i++
	}
	if i == 0 {
		return rewritten
	}
	return orig[:i] + strings.TrimLeft(rewritten, " \t")
}

func polishUnknownCheekZoneNotesDTO(notes []dto.CoachZoneNote, en bool) {
	items := make([]map[string]any, len(notes))
	for i, n := range notes {
		items[i] = map[string]any{"zone": n.Zone, "note": n.Note}
	}
	polishUnknownCheekZoneNotes(items, en)
	for i := range notes {
		if s, ok := items[i]["note"].(string); ok {
			notes[i].Note = s
		}
	}
}

// polishUnknownCheekZoneNotes rewrites paired cheek zone notes when sides are unknown.
func polishUnknownCheekZoneNotes(items []map[string]any, en bool) {
	var leftIdx, rightIdx = -1, -1
	for i, it := range items {
		z, _ := it["zone"].(string)
		switch strings.ToLower(strings.TrimSpace(z)) {
		case "left_cheek":
			leftIdx = i
		case "right_cheek":
			rightIdx = i
		}
	}
	if leftIdx < 0 || rightIdx < 0 {
		for i := range items {
			note, _ := items[i]["note"].(string)
			items[i]["note"] = softenUnknownCheekSides(note, en)
		}
		return
	}
	leftNote, _ := items[leftIdx]["note"].(string)
	rightNote, _ := items[rightIdx]["note"].(string)
	if strings.TrimSpace(leftNote) == strings.TrimSpace(rightNote) {
		items[leftIdx]["note"] = softenUnknownCheekSides(leftNote, en)
		items[rightIdx]["note"] = softenUnknownCheekSides(rightNote, en)
		return
	}
	one := oneCheekVI
	other := otherCheekVI
	if en {
		one = oneCheekEN
		other = otherCheekEN
	}
	items[leftIdx]["note"] = polishUnknownSingleZoneNote(leftNote, en, one)
	items[rightIdx]["note"] = polishUnknownSingleZoneNote(rightNote, en, other)
	for i := range items {
		if i == leftIdx || i == rightIdx {
			continue
		}
		note, _ := items[i]["note"].(string)
		items[i]["note"] = softenUnknownCheekSides(note, en)
	}
}

func polishUnknownSingleZoneNote(note string, en bool, cheekLabel string) string {
	return capitalizeUnknownLeading(rewriteUnknownZoneNote(note, en, cheekLabel), en)
}

func rewriteUnknownZoneNote(note string, en bool, cheekLabel string) string {
	note = strings.TrimSpace(norm.NFC.String(note))
	if note == "" {
		return note
	}
	mentions := findCheekSideMentions(note, en)
	if len(mentions) == 0 {
		return note
	}
	sort.Slice(mentions, func(i, j int) bool { return mentions[i].start > mentions[j].start })
	out := note
	for _, m := range mentions {
		out = out[:m.start] + cheekLabel + out[m.end:]
	}
	out = collapseDoubledCheekArea(out, cheekLabel)
	return strings.TrimSpace(out)
}

func capitalizeUnknownLeading(s string, en bool) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return s
	}
	prefixes := []string{oneCheekVI, otherCheekVI, bothCheeksVI, cheekAreaVI}
	if en {
		prefixes = []string{oneCheekEN, otherCheekEN, bothCheeksEN, cheekAreaEN}
	}
	low := strings.ToLower(t)
	for _, p := range prefixes {
		if strings.HasPrefix(low, strings.ToLower(p)) {
			return capitalizeFirst(t)
		}
	}
	return s
}