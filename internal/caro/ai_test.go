package caro

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func testRand(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, seed*2654435761+1)) }

// threatPosition is a board where X has the given open line or four, plus a
// few scattered stones, and O to move has no win or forced win of its own.
func threatPosition(rng *rand.Rand, length int, blockedEnd bool) (*board, bool) {
	var b board
	d := directions[rng.IntN(len(directions))]
	row, col := rng.IntN(size), rng.IntN(size)
	for k := -1; k <= length; k++ {
		j, ok := indexOf(row+k*d[0], col+k*d[1])
		if !ok {
			return nil, false
		}
		if k >= 0 && k < length {
			b[j] = stoneX
		}
		if k == -1 && blockedEnd {
			b[j] = stoneO
		}
	}
	// An open line needs both ends to stay usable.
	reserved := map[int]bool{}
	for k := -2; k <= length+1; k++ {
		if j, ok := indexOf(row+k*d[0], col+k*d[1]); ok {
			reserved[j] = true
		}
	}
	for n := rng.IntN(5); n > 0; {
		j := rng.IntN(cells)
		if b[j] == empty && !reserved[j] {
			b[j] = [...]uint8{stoneX, stoneO}[n%2]
			n--
		}
	}
	mine := threatsFor(&b, candidates(&b), stoneO)
	if len(mine.wins) > 0 || len(mine.winsNext) > 0 {
		return nil, false
	}
	theirs := threatsFor(&b, candidates(&b), stoneX)
	if length == 4 {
		return &b, len(theirs.wins) == 1
	}
	return &b, len(theirs.wins) == 0 && len(theirs.openFours) > 0 && len(threeDefenses(&b, candidates(&b), theirs.openFours, stoneO)) > 0
}

// blockRate is how often tier answers the threat over n random positions.
func blockRate(t *testing.T, tier Tier, length, n int) float64 {
	t.Helper()
	rng := testRand(uint64(length) * 77)
	blocked, seen := 0, 0
	for seen < n {
		b, ok := threatPosition(rng, length, length == 4)
		if !ok {
			continue
		}
		seen++
		move := chooseMove(b, stoneO, tier, rng)
		if b[move] != empty {
			t.Fatalf("%s played an occupied cell", tier)
		}
		b[move] = stoneO
		left := threatsFor(b, candidates(b), stoneX)
		if (length == 4 && len(left.wins) == 0) || (length == 3 && len(left.openFours) == 0) {
			blocked++
		}
	}
	return float64(blocked) / float64(n)
}

func winRate(t *testing.T, tier Tier, n int) float64 {
	t.Helper()
	b := boardOf(line(5, 2, 0, 1, 4), [][2]int{{6, 2}, {6, 3}, {6, 4}, {6, 5}})
	rng := testRand(9)
	won := 0
	for range n {
		move := chooseMove(b, stoneO, tier, rng)
		if move == at(6, 1) || move == at(6, 6) {
			won++
		}
	}
	return float64(won) / float64(n)
}

func between(t *testing.T, name string, got, low, high float64) {
	t.Helper()
	if got < low || got > high {
		t.Fatalf("%s: %.3f, want %.2f..%.2f", name, got, low, high)
	}
}

func TestTapSuBlocksFoursButOftenMissesThrees(t *testing.T) {
	between(t, "blocks four", blockRate(t, TierTapSu, 4, 300), 1, 1)
	between(t, "blocks open three", blockRate(t, TierTapSu, 3, 600), 0.18, 0.33)
	between(t, "takes the win", winRate(t, TierTapSu, 600), 0.72, 0.88)
}

func TestQuenTayBlocksFoursAndMostThrees(t *testing.T) {
	between(t, "blocks four", blockRate(t, TierQuenTay, 4, 300), 1, 1)
	between(t, "blocks open three", blockRate(t, TierQuenTay, 3, 600), 0.78, 0.92)
	between(t, "takes the win", winRate(t, TierQuenTay, 100), 1, 1)
}

func TestCaoThuAndTrumNeverMissThreats(t *testing.T) {
	for _, tier := range []Tier{TierCaoThu, TierTrum} {
		between(t, string(tier)+" blocks four", blockRate(t, tier, 4, 120), 1, 1)
		between(t, string(tier)+" blocks open three", blockRate(t, tier, 3, 250), 1, 1)
		between(t, string(tier)+" takes the win", winRate(t, tier, 20), 1, 1)
	}
}

func TestTrumBlocksBrokenThreesAndForks(t *testing.T) {
	for name, stones := range map[string][][2]int{
		"gap":           {{4, 2}, {4, 4}, {4, 5}},
		"diagonal gap":  {{2, 2}, {3, 3}, {5, 5}},
		"anti-diagonal": {{3, 6}, {4, 5}, {5, 4}},
	} {
		for seed := range uint64(40) {
			b := boardOf(stones, [][2]int{{0, 0}, {9, 9}})
			b[chooseMove(b, stoneO, TierTrum, testRand(seed))] = stoneO
			if left := threatsFor(b, candidates(b), stoneX); len(left.openFours) != 0 {
				t.Fatalf("%s seed %d left an open three", name, seed)
			}
		}
	}
}

func TestTrumPlaysDoubleThreats(t *testing.T) {
	cases := []struct {
		name string
		x, o [][2]int
		want [2]int
	}{
		{
			// Two twos meet at (4,4): playing it opens two threes.
			name: "3-3",
			o:    [][2]int{{4, 2}, {4, 3}, {2, 4}, {3, 4}},
			x:    [][2]int{{0, 0}, {0, 9}, {9, 0}, {9, 9}},
			want: [2]int{4, 4},
		},
		{
			// A blocked three and an open two meet at (4,5): four and three.
			name: "4-3",
			o:    [][2]int{{4, 2}, {4, 3}, {4, 4}, {2, 5}, {3, 5}},
			x:    [][2]int{{4, 1}, {0, 0}, {0, 9}, {9, 0}, {9, 9}},
			want: [2]int{4, 5},
		},
	}
	for _, c := range cases {
		for seed := range uint64(40) {
			b := boardOf(c.x, c.o)
			move := chooseMove(b, stoneO, TierTrum, testRand(seed))
			if !shapeAt(b, move, stoneO).trap() {
				t.Fatalf("%s seed %d: played %v, not a double threat like %v", c.name, seed, cellOf(move), c.want)
			}
		}
	}
}

func TestTrumStopsTheOpponentsDoubleThreat(t *testing.T) {
	x := [][2]int{{4, 2}, {4, 3}, {2, 4}, {3, 4}}
	o := [][2]int{{0, 0}, {0, 9}, {9, 9}}
	for seed := range uint64(40) {
		b := boardOf(x, o)
		move := chooseMove(b, stoneO, TierTrum, testRand(seed))
		b[move] = stoneO
		if left := threatsFor(b, candidates(b), stoneX); len(left.forks) != 0 {
			t.Fatalf("seed %d: %v leaves a double threat", seed, cellOf(move))
		}
	}
}

func TestQuenTayNeverSetsDoubleThreats(t *testing.T) {
	rng := testRand(5)
	checked := 0
	for checked < 400 {
		var b board
		for n := 6 + rng.IntN(14); n > 0; {
			j := at(2+rng.IntN(6), 2+rng.IntN(6))
			if b[j] == empty {
				b[j] = [...]uint8{stoneX, stoneO}[n%2]
				n--
			}
		}
		moves := candidates(&b)
		mine := threatsFor(&b, moves, stoneO)
		if len(mine.traps) == 0 || len(mine.wins) > 0 || len(threatsFor(&b, moves, stoneX).wins) > 0 {
			continue
		}
		checked++
		move := chooseMove(&b, stoneO, TierQuenTay, rng)
		if !slices.Contains(mine.traps, move) {
			continue
		}
		// Allowed only when it is the sole way to block an open three.
		theirs := threatsFor(&b, moves, stoneX)
		if !slices.Contains(threeDefenses(&b, moves, theirs.openFours, stoneO), move) || len(theirs.openFours) == 0 {
			t.Fatalf("set a double threat at %v", cellOf(move))
		}
	}
}

func TestQuenTayConnectsThrees(t *testing.T) {
	x := [][2]int{{0, 0}, {9, 9}}
	o := [][2]int{{4, 3}, {4, 4}}
	rng := testRand(11)
	threes := 0
	for range 500 {
		b := boardOf(x, o)
		if shapeAt(b, chooseMove(b, stoneO, TierQuenTay, rng), stoneO).openThrees > 0 {
			threes++
		}
	}
	between(t, "extends to three", float64(threes)/500, 0.55, 1)
}

// secondBestRate is how often tier leaves the best move in a quiet position.
func secondBestRate(t *testing.T, b *board, pr profile, tier Tier, n int) float64 {
	t.Helper()
	moves := candidates(b)
	for _, stone := range []uint8{stoneX, stoneO} {
		urgent := threatsFor(b, moves, stone)
		if len(urgent.wins)+len(urgent.openFours)+len(urgent.forks) != 0 {
			t.Fatalf("position is not quiet for %d", stone)
		}
	}
	first, second := newPosition(b).rank(moves, stoneO, pr)
	if second < 0 || second == first {
		t.Fatal("no second choice")
	}
	rng := testRand(3)
	took := 0
	for range n {
		switch got := chooseMove(b, stoneO, tier, rng); got {
		case second:
			took++
		case first:
		default:
			t.Fatalf("played %v, neither best %v nor second %v", cellOf(got), cellOf(first), cellOf(second))
		}
	}
	return float64(took) / float64(n)
}

func TestSecondBestChoice(t *testing.T) {
	mid := boardOf([][2]int{{4, 4}, {5, 6}, {2, 3}}, [][2]int{{4, 5}, {6, 4}})
	between(t, "cao_thu", secondBestRate(t, mid, caoThuProfile, TierCaoThu, 400), 0.13, 0.27)
	between(t, "trum", secondBestRate(t, mid, trumProfile, TierTrum, 200), 0.04, 0.17)
	// Trum does not gamble before the midgame.
	opening := boardOf([][2]int{{4, 4}}, nil)
	between(t, "trum opening", secondBestRate(t, opening, trumProfile, TierTrum, 40), 0, 0)
}

func TestRankSecondSkipsForcedLoss(t *testing.T) {
	// Only one cell stops the four.
	b := boardOf(line(3, 1, 0, 1, 4), [][2]int{{3, 0}, {7, 7}, {7, 8}})
	first, second := newPosition(b).rank(candidates(b), stoneO, trumProfile)
	if first != at(3, 5) || second != -1 {
		t.Fatalf("first %v second %d", cellOf(first), second)
	}
}

func TestOpeningAndAlmostFullBoards(t *testing.T) {
	for _, tier := range []Tier{TierTapSu, TierQuenTay, TierCaoThu, TierTrum} {
		if got := chooseMove(&board{}, stoneO, tier, testRand(1)); got != centerCell {
			t.Fatalf("%s opening %v", tier, cellOf(got))
		}
		var b board
		for i := range b {
			b[i] = drawnStone(i)
		}
		b[at(9, 9)] = empty
		if got := chooseMove(&b, stoneO, tier, testRand(1)); got != at(9, 9) {
			t.Fatalf("%s last cell %v", tier, cellOf(got))
		}
	}
}

func TestTrumMovesAreFast(t *testing.T) {
	rng := testRand(21)
	var total, worst time.Duration
	const n = 120
	for range n {
		var b board
		for k := 4 + rng.IntN(40); k > 0; {
			j := rng.IntN(cells)
			if b[j] != empty {
				continue
			}
			b[j] = [...]uint8{stoneX, stoneO}[k%2]
			if winningLine(&b, j) != nil {
				b[j] = empty
				continue
			}
			k--
		}
		start := time.Now()
		chooseMove(&b, stoneO, TierTrum, rng)
		took := time.Since(start)
		total += took
		worst = max(worst, took)
	}
	t.Logf("trum: average %v, worst %v", total/n, worst)
	if total/n > trumMoveBudget {
		t.Fatalf("average %v over %v", total/n, trumMoveBudget)
	}
}
