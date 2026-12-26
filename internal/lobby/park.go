package lobby

import (
	"math"
	"slices"
)

// ParkSpot is a place in the shared park where a small item can lie. X and Y
// are the same 0..1 world fractions as Person, at the feet.
type ParkSpot struct {
	X, Y float64
	// Area is a short Vietnamese phrase for hints.
	Area string
}

// The frontend park (lib/mascot/game/walk.ts) lets feet use 0.05..0.95 and
// blocks an oval around the fountain.
const (
	ParkMin        = 0.05
	ParkMax        = 0.95
	FountainX      = 0.5113
	FountainY      = 0.5094
	FountainRadius = 0.078
	FountainHeight = 0.08
)

// parkSpots were checked against public/mascot/lobby/walk-mask.png and
// layout.json: every one is on a path reachable from the spawn point, away
// from the path edge and the fountain, and not behind a prop. Move them only
// together with that art.
var parkSpots = [...]ParkSpot{
	{0.40, 0.50, "gần đài phun nước"},
	{0.62, 0.50, "gần đài phun nước"},
	{0.46, 0.60, "gần đài phun nước"},
	{0.56, 0.60, "gần đài phun nước"},
	{0.44, 0.41, "gần đài phun nước"},
	{0.58, 0.41, "gần đài phun nước"},
	{0.50, 0.30, "trên lối đi phía bắc"},
	{0.50, 0.12, "trên lối đi phía bắc"},
	{0.44, 0.20, "cạnh bồn hoa phía bắc"},
	{0.56, 0.20, "cạnh bồn hoa phía bắc"},
	{0.17, 0.50, "trên lối đi phía tây"},
	{0.25, 0.50, "trên lối đi phía tây"},
	{0.33, 0.49, "trên lối đi phía tây"},
	{0.68, 0.50, "trên lối đi phía đông"},
	{0.75, 0.49, "trên lối đi phía đông"},
	{0.27, 0.73, "trên lối chéo phía tây nam"},
	{0.66, 0.66, "trên lối chéo phía đông nam"},
	{0.72, 0.73, "trên lối chéo phía đông nam"},
	{0.66, 0.34, "trên lối chéo phía đông bắc"},
	{0.72, 0.28, "trên lối chéo phía đông bắc"},
	{0.07, 0.50, "trên đường vòng phía tây"},
	{0.93, 0.50, "trên đường vòng phía đông"},
	{0.30, 0.12, "trên đường vòng phía tây bắc"},
	{0.70, 0.12, "trên đường vòng phía đông bắc"},
	{0.50, 0.93, "trên đường vòng phía nam"},
}

// ParkSpots returns the curated item positions.
func ParkSpots() []ParkSpot {
	out := make([]ParkSpot, len(parkSpots))
	copy(out, parkSpots[:])
	return out
}

type point struct{ x, y float64 }

func distance(a, b point) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }

// parkPaths are the lines AI residents walk, along the middle of the painted
// paths in public/mascot/lobby/walk-mask.png. Lines that share a point join
// there. The park has no north-west diagonal. Every segment is checked against
// testdata/walk-mask.png, a copy of that mask, so change both with the art.
var parkPaths = [][]point{
	// Outer ring, clockwise from the east.
	{
		{0.93, 0.50}, {0.918, 0.612}, {0.881, 0.72}, {0.804, 0.804}, {0.72, 0.881}, {0.614, 0.925},
		{0.50, 0.933}, {0.386, 0.925}, {0.28, 0.881}, {0.252, 0.844}, {0.214, 0.806}, {0.195, 0.805}, {0.119, 0.72}, {0.075, 0.614},
		{0.07, 0.50}, {0.075, 0.386}, {0.119, 0.28}, {0.189, 0.189}, {0.30, 0.12}, {0.386, 0.075},
		{0.50, 0.068}, {0.614, 0.075}, {0.70, 0.12}, {0.81, 0.19}, {0.881, 0.28}, {0.918, 0.388},
		{0.93, 0.50},
	},
	// Around the fountain.
	{
		{0.50, 0.39}, {0.58, 0.41}, {0.62, 0.50}, {0.58, 0.58}, {0.56, 0.60}, {0.50, 0.62},
		{0.46, 0.60}, {0.42, 0.58}, {0.40, 0.50}, {0.44, 0.41}, {0.50, 0.39},
	},
	// North walk down to the flowerbed plaza, round the flowerbed, and on to
	// the fountain.
	{{0.50, 0.068}, {0.50, 0.11}, {0.50, 0.15}},
	{
		{0.50, 0.15}, {0.545, 0.165}, {0.565, 0.21}, {0.545, 0.25}, {0.50, 0.265},
		{0.455, 0.25}, {0.44, 0.20}, {0.455, 0.165}, {0.50, 0.15},
	},
	{{0.50, 0.265}, {0.50, 0.33}, {0.50, 0.39}},
	// West and east walks.
	{{0.07, 0.50}, {0.17, 0.50}, {0.25, 0.50}, {0.33, 0.50}, {0.40, 0.50}},
	{{0.62, 0.50}, {0.68, 0.50}, {0.75, 0.50}, {0.84, 0.50}, {0.93, 0.50}},
	// North-east, south-east, and south-west diagonals.
	{{0.58, 0.41}, {0.66, 0.34}, {0.72, 0.28}, {0.78, 0.22}, {0.81, 0.19}},
	{{0.58, 0.58}, {0.66, 0.66}, {0.72, 0.73}, {0.75, 0.75}, {0.804, 0.804}},
	{{0.42, 0.58}, {0.34, 0.66}, {0.27, 0.73}, {0.195, 0.805}},
	// The bank of the lotus pond.
	{{0.195, 0.805}, {0.17, 0.817}, {0.135, 0.818}},
}

type walkGraph struct {
	nodes []point
	next  [][]int
}

var parkGraph = newWalkGraph(parkPaths)

func newWalkGraph(lines [][]point) *walkGraph {
	g := &walkGraph{}
	index := map[point]int{}
	node := func(p point) int {
		i, ok := index[p]
		if !ok {
			i = len(g.nodes)
			index[p] = i
			g.nodes = append(g.nodes, p)
			g.next = append(g.next, nil)
		}
		return i
	}
	for _, line := range lines {
		for i := 1; i < len(line); i++ {
			a, b := node(line[i-1]), node(line[i])
			g.next[a] = append(g.next[a], b)
			g.next[b] = append(g.next[b], a)
		}
	}
	return g
}

// shortestPath is Dijkstra by walking distance. The result starts at from and
// ends at to, or is nil when they do not connect.
func (g *walkGraph) shortestPath(from, to int) []int {
	cost := make([]float64, len(g.nodes))
	prev := make([]int, len(g.nodes))
	done := make([]bool, len(g.nodes))
	for i := range cost {
		cost[i], prev[i] = math.Inf(1), -1
	}
	cost[from] = 0
	for {
		at := -1
		for i := range cost {
			if !done[i] && !math.IsInf(cost[i], 1) && (at < 0 || cost[i] < cost[at]) {
				at = i
			}
		}
		if at < 0 {
			return nil
		}
		if at == to {
			break
		}
		done[at] = true
		for _, n := range g.next[at] {
			if c := cost[at] + distance(g.nodes[at], g.nodes[n]); c < cost[n] {
				cost[n], prev[n] = c, at
			}
		}
	}
	var path []int
	for at := to; at >= 0; at = prev[at] {
		path = append(path, at)
	}
	slices.Reverse(path)
	return path
}

// roundSlack is the most that rounding both ends can lengthen a step.
const roundSlack = 0.00015

// hopsAlong cuts a node path into steps no longer than maxHop. Every node is
// one of the steps, so a straight glide between two of them never cuts a
// corner.
func (g *walkGraph) hopsAlong(path []int, maxHop float64) []point {
	var out []point
	for i := 1; i < len(path); i++ {
		a, b := g.nodes[path[i-1]], g.nodes[path[i]]
		n := max(1, int(math.Ceil(distance(a, b)/(maxHop-roundSlack))))
		for k := 1; k < n; k++ {
			t := float64(k) / float64(n)
			out = append(out, point{roundUnit(a.x + (b.x-a.x)*t), roundUnit(a.y + (b.y-a.y)*t)})
		}
		out = append(out, b)
	}
	return out
}
