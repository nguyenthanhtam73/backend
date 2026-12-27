// Package caro runs Cờ Caro Bé Da: free caro on a 10×10 board, two players or
// one player against an AI companion, with in-app xu stakes.
//
// Live boards, turn timers, challenges, and the hidden AI tiers live in
// memory, like the lobby. Matches, stakes, and daily caps are stored through
// Store, so escrowed xu survives a restart.
package caro

import (
	"strconv"
	"strings"

	"github.com/dadiary/backend/internal/domain"
)

const (
	size  = domain.CaroBoardSize
	cells = size * size
	run   = domain.CaroWinLength
)

// Stones. Empty is the zero value of a board.
const (
	empty uint8 = iota
	stoneX
	stoneO
)

func other(p uint8) uint8 { return stoneX + stoneO - p }

func seatName(p uint8) string {
	switch p {
	case stoneX:
		return domain.CaroSeatX
	case stoneO:
		return domain.CaroSeatO
	default:
		return ""
	}
}

// stoneOf is the stone of a stored seat name. Anything but o is x.
func stoneOf(seat string) uint8 {
	if seat == domain.CaroSeatO {
		return stoneO
	}
	return stoneX
}

// board is row-major: cell = row*size + col.
type board [cells]uint8

// Cell is a board position. Row and col are 0..9.
type Cell struct {
	Row int `json:"row"`
	Col int `json:"col"`
}

func cellOf(index int) Cell { return Cell{Row: index / size, Col: index % size} }

func indexOf(row, col int) (int, bool) {
	if row < 0 || row >= size || col < 0 || col >= size {
		return 0, false
	}
	return row*size + col, true
}

// centerCell is (4,4).
const centerCell = 4*size + 4

var directions = [4][2]int{{0, 1}, {1, 0}, {1, 1}, {1, -1}}

// winningLine is the whole run of five or more through the stone at index,
// in board order along that direction, or nil. Overlines count.
func winningLine(b *board, index int) []Cell {
	p := b[index]
	if p == empty {
		return nil
	}
	at := cellOf(index)
	for _, d := range directions {
		same := func(k int) bool {
			i, ok := indexOf(at.Row+k*d[0], at.Col+k*d[1])
			return ok && b[i] == p
		}
		lo, hi := 0, 0
		for same(lo - 1) {
			lo--
		}
		for same(hi + 1) {
			hi++
		}
		if hi-lo+1 >= run {
			line := make([]Cell, 0, hi-lo+1)
			for k := lo; k <= hi; k++ {
				line = append(line, Cell{Row: at.Row + k*d[0], Col: at.Col + k*d[1]})
			}
			return line
		}
	}
	return nil
}

func (b *board) full() bool {
	for _, v := range b {
		if v == empty {
			return false
		}
	}
	return true
}

// nearestEmpty is the empty cell closest to from: fewest king steps, then the
// shortest straight line, then board order. from itself counts when empty.
func nearestEmpty(b *board, from int) (int, bool) {
	at := cellOf(from)
	best, bestSteps, bestSq := -1, 0, 0
	for i, v := range b {
		if v != empty {
			continue
		}
		c := cellOf(i)
		dr, dc := abs(c.Row-at.Row), abs(c.Col-at.Col)
		steps, sq := max(dr, dc), dr*dr+dc*dc
		if best < 0 || steps < bestSteps || (steps == bestSteps && sq < bestSq) {
			best, bestSteps, bestSq = i, steps, sq
		}
	}
	return best, best >= 0
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func encodeMoves(moves []int) string {
	parts := make([]string, len(moves))
	for i, m := range moves {
		parts[i] = strconv.Itoa(m)
	}
	return strings.Join(parts, ",")
}

// decodeMoves replays stored moves. X moves first. Bad entries are skipped.
func decodeMoves(raw string) (board, []int) {
	var b board
	var moves []int
	for _, part := range strings.Split(raw, ",") {
		i, err := strconv.Atoi(part)
		if err != nil || i < 0 || i >= cells || b[i] != empty {
			continue
		}
		b[i] = stoneX
		if len(moves)%2 == 1 {
			b[i] = stoneO
		}
		moves = append(moves, i)
	}
	return b, moves
}

func (b *board) rows() [][]string {
	out := make([][]string, size)
	for r := range out {
		out[r] = make([]string, size)
		for c := range out[r] {
			out[r][c] = seatName(b[r*size+c])
		}
	}
	return out
}
