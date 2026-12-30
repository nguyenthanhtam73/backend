package ai

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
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
	en    bool
}

type cheekReplaceOp struct {
	start int
	end   int
	text  string
}

type readingOrderState struct {
	onlyOneSide  bool
	en           bool
	firstSide    cheekSideKind
	mentionCount int
}

func softenUnknownCheekSides(s string, preferEN bool) string {
	s = strings.TrimSpace(norm.NFC.String(s))
	if s == "" {
		return s
	}
	before := s
	s = trimPhotoEdgeAfterCheekArea(s)
	var ops []cheekReplaceOp
	ops = append(ops, findVIBothPhraseOps(s)...)
	ops = append(ops, findENBothPhraseOps(s)...)
	ops = append(ops, findENCheekOnPhotoEdgeOps(s)...)

	mentions := findAllCheekSideMentions(s)

	if len(mentions) > 0 {
		hasLeft := sidePresent(mentions, cheekSideLeft)
		hasRight := sidePresent(mentions, cheekSideRight)
		onlyOneSide := !(hasLeft && hasRight)

		consumed := make([]bool, len(mentions))
		markMentionsConsumedByOps(mentions, consumed, ops)

		for _, rng := range sentenceRanges(s) {
			ops = append(ops, findJoinedBothCheeksOps(s, mentions, consumed, rng[0], rng[1], preferEN)...)
		}
		markMentionsConsumedByOps(mentions, consumed, ops)

		st := &readingOrderState{onlyOneSide: onlyOneSide, en: preferEN}
		for i, m := range mentions {
			if consumed[i] {
				continue
			}
			clause := clauseAround(s, m.start, m.end)
			clauseBoth := sentenceHasBothCheeksColloquial(clause, preferEN)
			repl := st.nextReplacement(m.side, clauseBoth, m.en)
			op := mentionReplaceOp(s, m, repl, st)
			ops = append(ops, op)
		}
	}

	out := s
	if len(ops) > 0 {
		out = applyCheekReplaceOps(s, ops)
	}
	out = strings.TrimSpace(out)
	out = unknownCheekSideBackstop(out, preferEN)
	out = trimPhotoEdgeAfterCheekArea(out)
	out = strings.TrimSpace(out)
	return capitalizeCheekPolishSentences(before, out)
}

func trimPhotoEdgeAfterCheekArea(s string) string {
	reVI := regexp.MustCompile(`(?i)(vùng má)\s+(?:bên|phía)\s+(?:trái|phải)\s+ảnh`)
	s = reVI.ReplaceAllString(s, cheekAreaVI)
	reVI2 := regexp.MustCompile(`(?i)(vùng má)\s+má\s+bên\s+(?:trái|phải)\s+ảnh`)
	s = reVI2.ReplaceAllString(s, cheekAreaVI)
	reEN := regexp.MustCompile(`(?i)\b(cheeks?)\s*\(\s*left\s*/\s*right\s*\)`)
	s = reEN.ReplaceAllString(s, "$1")
	reEN2 := regexp.MustCompile(`(?i)\b(cheek area)\s+on the (?:left|right) side of the (?:image|photo)\b`)
	s = reEN2.ReplaceAllString(s, cheekAreaEN)
	return s
}

func findAllCheekSideMentions(s string) []cheekSideMention {
	vi := findCheekSideMentions(s, false)
	en := findCheekSideMentions(s, true)
	combined := append(vi, en...)
	sort.Slice(combined, func(i, j int) bool {
		li := combined[i].end - combined[i].start
		lj := combined[j].end - combined[j].start
		if li != lj {
			return li > lj
		}
		return combined[i].start < combined[j].start
	})
	var out []cheekSideMention
	for _, c := range combined {
		if overlapsAny(c, out) {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].start < out[j].start })
	return out
}

func mentionReplaceOp(s string, m cheekSideMention, repl string, st *readingOrderState) cheekReplaceOp {
	start, end := m.start, m.end
	if ns := absorbPrecedingENDeterminer(s, start); ns >= 0 {
		start = ns
	}
	if st.onlyOneSide && !st.en {
		if ns := absorbPrecedingBên(s, start); ns >= 0 {
			start = ns
		}
	}
	return cheekReplaceOp{start: start, end: end, text: repl}
}

func absorbPrecedingENDeterminer(s string, mentionStart int) int {
	if mentionStart <= 0 {
		return -1
	}
	look := s[:mentionStart]
	loc := regexp.MustCompile(`(?i)((?:the|your|my|his|her|their))\s+$`).FindStringSubmatchIndex(look)
	if loc == nil || len(loc) < 4 {
		return -1
	}
	detStart := loc[2]
	before := strings.TrimSpace(look[:detStart])
	if before != "" && regexp.MustCompile(`(?i)(?:^|\s)(on|of|in|at|to|from|with|for)$`).MatchString(before) {
		return -1
	}
	return detStart
}

func sentenceHasBothCheeksColloquial(clause string, en bool) bool {
	if en {
		return regexp.MustCompile(`(?i)\bboth\s+cheeks?\b`).MatchString(clause)
	}
	patterns := []string{
		`(?i)(^|[^\p{L}\p{M}])cả\s+hai\s+bên\s+má($|[^\p{L}\p{M}])`,
		`(?i)(^|[^\p{L}\p{M}])cả\s+hai\s+má($|[^\p{L}\p{M}])`,
		`(?i)(^|[^\p{L}\p{M}])hai\s+bên\s+má($|[^\p{L}\p{M}])`,
		`(?i)(^|[^\p{L}\p{M}])hai\s+má($|[^\p{L}\p{M}])`,
	}
	for _, p := range patterns {
		if regexp.MustCompile(p).MatchString(clause) {
			return true
		}
	}
	return false
}

func absorbPrecedingBên(s string, mentionStart int) int {
	if mentionStart <= 0 {
		return -1
	}
	look := s[:mentionStart]
	if loc := regexp.MustCompile(`(?i)ở\s+bên\s+$`).FindStringIndex(look); loc != nil {
		return loc[0] + len("ở ")
	}
	if loc := regexp.MustCompile(`(?i)\bbên\s+$`).FindStringIndex(look); loc != nil {
		return loc[0]
	}
	return -1
}

func polishSentenceRanges(s string) [][2]int {
	var ranges [][2]int
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '\n' || r == '!' || r == '?' {
			if i > start {
				ranges = append(ranges, [2]int{start, i})
			}
			i += size
			start = i
			continue
		}
		if r == '.' && !isCheekPolishAbbrevPeriod(s, i) {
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

func isCheekPolishAbbrevPeriod(s string, dotIdx int) bool {
	if dotIdx+1 < len(s) {
		r1, n1 := utf8.DecodeRuneInString(s[dotIdx+1:])
		if unicode.IsLetter(r1) && dotIdx+1+n1 < len(s) && s[dotIdx+1+n1] == '.' {
			return true
		}
	}
	end := dotIdx
	start := dotIdx
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:start])
		if !unicode.IsLetter(r) && r != '.' {
			break
		}
		start -= size
	}
	token := strings.TrimSpace(s[start:end])
	low := strings.ToLower(token)
	switch low {
	case "e.g", "i.e", "vd", "v.v":
		return true
	}
	return false
}

func sentenceRanges(s string) [][2]int {
	return sentenceRangesWithDelims(s, ".!?;\n")
}

func sentenceRangesWithDelims(s, delims string) [][2]int {
	var ranges [][2]int
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if strings.ContainsRune(delims, r) {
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

func findENCheekOnPhotoEdgeOps(s string) []cheekReplaceOp {
	re := regexp.MustCompile(`(?i)cheek on the (left|right) side of the (image|photo)`)
	var ops []cheekReplaceOp
	locs := re.FindAllStringIndex(s, -1)
	for _, loc := range locs {
		ops = append(ops, cheekReplaceOp{start: loc[0], end: loc[1], text: cheekAreaEN})
	}
	return mergeNonOverlappingOps(ops)
}

func findENBothPhraseOps(s string) []cheekReplaceOp {
	lc := `left(?:[\s-]hand)?[\s-]cheek`
	rc := `right(?:[\s-]hand)?[\s-]cheek`
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bboth\s+the\s+` + lc + `\s+and\s+the\s+` + rc + `\b`),
		regexp.MustCompile(`(?i)\bboth\s+` + lc + `\s+and\s+` + rc + `\b`),
		regexp.MustCompile(`(?i)\bboth\s+the\s+left[\s-]cheek\s+and\s+the\s+right[\s-]cheek\b`),
		regexp.MustCompile(`(?i)\bboth\s+left[\s-]cheek\s+and\s+right[\s-]cheek\b`),
		regexp.MustCompile(`(?i)\bboth\s+left\s+and\s+right\s+cheeks?\b`),
		regexp.MustCompile(`(?i)\bthe\s+left\s+and\s+the\s+right\s+cheeks?\b`),
		regexp.MustCompile(`(?i)\bthe\s+left\s+and\s+the\s+right\s+cheek\b`),
		regexp.MustCompile(`(?i)\bthe\s+left\s+and\s+right\s+cheeks?\b`),
		regexp.MustCompile(`(?i)\bleft\s+and\s+right\s+cheeks?\b`),
		regexp.MustCompile(`(?i)\bright\s+and\s+left\s+cheeks?\b`),
		regexp.MustCompile(`(?i)\bleft\s*/\s*right\s+cheeks?\b`),
	}
	return bothPhraseOpsFromPatterns(s, patterns, "both cheeks")
}

func findVIBothPhraseOps(s string) []cheekReplaceOp {
	var ops []cheekReplaceOp
	fixed := []*regexp.Regexp{
		regexp.MustCompile(`(?i)cả\s+hai\s+má\s+trái\s+và\s+má\s+phải`),
		regexp.MustCompile(`(?i)hai\s+má\s+trái\s+và\s+má\s+phải`),
		regexp.MustCompile(`(?i)hai\s+má\s+trái\s+phải`),
		regexp.MustCompile(`(?i)má\s+trái\s*/\s*phải`),
		regexp.MustCompile(`(?i)má\s+phải\s*/\s*trái`),
		regexp.MustCompile(`(?i)má\s+trái\s+và\s+phải`),
		regexp.MustCompile(`(?i)má\s+phải\s+và\s+trái`),
		regexp.MustCompile(`(?i)má\s+trái\s*,\s*phải`),
		regexp.MustCompile(`(?i)má\s+trái\s*[-–]\s*phải`),
		regexp.MustCompile(`(?i)má\s+phải\s*[-–]\s*trái`),
	}
	for _, re := range fixed {
		for _, loc := range re.FindAllStringIndex(s, -1) {
			repl := bothCheeksVI
			if strings.HasPrefix(strings.ToLower(s[loc[0]:loc[1]]), "cả") {
				repl = "Cả hai bên má"
			}
			ops = append(ops, cheekReplaceOp{start: loc[0], end: loc[1], text: repl})
		}
	}
	return mergeNonOverlappingOps(ops)
}

func clauseAround(s string, start, end int) string {
	rng := sentenceRanges(s)
	for _, r := range rng {
		if start >= r[0] && end <= r[1] {
			return s[r[0]:r[1]]
		}
	}
	return s
}

func bothPhraseOpsFromPatterns(s string, patterns []*regexp.Regexp, repl string) []cheekReplaceOp {
	var ops []cheekReplaceOp
	for _, re := range patterns {
		for _, loc := range re.FindAllStringIndex(s, -1) {
			text := repl
			if loc[0] < len(s) {
				r, _ := utf8.DecodeRuneInString(s[loc[0]:])
				if unicode.IsUpper(r) {
					text = capitalizeFirst(repl)
				}
			}
			ops = append(ops, cheekReplaceOp{start: loc[0], end: loc[1], text: text})
		}
	}
	return mergeNonOverlappingOps(ops)
}

func findJoinedBothCheeksOps(s string, mentions []cheekSideMention, consumed []bool, sentStart, sentEnd int, en bool) []cheekReplaceOp {
	clause := s[sentStart:sentEnd]
	if !clauseHasBothMarker(clause, en) {
		return nil
	}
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
			if !cheekDirectJoinConnector(s[first.end:second.start], en) {
				continue
			}
			spanStart := joinedSubjectSpanStart(s, first.start, en)
			both := joinedBothReplacement(s, spanStart, first.start, en)
			ops = append(ops, cheekReplaceOp{start: spanStart, end: second.end, text: both})
		}
	}
	return mergeNonOverlappingOps(ops)
}

func clauseHasBothMarker(clause string, en bool) bool {
	if en {
		return regexp.MustCompile(`(?i)\bboth\b`).MatchString(clause)
	}
	re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{M}])(đều|cùng|cả)($|[^\p{L}\p{M}])`)
	return re.MatchString(clause)
}

func joinedBothReplacement(s string, spanStart, firstStart int, en bool) string {
	prefix := strings.TrimSpace(s[spanStart:firstStart])
	if en {
		if regexp.MustCompile(`(?i)^both$`).MatchString(prefix) {
			return "Both cheeks"
		}
		return bothCheeksEN
	}
	if regexp.MustCompile(`(?i)^cả(\s+hai)?$`).MatchString(prefix) {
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

func cheekDirectJoinConnector(between string, en bool) bool {
	between = strings.TrimSpace(between)
	if between == "" {
		return true
	}
	if en {
		return regexp.MustCompile(`(?i)^and$`).MatchString(between) ||
			regexp.MustCompile(`(?i)^(and|/|\s)+$`).MatchString(strings.ReplaceAll(between, " ", ""))
	}
	compact := strings.ReplaceAll(between, " ", "")
	return regexp.MustCompile(`(?i)^(lẫn|và|/|\s+)$`).MatchString(compact) ||
		regexp.MustCompile(`(?i)^(lẫn|và)$`).MatchString(between)
}

func joinedSubjectSpanStart(s string, mentionStart int, en bool) int {
	look := s
	if mentionStart < len(s) {
		look = s[:mentionStart]
	}
	if en {
		if loc := regexp.MustCompile(`(?i)\bboth\s*$`).FindStringIndex(look); loc != nil {
			return loc[0]
		}
		return mentionStart
	}
	if loc := regexp.MustCompile(`(?i)\bcả(\s+hai)?\s*$`).FindStringIndex(look); loc != nil {
		return loc[0]
	}
	return mentionStart
}

func (st *readingOrderState) nextReplacement(side cheekSideKind, clauseBoth bool, mentionEN bool) string {
	if st.onlyOneSide {
		if clauseBoth {
			if mentionEN {
				return oneCheekEN
			}
			return oneCheekVI
		}
		if mentionEN {
			return cheekAreaEN
		}
		return cheekAreaVI
	}
	st.mentionCount++
	if st.mentionCount == 1 {
		st.firstSide = side
		if mentionEN {
			return oneCheekEN
		}
		return oneCheekVI
	}
	if st.mentionCount == 2 && side != st.firstSide {
		if mentionEN {
			return otherCheekEN
		}
		return otherCheekVI
	}
	if mentionEN {
		return oneCheekEN
	}
	return oneCheekVI
}

func capitalizeUnknownSentenceStarts(s string, en bool) string {
	phrases := []string{oneCheekVI, otherCheekVI, bothCheeksVI, cheekAreaVI, "Cả hai bên má"}
	if en {
		phrases = []string{oneCheekEN, otherCheekEN, cheekAreaEN}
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
			{"left-hand cheek", cheekSideLeft},
			{"right-hand cheek", cheekSideRight},
			{"left hand cheek", cheekSideLeft},
			{"right hand cheek", cheekSideRight},
			{"left cheek", cheekSideLeft},
			{"right cheek", cheekSideRight},
			{"left-cheek", cheekSideLeft},
			{"right-cheek", cheekSideRight},
		}
	}
	return []cheekPhraseSpec{
		{"má bên trái ảnh", cheekSideLeft},
		{"má bên phải ảnh", cheekSideRight},
		{"má trái ảnh", cheekSideLeft},
		{"má phải ảnh", cheekSideRight},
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
		for _, loc := range re.FindAllStringSubmatchIndex(s, -1) {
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
				en:    en,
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
	before := note
	out := rewriteUnknownZoneNote(note, en, cheekLabel)
	return capitalizeCheekPolishSentences(before, out)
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

func unknownCheekSideBackstop(s string, preferEN bool) string {
	for _, spec := range unknownCheekPhraseSpecs(false) {
		s = replaceBoundedPhrase(s, spec.phrase, cheekAreaVI)
	}
	for _, spec := range unknownCheekPhraseSpecs(true) {
		s = replaceBoundedPhrase(s, spec.phrase, cheekAreaEN)
	}
	for _, p := range []string{
		"cheek on the left side of the image", "cheek on the right side of the image",
		"cheek on the left side of the photo", "cheek on the right side of the photo",
	} {
		s = replaceBoundedPhrase(s, p, cheekAreaEN)
	}
	s = collapseCheekCopyGlitches(s)
	if preferEN {
		s = collapseDoubledCheekArea(s, cheekAreaEN)
	} else {
		s = collapseDoubledCheekArea(s, cheekAreaVI)
	}
	return s
}

func collapseCheekCopyGlitches(s string) string {
	for strings.Contains(strings.ToLower(s), "the the ") {
		s = regexp.MustCompile(`(?i)\bthe the\b`).ReplaceAllString(s, "the")
	}
	for strings.Contains(strings.ToLower(s), "hai hai ") {
		s = regexp.MustCompile(`(?i)\bhai hai\b`).ReplaceAllString(s, "hai")
	}
	s = collapseDoubledCheekArea(s, cheekAreaVI)
	s = strings.ReplaceAll(s, "vùng "+cheekAreaVI, cheekAreaVI)
	s = collapseDoubledCheekArea(s, cheekAreaEN)
	return s
}

// residualCheekSideWording reports cheek-specific side leaks after polish.
func residualCheekSideWording(s string) bool {
	low := strings.ToLower(norm.NFC.String(s))
	for _, p := range []string{
		"má trái", "má phải", "má bên trái", "má bên phải",
		"left cheek", "right cheek",
		"left-hand cheek", "right-hand cheek",
	} {
		if strings.Contains(low, p) {
			return true
		}
	}
	return false
}

func capitalizeUnknownLeading(s string, en bool) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return s
	}
	prefixes := []string{oneCheekVI, otherCheekVI, bothCheeksVI, cheekAreaVI, "Cả hai bên má"}
	if en {
		prefixes = []string{oneCheekEN, otherCheekEN, bothCheeksEN, cheekAreaEN, "Both cheeks"}
	}
	low := strings.ToLower(t)
	for _, p := range prefixes {
		if strings.HasPrefix(low, strings.ToLower(p)) {
			return capitalizeFirst(t)
		}
	}
	return s
}
