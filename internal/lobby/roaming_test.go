package lobby

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"math"
	mrand "math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
)

// parkMask is a copy of the frontend's public/mascot/lobby/walk-mask.png,
// white where feet may stand.
type parkMask struct{ img image.Image }

func loadParkMask(t *testing.T) parkMask {
	t.Helper()
	raw, err := os.ReadFile("testdata/walk-mask.png")
	if err != nil {
		t.Fatal(err)
	}
	// The prefix the frontend puts in the mask URL (lib/mascot/game/lobby-walk.ts).
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:])[:10]; got != "4cf563d3f4" {
		t.Fatalf("mask changed to %s; recheck parkPaths against it", got)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return parkMask{img}
}

func (m parkMask) white(x, y float64) bool {
	size := m.img.Bounds().Size()
	r, _, _, _ := m.img.At(int(x*float64(size.X)), int(y*float64(size.Y))).RGBA()
	return r > 0x7fff
}

// onPath requires p and a small ring of feet-width around it to be walkable.
func (m parkMask) onPath(p point) bool {
	const margin = 0.004
	if !m.white(p.x, p.y) {
		return false
	}
	for i := range 8 {
		a := float64(i) * math.Pi / 4
		if !m.white(p.x+margin*math.Cos(a), p.y+margin*math.Sin(a)) {
			return false
		}
	}
	return true
}

func (m parkMask) checkSegment(t *testing.T, a, b point) {
	t.Helper()
	n := int(distance(a, b)/0.001) + 1
	for i := 0; i <= n; i++ {
		f := float64(i) / float64(n)
		p := point{a.x + (b.x-a.x)*f, a.y + (b.y-a.y)*f}
		if p.x < ParkMin || p.x > ParkMax || p.y < ParkMin || p.y > ParkMax {
			t.Fatalf("%v-%v leaves the park at %v", a, b, p)
		}
		nx, ny := (p.x-FountainX)/FountainRadius, (p.y-FountainY)/FountainHeight
		if nx*nx+ny*ny <= 1 {
			t.Fatalf("%v-%v cuts the fountain at %v", a, b, p)
		}
		if !m.onPath(p) {
			t.Fatalf("%v-%v leaves the path at %v", a, b, p)
		}
	}
}

func TestParkGraphStaysOnPaths(t *testing.T) {
	mask := loadParkMask(t)
	for i, n := range parkGraph.nodes {
		mask.checkSegment(t, n, n)
		if len(parkGraph.next[i]) == 0 {
			t.Fatalf("node %v has no edge", n)
		}
		for _, j := range parkGraph.next[i] {
			mask.checkSegment(t, n, parkGraph.nodes[j])
		}
	}
}

func TestParkGraphIsConnected(t *testing.T) {
	g := parkGraph
	// Floyd-Warshall, as an independent answer for the walking distances.
	n := len(g.nodes)
	best := make([][]float64, n)
	for i := range best {
		best[i] = make([]float64, n)
		for j := range best[i] {
			if i != j {
				best[i][j] = math.Inf(1)
			}
		}
		for _, j := range g.next[i] {
			best[i][j] = distance(g.nodes[i], g.nodes[j])
		}
	}
	for k := range n {
		for i := range n {
			for j := range n {
				best[i][j] = min(best[i][j], best[i][k]+best[k][j])
			}
		}
	}
	for i := range n {
		for j := range n {
			path := g.shortestPath(i, j)
			if len(path) == 0 || path[0] != i || path[len(path)-1] != j {
				t.Fatalf("no path %v to %v: %v", g.nodes[i], g.nodes[j], path)
			}
			length := 0.0
			for k := 1; k < len(path); k++ {
				length += distance(g.nodes[path[k-1]], g.nodes[path[k]])
			}
			if math.Abs(length-best[i][j]) > 1e-9 {
				t.Fatalf("%v to %v: walked %f, shortest %f", g.nodes[i], g.nodes[j], length, best[i][j])
			}
			prev := g.nodes[i]
			for _, hop := range g.hopsAlong(path, companionMaxHop) {
				if d := distance(prev, hop); d > companionMaxHop+1e-9 {
					t.Fatalf("hop %v-%v is %f", prev, hop, d)
				}
				prev = hop
			}
			if prev != g.nodes[j] {
				t.Fatalf("hops end at %v, not %v", prev, g.nodes[j])
			}
		}
	}
}

func TestParkGraphCoversThePark(t *testing.T) {
	for name, p := range map[string]point{
		"ring north-west": {0.19, 0.19}, "ring north-east": {0.81, 0.19}, "ring north": {0.50, 0.07},
		"ring west": {0.07, 0.50}, "ring east": {0.93, 0.50}, "ring south": {0.50, 0.93},
		"flowerbed west": {0.44, 0.20}, "flowerbed east": {0.56, 0.21}, "north walk": {0.50, 0.33},
		"west walk": {0.25, 0.50}, "east walk": {0.75, 0.50},
		"south-west diagonal": {0.27, 0.73}, "south-east diagonal": {0.72, 0.73}, "north-east diagonal": {0.72, 0.28},
		"fountain north": {0.50, 0.39}, "fountain south": {0.50, 0.62},
		"lotus pond": {0.135, 0.82}, "gazebo garden": {0.80, 0.80},
	} {
		if d := clearance(p, parkGraph.nodes); d > 0.02 {
			t.Errorf("%s: nearest node %f away", name, d)
		}
	}
}

func residentPoints(h *Hub) []point {
	var out []point
	for _, r := range h.residents {
		out = append(out, point{r.person.X, r.person.Y})
	}
	return out
}

func checkApart(t *testing.T, at []point) {
	t.Helper()
	for i := range at {
		for j := i + 1; j < len(at); j++ {
			if d := distance(at[i], at[j]); d < companionSpacing {
				t.Fatalf("%v and %v are %f apart", at[i], at[j], d)
			}
		}
	}
}

func TestResidentsSpawnOnThePlazaAndInFourQuarters(t *testing.T) {
	mask := loadParkMask(t)
	fountain := point{FountainX, FountainY}
	plaza, park := map[point]bool{}, map[point]bool{}
	for seed := range uint64(500) {
		h, _ := companionHub(t, wednesdayNoon)
		h.rng = mrand.New(mrand.NewPCG(seed, 7))
		_, _, hello := enterHall(t, h)
		bots := botsIn(hello.People)
		if len(bots) != 6 {
			t.Fatalf("bots %d", len(bots))
		}
		quarters := map[int]bool{}
		var at []point
		for i, def := range domain.AICompanions() {
			b := botByPersona(t, bots, def.ID)
			p := point{b.X, b.Y}
			at = append(at, p)
			mask.checkSegment(t, p, p)
			if i < 2 {
				plaza[p] = true
				if distance(p, fountain) > 0.24 || distance(p, point{0.50, 0.62}) < 0.10 {
					t.Fatalf("seed %d: %s spawned off the plaza or on the arrival spot %v", seed, def.ID, p)
				}
				continue
			}
			park[p] = true
			quarters[parkQuarter(p)] = true
			if distance(p, fountain) < companionSpawnRing ||
				math.Abs(p.x-0.5) < companionSpawnAxis || math.Abs(p.y-0.5) < companionSpawnAxis {
				t.Fatalf("seed %d: %s spawned outside a quarter %v", seed, def.ID, p)
			}
		}
		checkApart(t, at)
		if len(quarters) != 4 {
			t.Fatalf("seed %d: quarters %v at %v", seed, quarters, at)
		}
	}
	if len(plaza) < 8 || len(park) < 12 {
		t.Fatalf("only %d plaza and %d park start points", len(plaza), len(park))
	}
}

func TestPlazaSpawnWhenCrowdedStaysNearTheFountain(t *testing.T) {
	h, _ := companionHub(t, wednesdayNoon)
	var taken []point
	for _, p := range parkGraph.nodes {
		taken = append(taken, p)
	}
	p := parkGraph.nodes[h.plazaSpawnLocked(taken)]
	if distance(p, point{FountainX, FountainY}) > companionPlazaRadius || distance(p, companionArrival) < companionArrivalClear {
		t.Fatalf("crowded plaza spawn at %v", p)
	}
}

func TestReturningResidentsTakeAFreeSpot(t *testing.T) {
	for _, keep := range []int{0, 1, 2, 4, 5} {
		for seed := range uint64(50) {
			h, clock := companionHub(t, wednesdayNoon)
			h.rng = mrand.New(mrand.NewPCG(seed, 11))
			first, _, _ := enterHall(t, h)
			// Let them wander off before residents leave and come back.
			for range 400 {
				clock.Advance(250 * time.Millisecond)
				h.Flush()
			}
			h.mu.Lock()
			h.residents = h.residents[:keep]
			h.syncResidentsLocked(clock.Now())
			if len(h.residents) != 6 {
				t.Fatalf("residents %d", len(h.residents))
			}
			for _, back := range h.residents[keep:] {
				if d := clearance(point{back.person.X, back.person.Y}, h.takenLocked(back)); d < companionSpacing {
					t.Fatalf("keep %d seed %d: %s came back %f from another", keep, seed, back.persona.ID, d)
				}
			}
			h.mu.Unlock()
			first.drain()
		}
	}
}

func TestChooseDestinationKeepsItsDistance(t *testing.T) {
	rng := mrand.New(mrand.NewPCG(3, 4))
	g := parkGraph
	for trial := range 5000 {
		from := rng.IntN(len(g.nodes))
		// Five other residents, each with a position and a target.
		var taken []point
		for range 5 {
			a, b := g.nodes[rng.IntN(len(g.nodes))], g.nodes[rng.IntN(len(g.nodes))]
			taken = append(taken, point{a.x + rng.Float64()*0.02, a.y}, b)
		}
		got := chooseDestination(rng, g, from, taken)
		if got == from {
			t.Fatalf("trial %d stayed put", trial)
		}
		most := 0.0
		for n, p := range g.nodes {
			if n != from {
				most = max(most, clearance(p, taken))
			}
		}
		free := clearance(g.nodes[got], taken)
		if most >= companionSpacing && free < companionSpacing {
			t.Fatalf("trial %d: chose %v only %f from the others", trial, g.nodes[got], free)
		}
		if most < companionSpacing && free != most {
			t.Fatalf("trial %d: chose %f of room, %f was available", trial, free, most)
		}
	}
}

func TestChooseDestinationWithNoFreeNodeTakesTheRoomiest(t *testing.T) {
	g := parkGraph
	var taken []point
	for x := 0.0; x <= 1; x += 0.2 {
		for y := 0.0; y <= 1; y += 0.2 {
			taken = append(taken, point{x, y})
		}
	}
	rng := mrand.New(mrand.NewPCG(1, 1))
	got := chooseDestination(rng, g, 0, taken)
	for n, p := range g.nodes {
		if n != 0 && clearance(p, taken) > clearance(g.nodes[got], taken) {
			t.Fatalf("%v has more room than %v", p, g.nodes[got])
		}
	}
}

func TestChooseDestinationMixesTripLengths(t *testing.T) {
	g := parkGraph
	rng := mrand.New(mrand.NewPCG(5, 6))
	for _, others := range []int{0, 3, 5} {
		var short, medium, long int
		const trials = 6000
		for range trials {
			from := rng.IntN(len(g.nodes))
			var taken []point
			for range others {
				taken = append(taken, g.nodes[rng.IntN(len(g.nodes))], g.nodes[rng.IntN(len(g.nodes))])
			}
			got := chooseDestination(rng, g, from, taken)
			if free := clearance(g.nodes[got], taken); free < companionSpacing {
				t.Fatalf("%d others: chose %v only %f from them", others, g.nodes[got], free)
			}
			switch d := distance(g.nodes[got], g.nodes[from]); {
			case d < companionTripMin:
				t.Fatalf("%d others: trip of only %f", others, d)
			case d < companionTripShort:
				short++
			case d < companionTripMedium:
				medium++
			default:
				long++
			}
		}
		if short < trials/4 || medium < trials/4 || long < trials/10 || long > trials*3/10 {
			t.Fatalf("%d others: short %d medium %d long %d of %d", others, short, medium, long, trials)
		}
	}
}

func TestCompanionWalkSpeeds(t *testing.T) {
	want := map[string]float64{
		domain.AICompanionGio: 0.031, domain.AICompanionCam: 0.030,
		domain.AICompanionMay: 0.028, domain.AICompanionMam: 0.027,
		domain.AICompanionTra: 0.025, domain.AICompanionSuong: 0.024,
	}
	for _, def := range domain.AICompanions() {
		if got := companionWalkSpeed(def.ID); got != want[def.ID] {
			t.Errorf("%s walks at %f, want %f", def.ID, got, want[def.ID])
		}
	}
	if got := companionWalkSpeed("be_nobody"); got != 0.028 {
		t.Errorf("unknown persona walks at %f", got)
	}
}

// Flushing every FlushEvery, the emitted moves are small and add up to the
// persona's own pace.
func TestResidentsKeepTheirPace(t *testing.T) {
	if companionMaxHop < 0.012 || companionMaxHop > 0.014 {
		t.Fatalf("max hop %f", companionMaxHop)
	}
	for _, def := range domain.AICompanions() {
		h, clock := companionHub(t, wednesdayNoon)
		enterHall(t, h)
		h.mu.Lock()
		place, r := h.halls[companionHall], h.residents[0]
		r.persona = def
		path := parkGraph.shortestPath(r.at, chooseDestination(h.rng, parkGraph, r.at, nil))
		for len(path) < 8 {
			path = parkGraph.shortestPath(r.at, chooseDestination(h.rng, parkGraph, r.at, nil))
		}
		r.goal = path[len(path)-1]
		r.hops = parkGraph.hopsAlong(path, companionMaxHop)
		r.hopAt = clock.Now()
		start, walked := clock.Now(), 0.0
		for len(r.hops) > 0 {
			from := point{r.person.X, r.person.Y}
			if !clock.Now().Before(r.hopAt) {
				h.hopResidentLocked(place, r, clock.Now())
			}
			d := distance(from, point{r.person.X, r.person.Y})
			if d > companionMaxHop {
				t.Fatalf("%s hopped %f", def.ID, d)
			}
			walked += d
			clock.Advance(FlushEvery)
		}
		pace := walked / r.hopAt.Sub(start).Seconds()
		if want := companionWalkSpeed(def.ID); math.Abs(pace-want) > want*0.02 {
			t.Errorf("%s paced %f, want %f", def.ID, pace, want)
		}
		h.mu.Unlock()
	}
}

func TestResidentResumesFromWhereItPaused(t *testing.T) {
	const stall = 20 * time.Second
	type scene struct {
		h     *Hub
		clock *fakeClock
		may   string
		send  func([]byte)
	}
	for name, pause := range map[string]func(scene){
		"wave and reply": func(s scene) { s.send(emoteRaw(OpWave, s.may)) },
		"greets in passing": func(s scene) {
			s.h.mu.Lock()
			defer s.h.mu.Unlock()
			r, other := s.h.residents[0], s.h.residents[1]
			s.h.gestureByCompanionLocked(s.h.halls[companionHall], r, OpWave, other.person.ID, other.person.X, "", s.clock.Now())
		},
		"short stall": func(s scene) { s.clock.Advance(time.Second) },
		"long stall":  func(s scene) { s.clock.Advance(stall) },
		"empty hall": func(s scene) {
			s.send(mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "leave"}))
			s.clock.Advance(stall)
			s.h.Flush()
			s.send(joinRaw("Ban", nil))
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, clock := companionHub(t, wednesdayNoon)
			peer, user, hello := enterHall(t, h)
			bot := func() companion {
				h.mu.Lock()
				defer h.mu.Unlock()
				return *h.residents[0]
			}
			step := func() {
				clock.Advance(FlushEvery)
				h.Flush()
				peer.drain()
			}
			for len(bot().hops) < 10 {
				step()
			}
			before := bot()
			at := point{before.person.X, before.person.Y}
			pause(scene{
				h: h, clock: clock,
				may:  botByPersona(t, hello.People, domain.AICompanionMay).ID,
				send: func(raw []byte) { h.Handle(peer, user, raw) },
			})

			// The next moves follow the queued waypoints one at a time, and never
			// get ahead of the walking pace to make up the lost time.
			var first time.Time
			walked, speed := 0.0, companionWalkSpeed(domain.AICompanionMay)
			for i, next := 0, 0; next < 8; i++ {
				if i > 200 {
					t.Fatalf("did not walk on: %+v", bot().person)
				}
				step()
				got := bot()
				to := point{got.person.X, got.person.Y}
				if to == at {
					continue
				}
				if to != before.hops[next] {
					t.Fatalf("move %d went to %v, want %v", next, to, before.hops[next])
				}
				d := distance(at, to)
				if d > companionMaxHop {
					t.Fatalf("move %d jumped %f", next, d)
				}
				if next == 0 {
					first = clock.Now()
				}
				due := time.Duration(walked / speed * float64(time.Second))
				if took := clock.Now().Sub(first); took < due-time.Microsecond {
					t.Fatalf("move %d after %s, pace allows it after %s", next, took, due)
				}
				walked += d
				at = to
				next++
			}
		})
	}
}

func TestResidentsRoamTheWholePark(t *testing.T) {
	mask := loadParkMask(t)
	for _, seed := range []uint64{1, 2, 3, 4, 5} {
		h, clock := companionHub(t, wednesdayNoon)
		h.rng = mrand.New(mrand.NewPCG(seed, 99))
		peer, _, hello := enterHall(t, h)
		bots := botsIn(hello.People)
		if len(bots) != 6 {
			t.Fatalf("seed %d: bots %d", seed, len(bots))
		}
		last := map[string]Person{}
		for _, b := range bots {
			last[b.ID] = b
		}
		type track struct {
			arrived  time.Time
			walking  bool
			arrivals int
			looks    int
			quarters map[int]bool
		}
		tracks := map[string]*track{}
		for _, b := range bots {
			tracks[b.ID] = &track{quarters: map[int]bool{}, arrived: clock.Now()}
		}
		pauses := map[time.Duration]bool{}
		var greetings []time.Time

		const tick = 250 * time.Millisecond
		for i := range int(30 * time.Minute / tick) {
			clock.Advance(tick)
			h.mu.Lock()
			before := residentPoints(h)
			h.mu.Unlock()
			upserts, _, events := ticks(t, h, peer)
			for _, p := range upserts {
				was, ok := last[p.ID]
				if !ok {
					continue
				}
				from, to := point{was.X, was.Y}, point{p.X, p.Y}
				if from != to {
					if d := distance(from, to); d > companionMaxHop+1e-9 {
						t.Fatalf("seed %d: %s jumped %f", seed, p.Persona, d)
					}
					mask.checkSegment(t, from, to)
					want := p.Facing
					if to.x < from.x {
						want = "left"
					} else if to.x > from.x {
						want = "right"
					}
					if p.Facing != want || p.Action != "walk" {
						t.Fatalf("seed %d: moved %v to %v facing %s doing %s", seed, from, to, p.Facing, p.Action)
					}
				} else if p.Facing != was.Facing && p.Action == "idle" && !tracks[p.ID].walking {
					tracks[p.ID].looks++
				}
				last[p.ID] = p
			}
			for _, e := range botEvents(events, bots) {
				if _, toBot := tracks[e.Target]; toBot {
					greetings = append(greetings, clock.Now())
				}
			}

			h.mu.Lock()
			var resting []point
			departed := 0
			for slot, r := range h.residents {
				tr := tracks[r.person.ID]
				walking := len(r.hops) > 0
				switch {
				case walking && !tr.walking:
					departed++
					// Residents move in slot order, so later ones had not
					// stepped yet when this one chose.
					for other, o := range h.residents {
						if other == slot {
							continue
						}
						goal, at := parkGraph.nodes[r.goal], before[other]
						if other < slot {
							at = point{o.person.X, o.person.Y}
						}
						if d := clearance(goal, []point{at, parkGraph.nodes[o.goal]}); d < companionSpacing {
							t.Fatalf("seed %d: %s set off for a spot %f from %s", seed, r.persona.ID, d, o.persona.ID)
						}
					}
					if rested := clock.Now().Sub(tr.arrived); tr.arrivals > 0 && rested < companionPauseMin {
						t.Fatalf("seed %d: rested only %s", seed, rested)
					}
				case !walking && tr.walking:
					tr.arrived = r.hopAt
					tr.arrivals++
					pause := r.departAt.Sub(r.hopAt)
					if pause < companionPauseMin || pause > companionPauseMax {
						t.Fatalf("seed %d: pause %s", seed, pause)
					}
					pauses[pause.Truncate(time.Second)] = true
					tr.quarters[parkQuarter(parkGraph.nodes[r.goal])] = true
				case !walking && i > 0:
					// A rest ends on time, or soon after if a greeting held it up.
					if over := clock.Now().Sub(r.departAt); over > companionPoseHold+companionChatAnswer+time.Second {
						t.Fatalf("seed %d: %s overslept by %s", seed, r.persona.ID, over)
					}
				}
				tr.walking = walking
				if !walking {
					resting = append(resting, point{r.person.X, r.person.Y})
				}
			}
			checkApart(t, resting)
			if departed > 2 {
				t.Fatalf("seed %d: %d residents set off together", seed, departed)
			}
			h.mu.Unlock()
		}

		for id, tr := range tracks {
			if tr.arrivals < 20 || tr.looks == 0 || len(tr.quarters) != 4 {
				t.Fatalf("seed %d: %s arrivals %d looks %d quarters %v", seed, id, tr.arrivals, tr.looks, tr.quarters)
			}
		}
		if len(pauses) < 10 {
			t.Fatalf("seed %d: pause lengths %v", seed, pauses)
		}
		if len(greetings) == 0 {
			t.Fatalf("seed %d: nobody greeted in passing", seed)
		}
		// Openers are a cooldown apart; each gets one answer in between.
		for i := 2; i < len(greetings); i += 2 {
			if gap := greetings[i].Sub(greetings[i-2]); gap < companionMeetCooldown {
				t.Fatalf("seed %d: greetings %s apart", seed, gap)
			}
		}
	}
}

func departures(h *Hub, now time.Time) []time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []time.Duration
	for _, r := range h.residents {
		out = append(out, r.departAt.Sub(now))
	}
	return out
}

func checkStaggered(t *testing.T, got []time.Duration) {
	t.Helper()
	if len(got) != 6 {
		t.Fatalf("departures %v", got)
	}
	for i, d := range got {
		if d < companionPauseMin || d > companionPauseMax {
			t.Fatalf("departures %v", got)
		}
		if i > 0 && d-got[i-1] < time.Second {
			t.Fatalf("departures bunched %v", got)
		}
	}
}

func TestResidentsNeverSetOffInLockstep(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	peer, user, _ := enterHall(t, h)
	checkStaggered(t, departures(h, clock.Now()))

	// Everyone leaves, and much later someone returns.
	h.Handle(peer, user, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "leave"}))
	for range 10 {
		clock.Advance(time.Hour)
		h.Flush()
	}
	enterHall(t, h)
	h.Flush()
	checkStaggered(t, departures(h, clock.Now()))
}

func TestResidentStopsForAGestureThenWalksOn(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	peer, user, hello := enterHall(t, h)
	may := botByPersona(t, hello.People, domain.AICompanionMay)
	bot := func() companion {
		h.mu.Lock()
		defer h.mu.Unlock()
		return *h.residents[0]
	}
	step := func() {
		clock.Advance(250 * time.Millisecond)
		h.Flush()
		peer.drain()
	}
	for len(bot().hops) < 8 {
		step()
	}
	before := bot()
	h.Handle(peer, user, emoteRaw(OpWave, may.ID))
	step()
	if got := bot(); got.person.Action != "idle" || got.person.X != before.person.X || got.person.Y != before.person.Y {
		t.Fatalf("kept walking %+v", got.person)
	}
	for range 4 {
		step()
	}
	if got := bot(); got.person.Action != OpWave || got.person.X != before.person.X {
		t.Fatalf("no reply pose %+v", got.person)
	}
	for range 200 {
		step()
		if got := bot(); got.at == before.goal {
			return
		}
	}
	t.Fatalf("never reached %v", parkGraph.nodes[before.goal])
}

func TestResidentsGreetWhenPathsCross(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	enterHall(t, h)
	h.mu.Lock()
	defer h.mu.Unlock()
	place := h.halls[companionHall]
	walker, other := h.residents[0], h.residents[1]
	walker.hops = []point{{0.30, 0.50}}
	walker.person.X, walker.person.Y = 0.25, 0.50
	other.person.X, other.person.Y = 0.25+companionMeetRange/2, 0.50

	greetings := func() (n int) {
		for _, e := range place.events {
			if e.From == walker.person.ID && e.Target == other.person.ID {
				n++
			}
		}
		return n
	}
	const passes = 1000
	greeted := 0
	for range passes {
		clock.Advance(companionPairCooldown)
		walker.idleAt, other.idleAt = time.Time{}, time.Time{}
		place.events, h.actions = nil, nil
		h.meetResidentsLocked(place, clock.Now())
		greeted += greetings()
	}
	if greeted < passes/5 || greeted > passes*2/5 {
		t.Fatalf("greeted on %d of %d passes; want only now and then", greeted, passes)
	}
	for greetings() == 0 {
		clock.Advance(companionPairCooldown)
		walker.idleAt, other.idleAt = time.Time{}, time.Time{}
		h.meetResidentsLocked(place, clock.Now())
	}
	if len(walker.hops) != 1 || len(h.actions) == 0 || h.actions[len(h.actions)-1].botID != other.person.ID {
		t.Fatalf("walk lost or no answer queued: %v %v", walker.hops, h.actions)
	}
	// Still side by side once the pose is over: no second greeting soon.
	h.actions = nil
	walker.idleAt, other.idleAt = time.Time{}, time.Time{}
	for range 100 {
		clock.Advance(time.Second)
		h.meetResidentsLocked(place, clock.Now())
	}
	if greetings() != 1 {
		t.Fatalf("greetings %d within the cooldown", greetings())
	}
}

func TestResidentsAreFourWomenAndTwoMen(t *testing.T) {
	h, clock := companionHub(t, time.Date(2026, 3, 4, 13, 0, 0, 0, time.UTC)) // 20:00 in Vietnam.
	peer, user := &memPeer{}, uuid.New()
	out := h.Handle(peer, user, joinRaw("Ban", nil))
	raw := out.Self[len(out.Self)-1]
	var wire struct {
		People []map[string]any `json:"people"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	genders := map[string]string{}
	for _, p := range wire.People {
		if p["is_bot"] != true {
			if _, ok := p["gender"]; ok {
				t.Fatalf("a woman player gained a gender: %v", p)
			}
			continue
		}
		genders[p["persona"].(string)], _ = p["gender"].(string)
		accessory := p["accessory"].(string)
		if p["gender"] == "male" {
			if accessory == domain.MascotItemAccessoryPinkHeadband || p["outfit"] != domain.ClosetOutfitBoyPajamas ||
				!strings.HasPrefix(p["hair"].(string), "hair_boy_") {
				t.Fatalf("male night look %v", p)
			}
		}
	}
	want := map[string]string{
		domain.AICompanionMay: "female", domain.AICompanionGio: "male",
		domain.AICompanionCam: "female", domain.AICompanionMam: "male",
		domain.AICompanionTra: "female", domain.AICompanionSuong: "female",
	}
	if len(genders) != 6 {
		t.Fatalf("residents %v", genders)
	}
	for persona, gender := range want {
		if genders[persona] != gender {
			t.Fatalf("residents %v", genders)
		}
	}

	// Ticks carry it too.
	h.Flush()
	peer.drain()
	clock.Advance(12 * time.Hour)
	upserts, _, _ := ticks(t, h, peer)
	if len(botsIn(upserts)) != 6 {
		t.Fatalf("upserts %+v", upserts)
	}
	for _, b := range botsIn(upserts) {
		if b.Gender != want[b.Persona] {
			t.Fatalf("tick %+v", b)
		}
	}
}

func TestScaledDownResidentsLeaveFromTheEnd(t *testing.T) {
	h, _ := companionHub(t, wednesdayNoon)
	var peer *memPeer
	all := domain.AICompanions()
	for real := 1; real <= 15; real++ {
		var hello helloMsg
		peer, _, hello = enterHall(t, h)
		bots := botsIn(hello.People)
		if want := residentsWanted(real, LobbyCap); len(bots) != want {
			t.Fatalf("real %d: %+v", real, bots)
		}
		for _, def := range all[:len(bots)] {
			botByPersona(t, bots, def.ID)
		}
	}
	peer.drain()
}
