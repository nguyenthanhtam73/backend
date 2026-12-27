package caro

import (
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/dadiary/backend/internal/domain"
)

const (
	// rotateAfter and rotateMatches bound how long a hidden assignment lasts.
	rotateAfter   = 3 * time.Hour
	rotateMatches = 4
)

// tierWeights are the chances of the three non-Boss tiers, in percent.
var tierWeights = []struct {
	tier   Tier
	weight int
}{
	{TierCaoThu, 45},
	{TierQuenTay, 35},
	{TierTapSu, 20},
}

// roster holds the hidden tiers of the AI hall. Exactly one companion present
// in the hall is the Boss; every other companion has a non-Boss tier. Both
// rotate every three hours or after four finished matches.
type roster struct {
	mu  sync.Mutex
	now func() time.Time
	rng *rand.Rand
	// present lists the companions standing in the hall right now.
	present func() []string

	boss  assignment
	slots map[string]*assignment
	// gens numbers each persona's assignments, so a match finishing after a
	// rotation does not count against the new one.
	gens map[string]uint64
}

type assignment struct {
	persona string
	tier    Tier
	since   time.Time
	matches int
}

func (a *assignment) due(now time.Time) bool {
	return a.matches >= rotateMatches || now.Sub(a.since) >= rotateAfter
}

func newRoster(now func() time.Time, rng *rand.Rand, present func() []string) *roster {
	return &roster{
		now: now, rng: rng, present: present,
		slots: map[string]*assignment{}, gens: map[string]uint64{},
	}
}

// Assign returns persona's hidden tier now and the generation of that
// assignment.
func (r *roster) Assign(persona string) (Tier, uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refreshLocked()
	if persona == r.boss.persona {
		return TierTrum, r.gens[persona]
	}
	return r.slotLocked(persona).tier, r.gens[persona]
}

// Completed counts one finished match against the assignment it was played
// under.
func (r *roster) Completed(persona string, gen uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gens[persona] != gen {
		return
	}
	if persona == r.boss.persona {
		r.boss.matches++
	} else if slot := r.slots[persona]; slot != nil {
		slot.matches++
	}
	r.refreshLocked()
}

// hall is the set the Boss is drawn from: the residents on the park floor, or
// every companion while none is out there to see.
func (r *roster) hall() []string {
	if r.present != nil {
		if ids := r.present(); len(ids) > 0 {
			return ids
		}
	}
	return companionIDs()
}

func companionIDs() []string {
	defs := domain.AICompanions()
	ids := make([]string, len(defs))
	for i, c := range defs {
		ids[i] = c.ID
	}
	return ids
}

func (r *roster) refreshLocked() {
	now := r.now()
	hall := r.hall()
	switch {
	case !slices.Contains(hall, r.boss.persona):
		r.crownLocked(hall[r.rng.IntN(len(hall))], now)
	case r.boss.due(now):
		others := slices.DeleteFunc(slices.Clone(hall), func(p string) bool { return p == r.boss.persona })
		if len(others) == 0 {
			// Only one companion is in the hall, so it keeps the role.
			r.boss.since, r.boss.matches = now, 0
			r.gens[r.boss.persona]++
			return
		}
		r.crownLocked(others[r.rng.IntN(len(others))], now)
	}
}

func (r *roster) crownLocked(persona string, now time.Time) {
	old := r.boss.persona
	r.boss = assignment{persona: persona, tier: TierTrum, since: now}
	r.gens[persona]++
	delete(r.slots, persona)
	if old != "" && old != persona {
		r.rollLocked(old, now)
	}
}

func (r *roster) slotLocked(persona string) *assignment {
	if slot := r.slots[persona]; slot != nil && !slot.due(r.now()) {
		return slot
	}
	return r.rollLocked(persona, r.now())
}

func (r *roster) rollLocked(persona string, now time.Time) *assignment {
	pick := r.rng.IntN(100)
	tier := tierWeights[len(tierWeights)-1].tier
	for _, w := range tierWeights {
		if pick < w.weight {
			tier = w.tier
			break
		}
		pick -= w.weight
	}
	slot := &assignment{persona: persona, tier: tier, since: now}
	r.slots[persona] = slot
	r.gens[persona]++
	return slot
}
