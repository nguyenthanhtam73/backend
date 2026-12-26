package lobby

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
