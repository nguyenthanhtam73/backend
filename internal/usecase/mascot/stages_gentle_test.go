package mascot

import (
	"strings"
	"testing"
)

func TestMissedStagesGentleLines(t *testing.T) {
	banned := []string{"giận", "bỏ rơi", "tường", "routine", "mày", "mad", "sulk", "abandoned", "wall"}
	for _, s := range missedStages {
		if s.Mood == "back_turned" {
			t.Fatalf("stage minDay=%d still uses back_turned", s.MinDay)
		}
		for _, line := range []string{s.LineVI, s.LineEN} {
			low := strings.ToLower(line)
			for _, word := range banned {
				if strings.Contains(low, word) {
					t.Fatalf("minDay=%d mood=%s line %q contains %q", s.MinDay, s.Mood, line, word)
				}
			}
		}
	}
}