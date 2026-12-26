package domain

import (
	"testing"
	"time"

	"github.com/dadiary/backend/internal/streaktime"
)

// The frontend draws only these closet ids; anything else shows as pajamas.
var companionCloset = map[string]bool{
	MascotDefaultTrialOutfit: true, MascotItemAccessoryPinkHeadband: true,
	ClosetOutfitAoLen: true, ClosetOutfitHoodie: true, ClosetOutfitAoThunYem: true,
	ClosetOutfitVayHoa: true, ClosetOutfitAoDai: true,
	ClosetHairHighPony: true, ClosetHairShortBob: true, ClosetHairTwinTails: true, "hair_sleep_buns": true,
	ClosetClipFlower: true, ClosetClipRibbonBow: true,
}

func TestAICompanionsAreFourDistinctPeople(t *testing.T) {
	all := AICompanions()
	if len(all) != 4 {
		t.Fatalf("personas %d", len(all))
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, c := range all {
		if ids[c.ID] || names[c.Name] {
			t.Fatalf("duplicate %+v", c)
		}
		ids[c.ID], names[c.Name] = true, true
		byID, ok := AICompanionByID(c.ID)
		byMember, ok2 := AICompanionByMemberID(c.MemberID)
		if !ok || !ok2 || byID.ID != c.ID || byMember.ID != c.ID {
			t.Fatalf("lookup %s", c.ID)
		}
	}
	if _, ok := AICompanionByID("be_nobody"); ok {
		t.Fatal("unknown persona")
	}
}

func TestAICompanionLookFollowsVietnamTime(t *testing.T) {
	vn := func(day, hour, minute int) time.Time {
		return time.Date(2026, 3, day, hour, minute, 0, 0, streaktime.Location)
	}
	// 2026-03-06 is a Friday, the 7th and 8th the weekend, the 9th a Monday.
	cases := []struct {
		name string
		at   time.Time
		want string
	}{
		{"friday dawn", vn(6, 5, 59), "night"},
		{"friday morning", vn(6, 6, 0), "weekday"},
		{"friday afternoon", vn(6, 17, 59), "weekday"},
		{"friday evening", vn(6, 18, 0), "night"},
		{"saturday noon", vn(7, 12, 0), "weekend"},
		{"sunday afternoon", vn(8, 17, 59), "weekend"},
		{"sunday night", vn(8, 23, 0), "night"},
		{"monday noon", vn(9, 12, 0), "weekday"},
		// 23:30 UTC Friday is 06:30 Saturday in Vietnam.
		{"utc input", time.Date(2026, 3, 6, 23, 30, 0, 0, time.UTC), "weekend"},
	}
	for _, c := range AICompanions() {
		for _, tc := range cases {
			look := c.LookAt(tc.at)
			want := CompanionLook{Outfit: MascotDefaultTrialOutfit, Hair: c.Hair, Accessory: MascotItemAccessoryPinkHeadband}
			switch tc.want {
			case "weekday":
				want.Outfit, want.Accessory = c.WeekdayOutfit, c.DayAccessory
			case "weekend":
				want.Outfit, want.Accessory = c.WeekendOutfit, c.DayAccessory
			}
			if look != want {
				t.Fatalf("%s %s: %+v want %+v", c.ID, tc.name, look, want)
			}
			for _, id := range []string{look.Outfit, look.Hair, look.Accessory} {
				if !companionCloset[id] {
					t.Fatalf("%s %s wears unknown item %q", c.ID, tc.name, id)
				}
			}
		}
		if c.WeekdayOutfit == c.WeekendOutfit || c.WeekdayOutfit == MascotDefaultTrialOutfit {
			t.Fatalf("%s has no rhythm: %+v", c.ID, c)
		}
	}
}
