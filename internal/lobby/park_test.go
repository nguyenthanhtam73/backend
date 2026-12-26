package lobby

import "testing"

func TestParkSpotsStayInReachableBounds(t *testing.T) {
	spots := ParkSpots()
	if len(spots) < 20 {
		t.Fatalf("only %d spots", len(spots))
	}
	seen := map[ParkSpot]bool{}
	for _, s := range spots {
		if s.X < ParkMin || s.X > ParkMax || s.Y < ParkMin || s.Y > ParkMax {
			t.Fatalf("out of bounds %+v", s)
		}
		// A margin past the oval the frontend blocks around the fountain.
		nx := (s.X - FountainX) / (FountainRadius * 1.25)
		ny := (s.Y - FountainY) / (FountainHeight * 1.25)
		if nx*nx+ny*ny < 1 {
			t.Fatalf("in the fountain %+v", s)
		}
		if s.Area == "" || seen[s] {
			t.Fatalf("bad or repeated spot %+v", s)
		}
		seen[s] = true
	}
}
