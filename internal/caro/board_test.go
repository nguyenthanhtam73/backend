package caro

import (
	"slices"
	"testing"
)

func at(row, col int) int {
	i, ok := indexOf(row, col)
	if !ok {
		panic("off board")
	}
	return i
}

func boardOf(x, o [][2]int) *board {
	var b board
	for _, c := range x {
		b[at(c[0], c[1])] = stoneX
	}
	for _, c := range o {
		b[at(c[0], c[1])] = stoneO
	}
	return &b
}

func line(row, col, dr, dc, n int) [][2]int {
	out := make([][2]int, n)
	for k := range out {
		out[k] = [2]int{row + k*dr, col + k*dc}
	}
	return out
}

// drawnStone fills the board without five in a row anywhere.
func drawnStone(i int) uint8 {
	c := cellOf(i)
	if (c.Col+2*c.Row)%4 < 2 {
		return stoneX
	}
	return stoneO
}

func TestWinningLineInEveryDirection(t *testing.T) {
	cases := map[string][][2]int{
		"horizontal":    line(9, 5, 0, 1, 5),
		"vertical":      line(0, 0, 1, 0, 5),
		"diagonal":      line(2, 3, 1, 1, 5),
		"anti-diagonal": line(0, 9, 1, -1, 5),
		"six in a row":  line(3, 1, 0, 1, 6),
	}
	for name, stones := range cases {
		b := boardOf(stones, nil)
		for _, s := range stones {
			got := winningLine(b, at(s[0], s[1]))
			if len(got) != len(stones) {
				t.Fatalf("%s from %v: %v", name, s, got)
			}
			for _, want := range stones {
				if !slices.Contains(got, Cell{Row: want[0], Col: want[1]}) {
					t.Fatalf("%s: %v lacks %v", name, got, want)
				}
			}
		}
	}
	// Blocked ends do not matter in free caro.
	b := boardOf(line(4, 2, 0, 1, 5), [][2]int{{4, 1}, {4, 7}})
	if winningLine(b, at(4, 4)) == nil {
		t.Fatal("a blocked five must win")
	}
	if winningLine(boardOf(line(4, 2, 0, 1, 4), nil), at(4, 3)) != nil {
		t.Fatal("four must not win")
	}
	if winningLine(boardOf(line(4, 2, 0, 1, 4), [][2]int{{4, 6}}), at(4, 6)) != nil {
		t.Fatal("another colour must not complete the line")
	}
	if winningLine(&board{}, centerCell) != nil {
		t.Fatal("empty cell")
	}
}

func TestDrawnBoardHasNoWinner(t *testing.T) {
	var b board
	for i := range b {
		b[i] = drawnStone(i)
	}
	if !b.full() {
		t.Fatal("not full")
	}
	for i := range b {
		if winningLine(&b, i) != nil {
			t.Fatalf("five through %v", cellOf(i))
		}
	}
	b[0] = empty
	if b.full() {
		t.Fatal("full with an empty cell")
	}
}

func TestNearestEmpty(t *testing.T) {
	var b board
	if i, ok := nearestEmpty(&b, centerCell); !ok || i != centerCell || cellOf(i) != (Cell{Row: 4, Col: 4}) {
		t.Fatalf("center %v %v", cellOf(i), ok)
	}
	b[at(0, 0)] = stoneX
	i, ok := nearestEmpty(&b, at(0, 0))
	if got := cellOf(i); !ok || got != (Cell{Row: 0, Col: 1}) {
		t.Fatalf("next to the corner %v", got)
	}
	for j := range b {
		b[j] = stoneX
	}
	if _, ok := nearestEmpty(&b, centerCell); ok {
		t.Fatal("full board")
	}
	b[at(9, 9)] = empty
	if i, _ := nearestEmpty(&b, at(0, 0)); i != at(9, 9) {
		t.Fatalf("far cell %v", cellOf(i))
	}
}

func TestMovesAndRows(t *testing.T) {
	moves := []int{44, 45, 0, 99}
	raw := encodeMoves(moves)
	if raw != "44,45,0,99" {
		t.Fatal(raw)
	}
	b, got := decodeMoves(raw)
	if !slices.Equal(got, moves) || b[44] != stoneX || b[45] != stoneO || b[0] != stoneX || b[99] != stoneO {
		t.Fatalf("%v", got)
	}
	rows := b.rows()
	if len(rows) != 10 || len(rows[4]) != 10 || rows[4][4] != "x" || rows[4][5] != "o" || rows[1][1] != "" {
		t.Fatalf("%v", rows)
	}
	if _, got := decodeMoves(""); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	for _, c := range [][2]int{{-1, 0}, {0, 10}, {10, 0}, {0, -1}} {
		if _, ok := indexOf(c[0], c[1]); ok {
			t.Fatalf("%v on the board", c)
		}
	}
}
