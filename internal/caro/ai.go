package caro

import (
	"math/rand/v2"
	"slices"
	"time"
)

// Tier is an AI companion's hidden strength. It never appears in lobby
// presence or in any client payload.
type Tier string

const (
	TierTapSu   Tier = "tap_su"
	TierQuenTay Tier = "quen_tay"
	TierCaoThu  Tier = "cao_thu"
	TierTrum    Tier = "trum"
)

// thinkRange is the natural pause before a tier's move.
var thinkRange = map[Tier][2]time.Duration{
	TierTapSu:   {800 * time.Millisecond, 1500 * time.Millisecond},
	TierQuenTay: {1000 * time.Millisecond, 1800 * time.Millisecond},
	TierCaoThu:  {1400 * time.Millisecond, 2200 * time.Millisecond},
	TierTrum:    {1800 * time.Millisecond, 2500 * time.Millisecond},
}

// habits are how a casual tier plays, as percent chances. Both casual tiers
// always block a four and never set a double-threat trap.
type habits struct {
	takeWin, makeFour, blockThree, connect, loose int
}

var (
	tapSuHabits   = habits{takeWin: 80, makeFour: 50, blockThree: 25, connect: 20, loose: 55}
	quenTayHabits = habits{takeWin: 100, makeFour: 95, blockThree: 85, connect: 55, loose: 20}
)

// profile is how a searching tier plays.
type profile struct {
	depth, rootCap, nodeCap int
	// secondBest is the percent chance of playing the second-best move when
	// nothing is urgent, once midgame stones are on the board.
	secondBest, midgame int
	// forkBonus rewards a quiet move for each double threat it sets up.
	forkBonus int
	// defense and tempo, in percent, weigh the opponent's lines and the lines
	// of whoever moves next when the search scores a leaf. Zero scores both
	// sides alike.
	defense, tempo int
}

var (
	caoThuProfile = profile{depth: 2, rootCap: 12, nodeCap: 10, secondBest: 20, forkBonus: 25}
	trumProfile   = profile{depth: 4, rootCap: 18, nodeCap: 10, secondBest: 10, midgame: 4, forkBonus: 60, defense: 250, tempo: 300}
)

// ---- windows and incremental evaluation ----

// windows are every five-cell line; cellWindows lists the ones through a cell.
var (
	windows     [][run]int
	cellWindows [cells][]int
)

func init() {
	for i := range cells {
		at := cellOf(i)
		for _, d := range directions {
			var w [run]int
			ok := true
			for k := range run {
				j, in := indexOf(at.Row+k*d[0], at.Col+k*d[1])
				if !in {
					ok = false
					break
				}
				w[k] = j
			}
			if ok {
				for _, j := range w {
					cellWindows[j] = append(cellWindows[j], len(windows))
				}
				windows = append(windows, w)
			}
		}
	}
}

// windowValue scores a window that only one side occupies.
var windowValue = [run + 1]int{0, 1, 12, 140, 1800, 100000}

const winScore = 10_000_000

type position struct {
	// root is the side searching, set only when it weighs the sides unevenly.
	root           uint8
	defense, tempo int
	// side is each side's share of score.
	side  [3]int
	b     board
	count [][2]uint8
	// score is from X's side. fours counts windows one stone from five.
	score int
	fours [3]int
}

func newPosition(b *board) *position {
	p := &position{count: make([][2]uint8, len(windows))}
	for i, v := range b {
		if v != empty {
			p.play(i, v)
		}
	}
	return p
}

func scoreOf(c [2]uint8) int {
	switch {
	case c[0] > 0 && c[1] > 0:
		return 0
	case c[0] > 0:
		return windowValue[c[0]]
	default:
		return -windowValue[c[1]]
	}
}

func isFour(c [2]uint8, side int) bool { return c[side] == run-1 && c[1-side] == 0 }

func (p *position) play(i int, stone uint8)   { p.change(i, stone, 1) }
func (p *position) unplay(i int, stone uint8) { p.change(i, stone, -1) }

func (p *position) change(i int, stone uint8, delta int) {
	side := int(stone - stoneX)
	if delta > 0 {
		p.b[i] = stone
	} else {
		p.b[i] = empty
	}
	for _, w := range cellWindows[i] {
		c := &p.count[w]
		p.score -= scoreOf(*c)
		p.tally(*c, -1)
		for s := range 2 {
			if isFour(*c, s) {
				p.fours[s+1]--
			}
		}
		c[side] = uint8(int(c[side]) + delta)
		p.score += scoreOf(*c)
		p.tally(*c, 1)
		for s := range 2 {
			if isFour(*c, s) {
				p.fours[s+1]++
			}
		}
	}
}

func (p *position) tally(c [2]uint8, sign int) {
	if v := scoreOf(c); v > 0 {
		p.side[stoneX] += sign * v
	} else {
		p.side[stoneO] -= sign * v
	}
}

// leaf scores a quiet position for mover, who is to play. In free caro the
// side that did not start is behind, so a defender has to weigh the opponent's
// lines, and those of whoever moves next, above its own.
func (p *position) leaf(mover uint8) int {
	if p.root == empty {
		if mover == stoneX {
			return p.score
		}
		return -p.score
	}
	mine, theirs := p.side[p.root], p.side[other(p.root)]
	if mover == p.root {
		mine = mine * p.tempo / 100
	} else {
		theirs = theirs * p.tempo / 100
	}
	v := mine - theirs*p.defense/100
	if mover != p.root {
		return -v
	}
	return v
}

// completions are the empty cells where stone makes five right now.
func (p *position) completions(stone uint8) []int {
	if p.fours[stone] == 0 {
		return nil
	}
	side := int(stone - stoneX)
	var out []int
	for w, c := range p.count {
		if !isFour(c, side) {
			continue
		}
		for _, i := range windows[w] {
			if p.b[i] == empty && !slices.Contains(out, i) {
				out = append(out, i)
			}
		}
	}
	slices.Sort(out)
	return out
}

// gain ranks a candidate by what it adds for mover and denies the opponent.
func (p *position) gain(i int, mover uint8) int {
	side := int(mover - stoneX)
	total := 0
	for _, w := range cellWindows[i] {
		c := p.count[w]
		mine, theirs := c[side], c[1-side]
		if theirs == 0 {
			total += windowValue[mine+1] - windowValue[mine]
		}
		if mine == 0 && theirs > 0 {
			total += windowValue[theirs] * 9 / 10
		}
	}
	// Prefer the middle of the board when nothing else separates cells.
	at := cellOf(i)
	return total*4 + (size - abs(2*at.Row-(size-1))/2 - abs(2*at.Col-(size-1))/2)
}

// candidates are the empty cells within two steps of any stone, or the
// center on an empty board.
func candidates(b *board) []int {
	var near [cells]bool
	stones := false
	for i, v := range b {
		if v == empty {
			continue
		}
		stones = true
		at := cellOf(i)
		for dr := -2; dr <= 2; dr++ {
			for dc := -2; dc <= 2; dc++ {
				if j, ok := indexOf(at.Row+dr, at.Col+dc); ok && b[j] == empty {
					near[j] = true
				}
			}
		}
	}
	if !stones {
		return []int{centerCell}
	}
	out := make([]int, 0, cells)
	for i, ok := range near {
		if ok {
			out = append(out, i)
		}
	}
	return out
}

// ordered sorts list by gain for mover, best first, and keeps at most keep.
func (p *position) ordered(list []int, mover uint8, keep int) []int {
	type ranked struct{ cell, gain int }
	all := make([]ranked, len(list))
	for k, i := range list {
		all[k] = ranked{i, p.gain(i, mover)}
	}
	slices.SortFunc(all, func(a, b ranked) int {
		if a.gain != b.gain {
			return b.gain - a.gain
		}
		return a.cell - b.cell
	})
	if keep > 0 && len(all) > keep {
		all = all[:keep]
	}
	out := make([]int, len(all))
	for k, r := range all {
		out[k] = r.cell
	}
	return out
}

// search is negamax with alpha-beta. A side holding a four wins at once, and
// a side facing one may only answer it.
func (p *position) search(mover uint8, depth, ply, alpha, beta, width int) int {
	if p.fours[mover] > 0 {
		return winScore - ply
	}
	opp := other(mover)
	forced := p.completions(opp)
	if len(forced) > 1 {
		return -(winScore - ply - 1)
	}
	if depth <= 0 && len(forced) == 0 {
		return p.leaf(mover)
	}
	moves := forced
	if len(moves) == 0 {
		moves = p.ordered(candidates(&p.b), mover, width)
	}
	if len(moves) == 0 {
		return 0
	}
	best := -winScore * 2
	for _, m := range moves {
		p.play(m, mover)
		// A forced reply does not spend depth, but ply bounds the chain.
		next := depth - 1
		if len(forced) == 1 && ply < 12 {
			next = depth
		}
		score := -p.search(opp, next, ply+1, -beta, -alpha, width)
		p.unplay(m, mover)
		best = max(best, score)
		alpha = max(alpha, score)
		if alpha >= beta {
			break
		}
	}
	return best
}

// rank searches each root move and returns the best and the second best.
// second is -1 when there is no alternative that avoids a forced loss.
func (p *position) rank(moves []int, mover uint8, pr profile) (first, second int) {
	const low = -winScore * 3
	first, second = -1, -1
	p.root, p.defense, p.tempo = empty, pr.defense, pr.tempo
	if pr.defense > 0 {
		p.root = mover
	}
	firstScore, secondScore := low, low
	for _, m := range p.ordered(moves, mover, pr.rootCap) {
		p.play(m, mover)
		bonus := 0
		if pr.forkBonus > 0 {
			bonus = pr.forkBonus * min(4, forkCells(&p.b, mover))
		}
		// Only a score above the current second best has to be exact.
		alpha := max(secondScore-bonus, -winScore*2)
		score := -p.search(other(mover), pr.depth-1, 1, -winScore*2, -alpha, pr.nodeCap)
		p.unplay(m, mover)
		if abs(score) < winScore/2 {
			score += bonus
		}
		switch {
		case score > firstScore:
			second, secondScore = first, firstScore
			first, firstScore = m, score
		case score > secondScore:
			second, secondScore = m, score
		}
	}
	if secondScore <= -winScore/2 {
		second = -1
	}
	return first, second
}

// forkCells counts the cells where stone could set a double threat next turn.
func forkCells(b *board, stone uint8) int {
	n := 0
	for _, i := range candidates(b) {
		if shapeAt(b, i, stone).fork() {
			n++
		}
	}
	return n
}

// ---- threat shapes ----

type shape struct {
	five                         bool
	openFours, fours, openThrees int
}

// winsNext is a move that leaves two ways to make five, or a four backed by
// an open three.
func (s shape) winsNext() bool {
	return s.openFours > 0 || s.fours >= 2 || (s.fours >= 1 && s.openThrees >= 1)
}

// fork is a move that wins next turn or opens two threes (3-3).
func (s shape) fork() bool { return s.winsNext() || s.openThrees >= 2 }

// trap is two or more threatening lines from one stone: 3-3, 4-3, or 4-4.
func (s shape) trap() bool { return s.openFours+s.fours+s.openThrees >= 2 }

// shapeAt describes the threats stone would create by playing i.
func shapeAt(b *board, i int, stone uint8) shape {
	var out shape
	at := cellOf(i)
	for _, d := range directions {
		// line[4] is i. 1 is stone, 0 empty, -1 blocked.
		var line [9]int8
		for k := -4; k <= 4; k++ {
			j, ok := indexOf(at.Row+k*d[0], at.Col+k*d[1])
			switch {
			case !ok:
				line[k+4] = -1
			case k == 0 || b[j] == stone:
				line[k+4] = 1
			case b[j] != empty:
				line[k+4] = -1
			}
		}
		if throughCenter(&line) >= run {
			out.five = true
			continue
		}
		switch n := completionCount(&line); {
		case n >= 2:
			out.openFours++
			continue
		case n == 1:
			out.fours++
			continue
		}
		for k := range line {
			if line[k] != 0 {
				continue
			}
			line[k] = 1
			n := completionCount(&line)
			line[k] = 0
			if n >= 2 {
				out.openThrees++
				break
			}
		}
	}
	return out
}

// throughCenter is the length of the stone run through line[4].
func throughCenter(line *[9]int8) int {
	lo, hi := 4, 4
	for lo > 0 && line[lo-1] == 1 {
		lo--
	}
	for hi < 8 && line[hi+1] == 1 {
		hi++
	}
	return hi - lo + 1
}

// completionCount counts empty cells that would make a five containing the
// center.
func completionCount(line *[9]int8) int {
	n := 0
	for k := range line {
		if line[k] != 0 {
			continue
		}
		line[k] = 1
		if throughCenter(line) >= run {
			n++
		}
		line[k] = 0
	}
	return n
}

type threats struct {
	wins, winsNext, forks, traps, openFours, fours, threes []int
}

func threatsFor(b *board, moves []int, stone uint8) threats {
	var t threats
	for _, i := range moves {
		s := shapeAt(b, i, stone)
		if s.five {
			t.wins = append(t.wins, i)
			continue
		}
		if s.winsNext() {
			t.winsNext = append(t.winsNext, i)
		}
		if s.fork() {
			t.forks = append(t.forks, i)
		}
		if s.trap() {
			t.traps = append(t.traps, i)
		}
		if s.openFours > 0 {
			t.openFours = append(t.openFours, i)
		}
		if s.fours > 0 || s.openFours > 0 {
			t.fours = append(t.fours, i)
		}
		if s.openThrees > 0 {
			t.threes = append(t.threes, i)
		}
	}
	return t
}

// threeDefenses are the moves after which opp can no longer make an open four.
// openFours are the cells where opp can make one now; a stone of ours never
// creates a new one, so only those cells need checking.
func threeDefenses(b *board, moves, openFours []int, me uint8) []int {
	opp := other(me)
	var out []int
	for _, m := range moves {
		b[m] = me
		safe := true
		for _, r := range openFours {
			if r != m && shapeAt(b, r, opp).openFours > 0 {
				safe = false
				break
			}
		}
		b[m] = empty
		if safe {
			out = append(out, m)
		}
	}
	return out
}

// ---- tiers ----

// chooseMove picks a cell for stone me. The board must have an empty cell.
func chooseMove(b *board, me uint8, tier Tier, rng *rand.Rand) int {
	work := *b
	moves := candidates(&work)
	if len(moves) == 1 {
		return moves[0]
	}
	if len(moves) == 0 {
		i, _ := nearestEmpty(&work, centerCell)
		return i
	}
	switch tier {
	case TierTrum:
		return tactical(&work, moves, me, trumProfile, rng)
	case TierCaoThu:
		return tactical(&work, moves, me, caoThuProfile, rng)
	case TierQuenTay:
		return casual(&work, moves, me, quenTayHabits, rng)
	default:
		return casual(&work, moves, me, tapSuHabits, rng)
	}
}

// tactical answers urgent positions by rule and searches the rest. It never
// leaves a four or an open three unanswered unless it wins first.
func tactical(b *board, moves []int, me uint8, pr profile, rng *rand.Rand) int {
	opp := other(me)
	mine := threatsFor(b, moves, me)
	if len(mine.wins) > 0 {
		return mine.wins[0]
	}
	theirs := threatsFor(b, moves, opp)
	pos := newPosition(b)
	pick := func(list []int) int {
		if len(list) == 1 {
			return list[0]
		}
		first, _ := pos.rank(list, me, pr)
		return first
	}
	if len(theirs.wins) > 0 {
		return pick(theirs.wins)
	}
	if len(mine.winsNext) > 0 {
		return pos.ordered(mine.winsNext, me, 1)[0]
	}
	if len(theirs.openFours) > 0 {
		// The opponent has an open three.
		defense := threeDefenses(b, moves, theirs.openFours, me)
		if len(defense) == 0 {
			// Two open threes cannot both be blocked. Block one or race.
			defense = append(slices.Clone(theirs.openFours), mine.fours...)
		}
		return pick(defense)
	}
	if len(mine.forks) > 0 {
		return pos.ordered(mine.forks, me, 1)[0]
	}
	if len(theirs.forks) > 0 {
		// Occupy the fork, or take the initiative with a threat of our own.
		block := slices.Clone(theirs.forks)
		for _, m := range append(slices.Clone(mine.fours), mine.threes...) {
			if !slices.Contains(block, m) {
				block = append(block, m)
			}
		}
		return pick(block)
	}
	first, second := pos.rank(moves, me, pr)
	stones := 0
	for _, v := range b {
		if v != empty {
			stones++
		}
	}
	if second >= 0 && stones >= pr.midgame && rng.IntN(100) < pr.secondBest {
		return second
	}
	return first
}

// casual plays by habit. Whatever it fails to notice is also removed from the
// cells it may pick, so the miss rates are the ones listed in habits.
func casual(b *board, moves []int, me uint8, h habits, rng *rand.Rand) int {
	opp := other(me)
	mine := threatsFor(b, moves, me)
	theirs := threatsFor(b, moves, opp)
	pos := newPosition(b)
	notices := func(percent int) bool { return rng.IntN(100) < percent }
	without := func(list, drop []int) []int {
		return slices.DeleteFunc(slices.Clone(list), func(i int) bool { return slices.Contains(drop, i) })
	}

	var avoid []int
	if len(mine.wins) > 0 {
		if notices(h.takeWin) {
			return mine.wins[0]
		}
		avoid = append(avoid, mine.wins...)
	}
	if len(theirs.wins) > 0 {
		return theirs.wins[0]
	}
	avoid = append(avoid, mine.traps...)
	if fours := without(mine.openFours, avoid); len(fours) > 0 && notices(h.makeFour) {
		return fours[0]
	}
	if len(theirs.openFours) > 0 {
		defense := threeDefenses(b, moves, theirs.openFours, me)
		if notices(h.blockThree) && len(defense) > 0 {
			if quiet := without(defense, mine.traps); len(quiet) > 0 {
				defense = quiet
			}
			return pos.ordered(defense, me, 1)[0]
		}
		avoid = append(avoid, defense...)
		avoid = append(avoid, theirs.openFours...)
	}
	open := without(moves, avoid)
	if len(open) == 0 {
		open = moves
	}
	if threes := without(mine.threes, avoid); len(threes) > 0 && notices(h.connect) {
		return pos.ordered(threes, me, 1)[0]
	}
	if notices(h.loose) {
		top := pos.ordered(open, me, 8)
		return top[rng.IntN(len(top))]
	}
	top := pos.ordered(open, me, 3)
	// Weight the best cell most.
	switch roll := rng.IntN(10); {
	case roll < 7 || len(top) == 1:
		return top[0]
	case roll < 9 || len(top) == 2:
		return top[1]
	default:
		return top[2]
	}
}
