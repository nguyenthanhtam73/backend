package mascot

import (
	"testing"
	"time"
)

func TestMissedStageTable(t *testing.T) {
	prev := 0
	for _, s := range missedStages {
		if s.MinDay <= prev {
			t.Fatalf("stages must increase: %+v", s)
		}
		prev = s.MinDay
		if s.Mood == "" || s.LineVI == "" || s.LineEN == "" {
			t.Fatalf("empty stage: %+v", s)
		}
	}
	if len(missedStages) != 10 {
		t.Fatalf("stages: %d", len(missedStages))
	}
}

func TestMissedScheduleEveryBoundary(t *testing.T) {
	var (
		normal   = stage{Mood: "normal", LineVI: "Nay chăm da chưa nè?", LineEN: "Skincare today yet?"}
		sleepy   = stage{Mood: "sleepy", LineVI: "Hôm nay mình chăm da cùng nhau nha?", LineEN: "Shall we do skincare together today?"}
		pillow   = stage{Mood: "sad_pillow", LineVI: "Bé Da ôm gối chờ bạn chăm da nè.", LineEN: "Bé Da is hugging a pillow, waiting for skincare time."}
		pouty    = stage{Mood: "pouty_arms_crossed", LineVI: "Bé Da khoanh tay đợi bạn nè.", LineEN: "Bé Da crossed her arms, waiting for you."}
		still    = stage{Mood: "pouty_arms_crossed", LineVI: "Bé Da vẫn ngồi đây chờ bạn quay lại chăm da nè.", LineEN: "Bé Da is still here, waiting for you to come back to your skincare."}
		note     = stage{Mood: "note_on_mirror", LineVI: "Bé Da để lại lời nhắn: nhớ bạn lắm đó!", LineEN: "Bé Da left a note: missing you!"}
		pot      = stage{Mood: "pot_on_head_corner", LineVI: "Bé Da đội nồi làm trò, chờ bạn quay lại nè.", LineEN: "Bé Da is goofing around with a pot, waiting for you."}
		suitcase = stage{Mood: "suitcase_leaving", LineVI: "Bé Da ra ngoài dạo một chút, bạn về thì gọi Bé Da nha.", LineEN: "Bé Da went out for a little walk. Call when you're back!"}
		comeBack = stage{Mood: "waiting_door_sign", LineVI: "Bé Da chờ bạn ở cửa nè.", LineEN: "Bé Da is waiting for you at the door."}
		gone     = stage{Mood: "waiting_door_sign", LineVI: "Bé Da nhớ bạn rồi đó, quay lại chăm da với Bé Da nha.", LineEN: "Bé Da misses you. Come back for skincare together!"}
	)
	cases := []struct {
		days  int
		want  stage
		messy int
	}{
		{0, stage{}, 0},
		{1, normal, 0},
		{2, sleepy, 0},
		{3, pillow, 0},
		{4, pouty, 1},
		{5, pouty, 1},
		{6, still, 1},
		{7, still, 1},
		{8, note, 2},
		{9, note, 2},
		{10, pot, 3},
		{11, pot, 3},
		{12, suitcase, 3},
		{13, comeBack, 3},
		{14, gone, 4},
		{40, gone, 4},
	}
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	for _, tc := range cases {
		st, ok := stageFor(tc.days)
		if ok != (tc.days > 0) || st.Mood != tc.want.Mood || st.LineVI != tc.want.LineVI || st.LineEN != tc.want.LineEN {
			t.Fatalf("stageFor(%d) = %+v %v", tc.days, st, ok)
		}
		if got := MessyLevel(tc.days); got != tc.messy {
			t.Fatalf("MessyLevel(%d) = %d", tc.days, got)
		}
		got := Derive(Input{Today: today, LastCheckInDay: today.AddDate(0, 0, -tc.days)})
		if got.MissedDays != tc.days || got.MessyLevel != tc.messy {
			t.Fatalf("day %d: missed=%d messy=%d", tc.days, got.MissedDays, got.MessyLevel)
		}
		want := tc.want
		if tc.days == 0 {
			want = stage{Mood: moodHappy, LineVI: "Hôm nay da ổn.", LineEN: "Skin looks okay today."}
		}
		if got.Mood != want.Mood || got.LineVI != want.LineVI || got.LineEN != want.LineEN {
			t.Fatalf("day %d: %s %q / %q", tc.days, got.Mood, got.LineVI, got.LineEN)
		}
	}
}

func TestFinishedSessionResetsMissAndMessy(t *testing.T) {
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	rows := []RoutineDay{
		{Date: today.AddDate(0, 0, -21), Morning: []Step{{ID: "wash", Completed: true}}},
		{Date: today, Evening: []Step{{ID: "moisturizer", Completed: true}, {ID: "lip", Completed: true}}},
	}
	latest := &CheckView{Conditions: []string{"breakout", "oily"}}
	got := Derive(Input{Today: today, Routines: rows, Latest: latest, LastCareDay: today})
	if got.Mood != moodHug || got.MissedDays != 0 || got.MessyLevel != 0 {
		t.Fatalf("return: %+v", got)
	}
	if got.LineVI != "Ôm cái đã, rồi Bé Da vui." || got.LineEN != "A hug first, then Bé Da is happy." {
		t.Fatalf("hug lines: %q / %q", got.LineVI, got.LineEN)
	}
	if len(got.Marks) != 2 || got.Marks[0].ID != "acne" || got.Marks[1].ID != "oily" {
		t.Fatalf("marks stay: %+v", got.Marks)
	}
	if got.RoutineToday.PMDone != 2 || got.RoutineToday.PMTotal != 2 || got.LastStepDone != "lip" {
		t.Fatalf("routine: %+v step %s", got.RoutineToday, got.LastStepDone)
	}
}

func TestOneTickKeepsBeDaFromSulking(t *testing.T) {
	today := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	day := func(offset int) time.Time { return today.AddDate(0, 0, offset) }
	ticked := func(offset int) RoutineDay {
		return RoutineDay{Date: day(offset), Morning: []Step{{ID: "wash", Completed: true}, {ID: "spf"}}, Evening: []Step{{ID: "cream"}}}
	}
	eveningTick := RoutineDay{Date: today, Morning: []Step{{ID: "wash"}}, Evening: []Step{{ID: "cream", Completed: true}, {ID: "lip"}}}
	full := RoutineDay{Date: today, Morning: []Step{{ID: "wash", Completed: true}}, Evening: []Step{{ID: "cream", Completed: true}}}
	open := RoutineDay{Date: today, Morning: []Step{{ID: "wash"}, {ID: "spf"}}}

	cases := []struct {
		name   string
		in     Input
		mood   string
		missed int
		messy  int
	}{
		{"brand new", Input{}, moodHappy, 0, 0},
		{"brand new, open checklist", Input{Routines: []RoutineDay{open}}, moodHappy, 0, 0},
		{"first tick ever", Input{Routines: []RoutineDay{ticked(0)}}, moodHappy, 0, 0},
		{"partial today, partial yesterday", Input{Routines: []RoutineDay{ticked(0), ticked(-1)}}, moodHappy, 0, 0},
		{"partial today, checked in yesterday", Input{Routines: []RoutineDay{ticked(0)}, LastCheckInDay: day(-1)}, moodHappy, 0, 0},
		{"partial today after missing yesterday", Input{Routines: []RoutineDay{ticked(0), ticked(-2)}}, moodHug, 0, 0},
		{"evening tick after a long gap", Input{Routines: []RoutineDay{eveningTick}, LastCheckInDay: day(-30)}, moodHug, 0, 0},
		{"full today after missing yesterday", Input{Routines: []RoutineDay{full, ticked(-2)}}, moodHug, 0, 0},
		{"tick after a gap older than the window", Input{Routines: []RoutineDay{ticked(0)}, LastCareDay: day(-500)}, moodHug, 0, 0},
		{"partial yesterday", Input{Routines: []RoutineDay{open, ticked(-1)}}, "normal", 1, 0},
		{"open today after a partial day", Input{Routines: []RoutineDay{open, ticked(-4)}}, "pouty_arms_crossed", 4, 1},
		{"care older than the window", Input{Routines: []RoutineDay{open}, LastCareDay: day(-500)}, "waiting_door_sign", 500, 4},
		{"check-in today, no tick", Input{Routines: []RoutineDay{open}, LastCheckInDay: today, PriorCheckInDay: day(-9)}, moodHappy, 0, 0},
		{"checked in yesterday and today, then ticked", Input{Routines: []RoutineDay{ticked(0), ticked(-5)}, LastCheckInDay: today, PriorCheckInDay: day(-1)}, moodHappy, 0, 0},
		{"checked in today after a gap, then ticked", Input{Routines: []RoutineDay{ticked(0)}, LastCheckInDay: today, PriorCheckInDay: day(-3)}, moodHug, 0, 0},
	}
	for _, tc := range cases {
		in := tc.in
		in.Today = today
		got := Derive(in)
		if got.Mood != tc.mood || got.MissedDays != tc.missed || got.MessyLevel != tc.messy {
			t.Errorf("%s: mood=%s missed=%d messy=%d", tc.name, got.Mood, got.MissedDays, got.MessyLevel)
		}
	}
}

func TestPartialTickSetsLastCare(t *testing.T) {
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	got := Derive(Input{
		Today:          today,
		LastCheckInDay: today.AddDate(0, 0, -2),
		Routines: []RoutineDay{
			{Date: today, Morning: []Step{{ID: "wash", Completed: true}, {ID: "spf"}}},
		},
	})
	if got.LastCare == nil || !got.LastCare.Equal(today) {
		t.Fatalf("care %v", got.LastCare)
	}
	if got.RoutineToday.AMDone != 1 || got.RoutineToday.AMTotal != 2 || got.LastStepDone != "wash" {
		t.Fatalf("counts: %+v %s", got.RoutineToday, got.LastStepDone)
	}
	if got.StreakDays != 0 {
		t.Fatalf("one tick is not a finished session, streak %d", got.StreakDays)
	}
}

func TestCareAnchorMissedDays(t *testing.T) {
	today := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)

	checkNewer := today.AddDate(0, 0, -1)
	routineOlder := today.AddDate(0, 0, -5)
	got := Derive(Input{Today: today, LastCheckInDay: checkNewer, LastCareDay: routineOlder})
	if got.MissedDays != 1 || got.Mood != "normal" {
		t.Fatalf("check-in newer: missed=%d mood=%s", got.MissedDays, got.Mood)
	}
	if got.LastCare == nil || !got.LastCare.Equal(routineOlder) {
		t.Fatalf("check-in newer care %v", got.LastCare)
	}

	routineNewer := today.AddDate(0, 0, -1)
	checkOlder := today.AddDate(0, 0, -5)
	got = Derive(Input{Today: today, LastCheckInDay: checkOlder, LastCareDay: routineNewer})
	if got.MissedDays != 1 || got.Mood != "normal" {
		t.Fatalf("routine newer: missed=%d mood=%s", got.MissedDays, got.Mood)
	}
	if got.LastCare == nil || !got.LastCare.Equal(routineNewer) || got.LastCheckIn != nil {
		t.Fatalf("routine newer care %v check %v", got.LastCare, got.LastCheckIn)
	}
}

func TestNoHistoryIsHappy(t *testing.T) {
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	got := Derive(Input{Today: today})
	if got.Mood != moodHappy || got.MissedDays != 0 || got.MessyLevel != 0 {
		t.Fatalf("%+v", got)
	}
	if got.LineVI != "Hôm nay da ổn." || got.LineEN != "Skin looks okay today." {
		t.Fatalf("lines %q %q", got.LineVI, got.LineEN)
	}
}

func TestSkinMarksLevelsAndLines(t *testing.T) {
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	clarity := 0.2
	latest := &CheckView{
		At:         today.Add(8 * time.Hour),
		Conditions: []string{"oily", "breakout", "hyperpigmentation", "normal", "combo"},
		Symptoms:   []string{"post_acne_marks"},
		Zones: []ZoneCue{
			{Text: "má có nốt mụn", Severity: "moderate"},
			{Text: "da bóng vùng mũi", Severity: "mild"},
		},
		Gauges: Gauges{Clarity: &clarity},
	}
	prevClarity := 0.55
	prev := &CheckView{
		Conditions: []string{"hyperpigmentation"},
		Gauges:     Gauges{Clarity: &prevClarity},
	}
	got := Derive(Input{Today: today, Latest: latest, Previous: prev})
	if got.Mood != "dark_spot" {
		t.Fatalf("mood %s", got.Mood)
	}
	if got.LineVI != "Hôm nay thấy vết thâm nhẹ và nốt mới." || got.LineEN != "Today shows a faint mark and a few spots." {
		t.Fatalf("lines %q / %q", got.LineVI, got.LineEN)
	}
	want := map[string]string{"acne": levelMedium, "oily": levelLight, "dark_spot": levelHeavy}
	if len(got.Marks) != len(want) {
		t.Fatalf("marks %+v", got.Marks)
	}
	for _, m := range got.Marks {
		if want[m.ID] != m.Level {
			t.Fatalf("mark %+v", m)
		}
	}
	if len(got.MarksPrev) != 1 || got.MarksPrev[0].ID != "dark_spot" || got.MarksPrev[0].Level != levelMedium {
		t.Fatalf("prev %+v", got.MarksPrev)
	}
	if got.LastCheckIn == nil || !got.LastCheckIn.Equal(latest.At.UTC()) {
		t.Fatalf("check-in time")
	}
}

func TestSparkleWhenImproved(t *testing.T) {
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	prevOverall, nextOverall := 0.40, 0.55
	got := Derive(Input{
		Today: today,
		Latest: &CheckView{
			Conditions: []string{"dry"},
			Gauges:     Gauges{Overall: &nextOverall, Hydration: &nextOverall},
		},
		Previous: &CheckView{
			Conditions: []string{"dry"},
			Gauges:     Gauges{Overall: &prevOverall, Hydration: &prevOverall},
		},
	})
	if got.Mood != moodSparkle {
		t.Fatalf("mood %s", got.Mood)
	}
	if got.LineVI != "Da khá hơn lần trước, vẫn thấy da hơi khô." {
		t.Fatalf("line %q", got.LineVI)
	}
}

func TestNewAcneIsNotSparkle(t *testing.T) {
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	prevOverall, nextOverall := 0.40, 0.70
	got := Derive(Input{
		Today: today,
		Latest: &CheckView{
			Conditions: []string{"breakout"},
			Symptoms:   []string{"new_breakouts"},
			Gauges:     Gauges{Overall: &nextOverall},
		},
		Previous: &CheckView{
			Conditions: []string{"oily"},
			Gauges:     Gauges{Overall: &prevOverall},
		},
	})
	if got.Mood != "acne" {
		t.Fatalf("mood %s marks %+v", got.Mood, got.Marks)
	}
}

func TestMissedMoodKeepsMarks(t *testing.T) {
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	got := Derive(Input{
		Today:          today,
		LastCheckInDay: today.AddDate(0, 0, -4),
		Latest:         &CheckView{Conditions: []string{"oily", "breakout", "pih"}},
	})
	if got.Mood != "pouty_arms_crossed" || got.MessyLevel != 1 {
		t.Fatalf("mood %s messy %d", got.Mood, got.MessyLevel)
	}
	if len(got.Marks) != 3 {
		t.Fatalf("marks %+v", got.Marks)
	}
}

func TestGaugeFallbackAndSeverityMap(t *testing.T) {
	if mapSeverity("pronounced") != levelHeavy || mapSeverity("dense") != levelHeavy {
		t.Fatal("heavy")
	}
	if mapSeverity("moderate") != levelMedium || mapSeverity("nope") != "" {
		t.Fatal("map")
	}
	hydration := 0.5
	got := levelFor("dry", &CheckView{Gauges: Gauges{Hydration: &hydration}})
	if got != levelMedium {
		t.Fatalf("gauge %s", got)
	}
	got = levelFor("red", &CheckView{Zones: []ZoneCue{{Text: "má hơi đỏ", Severity: "mild"}}})
	if got != levelLight {
		t.Fatalf("zone %s", got)
	}
	got = levelFor("dry", &CheckView{Zones: []ZoneCue{{Text: "không thấy gì", Severity: "pronounced"}}})
	if got != levelLight {
		t.Fatalf("không must not read as dryness, got %s", got)
	}
}

func TestStreakSource(t *testing.T) {
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	done := []Step{{ID: "wash", Completed: true}}
	rows := []RoutineDay{
		{Date: today, Morning: done},
		{Date: today.AddDate(0, 0, -1), Evening: done},
		{Date: today.AddDate(0, 0, -2), Morning: []Step{{ID: "wash", Completed: false}}},
	}
	got := Derive(Input{Today: today, Routines: rows})
	if got.StreakDays != 2 {
		t.Fatalf("routine streak %d", got.StreakDays)
	}
	n := 0
	got = Derive(Input{Today: today, Routines: rows, StreakFromRow: &n})
	if got.StreakDays != 0 {
		t.Fatalf("row streak wins, got %d", got.StreakDays)
	}
	n = 9
	got = Derive(Input{Today: today, Routines: rows, StreakFromRow: &n})
	if got.StreakDays != 9 {
		t.Fatalf("stored %d", got.StreakDays)
	}
}

func TestKeptUpSessionStaysHappy(t *testing.T) {
	today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	done := []Step{{ID: "wash", Completed: true}}
	got := Derive(Input{
		Today:       today,
		LastCareDay: today,
		Routines: []RoutineDay{
			{Date: today, Morning: done},
			{Date: today.AddDate(0, 0, -1), Morning: done},
		},
	})
	if got.Mood != moodHappy || got.MissedDays != 0 || got.MessyLevel != 0 {
		t.Fatalf("%+v", got)
	}
}
