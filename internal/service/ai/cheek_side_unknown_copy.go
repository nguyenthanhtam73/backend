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
	oneCheekVI     = "một bên má"
	otherCheekVI   = "bên còn lại"
	bothCheeksVI   = "hai bên má"
	sameCheekVI    = "bên má đó"
	oneCheekEN     = "one cheek"
	otherCheekEN   = "the other"
	bothCheeksEN   = "both cheeks"
	sameCheekEN = "that cheek"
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

type cheekReplaceOp struct {
	start int
	end   int
	text  string
}

type readingOrderState struct {
	onlyOneSide bool
	en          bool
	firstSide   cheekSideKind
	hasFirst    bool
	hasOther    bool
}

func softenUnknownCheekSides(s string, en bool) string {
	s = strings.TrimSpace(norm.NFC.String(s))
	if s == "" {
		return s
	}
	var ops []cheekReplaceOp
	if en {
		ops = append(ops, findENBothPhraseOps(s)...)
	} else {
		ops = append(ops, findVIBothPhraseOps(s)...)
	}

	mentions := findCheekSideMentions(s, en)
	if len(mentions) == 0 && len(ops) == 0 {
		return s
	}

	if len(mentions) > 0 {
		hasLeft := sidePresent(mentions, cheekSideLeft)
		hasRight := sidePresent(mentions, cheekSideRight)
		onlyOneSide := !(hasLeft && hasRight)

		consumed := make([]bool, len(mentions))
		markMentionsConsumedByOps(mentions, consumed, ops)

		for _, rng := range sentenceRanges(s) {
			ops = append(ops, findJoinedBothCheeksOps(s, mentions, consumed, rng[0], rng[1], en)...)
		}
		markMentionsConsumedByOps(mentions, consumed, ops)

		st := &readingOrderState{onlyOneSide: onlyOneSide, en: en}
		for i, m := range mentions {
			if consumed[i] {
				continue
			}
			ops = append(ops, cheekReplaceOp{
				start: m.start,
				end:   m.end,
				text:  st.nextReplacement(m.side),
			})
		}
	}

	if len(ops) == 0 {
		return s
	}

	out := applyCheekReplaceOps(s, ops)
	out = capitalizeUnknownSentenceStarts(out, en)
	repl := cheekAreaVI
	if en {
		repl = cheekAreaEN
	}
	return capitalizeLeadingCheekArea(strings.TrimSpace(out), repl)
}

func sentenceRanges(s string) [][2]int {
	var ranges [][2]int
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '.' || r == '!' || r == '?' || r == ';' || r == '\n' {
			if i > start {
				ranges = append(ranges, [2]int{start, i})
			}
			i += size
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		ranges = append(ranges, [2]int{start, len(s)})
	}
	return ranges
}

func applyCheekReplaceOps(s string, ops []cheekReplaceOp) string {
	sort.Slice(ops, func(i, j int) bool { return ops[i].start > ops[j].start })
	out := s
	for _, op := range ops {
		if op.start < 0 || op.end > len(out) || op.start > op.end {
			continue
		}
		out = out[:op.start] + op.text + out[op.end:]
	}
	return out
}

func markMentionsConsumedByOps(mentions []cheekSideMention, consumed []bool, ops []cheekReplaceOp) {
	for i, m := range mentions {
		if consumed[i] {
			continue
		}
		for _, op := range ops {
			if op.start <= m.start && m.end <= op.end {
				consumed[i] = true
				break
			}
		}
	}
}

func findENBothPhraseOps(s string) []cheekReplaceOp {
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bboth\s+left[\s-]cheek\s+and\s+right[\s-]cheek\b`),
		regexp.MustCompile(`(?i)\bboth\s+left\s+and\s+right\s+cheeks?\b`),
		regexp.MustCompile(`(?i)\bthe\s+left\s+and\s+right\s+cheeks?\b`),
		regexp.MustCompile(`(?i)\bleft\s+and\s+right\s+cheeks?\b`),
		regexp.MustCompile(`(?i)\bright\s+and\s+left\s+cheeks?\b`),
		regexp.MustCompile(`(?i)\bleft\s*/\s*right\s+cheeks?\b`),
	}
	return bothPhraseOpsFromPatterns(s, patterns, "both cheeks")
}

func findVIBothPhraseOps(s string) []cheekReplaceOp {
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?i)hai\s+má\s+trái\s+phải`),
		regexp.MustCompile(`(?i)má\s+trái\s+và\s+phải`),
		regexp.MustCompile(`(?i)má\s+phải\s+và\s+trái`),
		regexp.MustCompile(`(?i)má\s+trái\s*/\s*phải`),
	}
	return bothPhraseOpsFromPatterns(s, patterns, bothCheeksVI)
}

func bothPhraseOpsFromPatterns(s string, patterns []*regexp.Regexp, repl string) []cheekReplaceOp {
	var ops []cheekReplaceOp
	for _, re := range patterns {
		locs := re.FindAllStringIndex(s, -1)
		for _, loc := range locs {
			ops = append(ops, cheekReplaceOp{start: loc[0], end: loc[1], text: repl})
		}
	}
	return mergeNonOverlappingOps(ops)
}

func findJoinedBothCheeksOps(s string, mentions []cheekSideMention, consumed []bool, sentStart, sentEnd int, en bool) []cheekReplaceOp {
	var inSent []int
	for i, m := range mentions {
		if consumed[i] {
			continue
		}
		if m.start >= sentStart && m.end <= sentEnd {
			inSent = append(inSent, i)
		}
	}
	var ops []cheekReplaceOp
	for ai := 0; ai < len(inSent); ai++ {
		for bi := ai + 1; bi < len(inSent); bi++ {
			first, second := mentions[inSent[ai]], mentions[inSent[bi]]
			if first.start > second.start {
				first, second = second, first
			}
			if first.side == second.side {
				continue
			}
			if !cheekJoinConnector(s[first.end:second.start], en) {
				continue
			}
			spanStart := joinedSubjectSpanStart(s, first.start, en)
			both := joinedBothReplacement(s, spanStart, first.start, en)
			ops = append(ops, cheekReplaceOp{start: spanStart, end: second.end, text: both})
		}
	}
	return mergeNonOverlappingOps(ops)
}

func joinedBothReplacement(s string, spanStart, firstStart int, en bool) string {
	prefix := strings.TrimSpace(s[spanStart:firstStart])
	if en {
		if regexp.MustCompile(`(?i)^both$`).MatchString(prefix) {
			return "Both cheeks"
		}
		return bothCheeksEN
	}
	if regexp.MustCompile(`(?i)^cả$`).MatchString(prefix) {
		return "Cả hai bên má"
	}
	return bothCheeksVI
}

func mergeNonOverlappingOps(ops []cheekReplaceOp) []cheekReplaceOp {
	if len(ops) == 0 {
		return nil
	}
	sort.Slice(ops, func(i, j int) bool {
		if ops[i].start != ops[j].start {
			return ops[i].start < ops[j].start
		}
		return ops[i].end > ops[j].end
	})
	var out []cheekReplaceOp
	for _, op := range ops {
		overlap := false
		for _, kept := range out {
			if op.start < kept.end && kept.start < op.end {
				overlap = true
				break
			}
		}
		if !overlap {
			out = append(out, op)
		}
	}
	return out
}

func cheekJoinConnector(between string, en bool) bool {
	between = strings.TrimSpace(between)
	if between == "" {
		return true
	}
	if en {
		return regexp.MustCompile(`(?i)^(and|/|,)+$`).MatchString(strings.ReplaceAll(between, " ", "")) ||
			regexp.MustCompile(`(?i)^and$`).MatchString(between)
	}
	compact := strings.ReplaceAll(between, " ", "")
	return regexp.MustCompile(`(?i)^(lẫn|và|/|,)+$`).MatchString(compact) ||
		regexp.MustCompile(`(?i)^(lẫn|và)$`).MatchString(between)
}

func joinedSubjectSpanStart(s string, mentionStart int, en bool) int {
	look := s
	if mentionStart < len(s) {
		look = s[:mentionStart]
	}
	if en {
		re := regexp.MustCompile(`(?i)\bboth\s*$`)
		if loc := re.FindStringIndex(look); loc != nil {
			return loc[0]
		}
		return mentionStart
	}
	trim := strings.TrimSpace(look)
	if regexp.MustCompile(`(?i)^cả$`).MatchString(trim) {
		return strings.Index(look, trim)
	}
	if loc := regexp.MustCompile(`(?i)\bcả\s*$`).FindStringIndex(look); loc != nil {
		return loc[0]
	}
	return mentionStart
}

func (st *readingOrderState) nextReplacement(side cheekSideKind) string {
	if st.onlyOneSide {
		if st.en {
			return cheekAreaEN
		}
		return cheekAreaVI
	}
	if !st.hasFirst {
		st.hasFirst = true
		st.firstSide = side
		if st.en {
			return oneCheekEN
		}
		return oneCheekVI
	}
	if side != st.firstSide && !st.hasOther {
		st.hasOther = true
		if st.en {
			return otherCheekEN
		}
		return otherCheekVI
	}
	if st.en {
		return sameCheekEN
	}
	return sameCheekVI
}

func capitalizeUnknownSentenceStarts(s string, en bool) string {
	phrases := []string{oneCheekVI, otherCheekVI, bothCheeksVI, sameCheekVI, cheekAreaVI, "Cả hai bên má"}
	if en {
		phrases = []string{oneCheekEN, otherCheekEN, bothCheeksEN, sameCheekEN, cheekAreaEN, "both cheeks", "Both cheeks"}
	}
	for _, p := range phrases {
		pat := regexp.MustCompile(`(^|[.!?;\n]+\s+)(` + regexp.QuoteMeta(p) + `)`)
		s = pat.ReplaceAllStringFunc(s, func(m string) string {
			sub := pat.FindStringSubmatch(m)
			if len(sub) < 3 {
				return m
			}
			return sub[1] + capitalizeFirst(sub[2])
		})
	}
	return s
}

func sidePresent(ms []cheekSideMention, want cheekSideKind) bool {
	for _, m := range ms {
		if m.side == want {
			return true
		}
	}
	return false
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
	return capitalizeUnknownSentenceStarts(rewriteUnknownZoneNote(note, en, cheekLabel), en)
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
	prefixes := []string{oneCheekVI, otherCheekVI, bothCheeksVI, sameCheekVI, cheekAreaVI, "Cả hai bên má"}
	if en {
		prefixes = []string{oneCheekEN, otherCheekEN, bothCheeksEN, sameCheekEN, cheekAreaEN, "Both cheeks"}
	}
	low := strings.ToLower(t)
	for _, p := range prefixes {
		if strings.HasPrefix(low, strings.ToLower(p)) {
			return capitalizeFirst(t)
		}
	}
	return s
}