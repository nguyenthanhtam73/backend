package caro

import (
	"slices"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
)

func testRoster(present *[]string) (*roster, *time.Time) {
	now := time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)
	r := newRoster(func() time.Time { return now }, testRand(4), func() []string {
		if present == nil {
			return nil
		}
		return *present
	})
	return r, &now
}

// tiersOf assigns every companion and checks exactly one of them is the Boss.
func tiersOf(t *testing.T, r *roster, hall []string) (boss string, tiers map[string]Tier) {
	t.Helper()
	tiers = map[string]Tier{}
	for _, p := range hall {
		tiers[p], _ = r.Assign(p)
		if tiers[p] == TierTrum {
			if boss != "" {
				t.Fatalf("two bosses: %s and %s in %v", boss, p, tiers)
			}
			boss = p
		}
	}
	if boss == "" {
		t.Fatalf("no boss in %v", tiers)
	}
	return boss, tiers
}

func TestRosterHasExactlyOneBoss(t *testing.T) {
	hall := companionIDs()
	r, now := testRoster(&hall)
	rng := testRand(8)
	for range 3000 {
		tiersOf(t, r, hall)
		p := hall[rng.IntN(len(hall))]
		_, gen := r.Assign(p)
		r.Completed(p, gen)
		*now = now.Add(time.Duration(rng.IntN(40)) * time.Minute)
	}
	// A companion outside the hall, such as a room buddy, is never a second Boss.
	for _, bot := range domain.AICompanions() {
		if !slices.Contains(hall, bot.ID) {
			if tier, _ := r.Assign(bot.ID); tier == TierTrum {
				t.Fatalf("%s is outside the hall", bot.ID)
			}
		}
	}
}

func TestRosterBossMovesAfterThreeHours(t *testing.T) {
	hall := companionIDs()
	r, now := testRoster(&hall)
	boss, before := tiersOf(t, r, hall)
	*now = now.Add(3*time.Hour - time.Second)
	if again, same := tiersOf(t, r, hall); again != boss || len(same) != len(before) {
		t.Fatalf("rotated early: %s -> %s", boss, again)
	}
	for range 30 {
		prev := boss
		*now = now.Add(3 * time.Hour)
		boss, _ = tiersOf(t, r, hall)
		if boss == prev {
			t.Fatalf("boss stayed with %s", prev)
		}
	}
}

func TestRosterBossMovesAfterFourMatches(t *testing.T) {
	hall := companionIDs()
	r, _ := testRoster(&hall)
	boss, _ := tiersOf(t, r, hall)
	for range 30 {
		for i := range rotateMatches {
			tier, gen := r.Assign(boss)
			if tier != TierTrum {
				t.Fatalf("rotated after %d matches", i)
			}
			r.Completed(boss, gen)
		}
		next, _ := tiersOf(t, r, hall)
		if next == boss {
			t.Fatalf("boss stayed with %s", boss)
		}
		boss = next
	}
}

func TestRosterOtherSlotsRotate(t *testing.T) {
	hall := companionIDs()
	r, now := testRoster(&hall)
	boss, _ := tiersOf(t, r, hall)
	other := hall[0]
	if other == boss {
		other = hall[1]
	}
	_, gen := r.Assign(other)
	for range rotateMatches - 1 {
		r.Completed(other, gen)
	}
	if _, same := r.Assign(other); same != gen {
		t.Fatal("rotated after three matches")
	}
	r.Completed(other, gen)
	_, fresh := r.Assign(other)
	if fresh == gen {
		t.Fatal("no new assignment after four matches")
	}
	// A match started under the old assignment no longer counts.
	for range 10 {
		r.Completed(other, gen)
	}
	if _, same := r.Assign(other); same != fresh {
		t.Fatal("stale matches rotated the new assignment")
	}
	*now = now.Add(rotateAfter)
	if _, next := r.Assign(other); next == fresh {
		t.Fatal("no new assignment after three hours")
	}
}

func TestRosterTierWeights(t *testing.T) {
	hall := companionIDs()
	r, now := testRoster(&hall)
	counts := map[Tier]int{}
	total := 0
	for range 3000 {
		boss, tiers := tiersOf(t, r, hall)
		for p, tier := range tiers {
			if p != boss {
				counts[tier]++
				total++
			}
		}
		*now = now.Add(rotateAfter)
	}
	for tier, want := range map[Tier]float64{TierCaoThu: 0.45, TierQuenTay: 0.35, TierTapSu: 0.20} {
		between(t, string(tier), float64(counts[tier])/float64(total), want-0.03, want+0.03)
	}
}

func TestRosterFollowsTheHall(t *testing.T) {
	pool := companionIDs()
	hall := pool[:2]
	r, now := testRoster(&hall)
	for range 20 {
		if boss, _ := tiersOf(t, r, hall); !slices.Contains(hall, boss) {
			t.Fatalf("boss %s is not in the hall", boss)
		}
		*now = now.Add(rotateAfter)
	}
	hall = pool[2:3]
	for range 3 {
		if boss, _ := tiersOf(t, r, hall); boss != pool[2] {
			t.Fatalf("the only companion is not the boss: %s", boss)
		}
		*now = now.Add(rotateAfter)
	}
	// With nobody in the hall the whole pool is eligible.
	hall = nil
	tiersOf(t, r, pool)
}
