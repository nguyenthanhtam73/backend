package domain

import (
	"strings"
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
	ClosetHairBoyShort: true, ClosetHairBoyParted: true, ClosetOutfitBoyTee: true,
	ClosetOutfitBoyHoodie: true, ClosetOutfitBoyPajamas: true, ClosetBlueHeadband: true,
}

func TestAICompanionsAreSixDistinctPeople(t *testing.T) {
	// Order, member ids and genders are part of the wire contract. The order is
	// also the order Hall 1's residents join in.
	want := []struct{ id, member, gender string }{
		{AICompanionMay, "beda0a10-0000-4000-8000-000000000001", MascotGenderFemale},
		{AICompanionGio, "beda0a10-0000-4000-8000-000000000005", MascotGenderMale},
		{AICompanionCam, "beda0a10-0000-4000-8000-000000000002", MascotGenderFemale},
		{AICompanionMam, "beda0a10-0000-4000-8000-000000000006", MascotGenderMale},
		{AICompanionTra, "beda0a10-0000-4000-8000-000000000003", MascotGenderFemale},
		{AICompanionSuong, "beda0a10-0000-4000-8000-000000000004", MascotGenderFemale},
	}
	all := AICompanions()
	if len(all) != len(want) {
		t.Fatalf("personas %d", len(all))
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for i, c := range all {
		if ids[c.ID] || names[c.Name] {
			t.Fatalf("duplicate %+v", c)
		}
		ids[c.ID], names[c.Name] = true, true
		if c.ID != want[i].id || c.MemberID.String() != want[i].member || c.Gender != want[i].gender {
			t.Fatalf("persona %d: %+v", i, c)
		}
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
			want := CompanionLook{Outfit: c.NightOutfit, Hair: c.Hair, Accessory: c.NightAccessory}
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
				if id != "" && !companionCloset[id] {
					t.Fatalf("%s %s wears unknown item %q", c.ID, tc.name, id)
				}
			}
		}
		if c.WeekdayOutfit == c.WeekendOutfit || c.WeekdayOutfit == c.NightOutfit {
			t.Fatalf("%s has no rhythm: %+v", c.ID, c)
		}
		switch c.Gender {
		case MascotGenderMale:
			for _, tc := range cases {
				look := c.LookAt(tc.at)
				if !strings.HasPrefix(look.Hair, "hair_boy_") || !strings.HasPrefix(look.Outfit, "outfit_boy_") ||
					(look.Accessory != "" && look.Accessory != ClosetBlueHeadband) {
					t.Fatalf("%s %s: %+v", c.ID, tc.name, look)
				}
			}
		default:
			if c.NightOutfit != MascotDefaultTrialOutfit || c.NightAccessory != MascotItemAccessoryPinkHeadband {
				t.Fatalf("%s night look changed: %+v", c.ID, c)
			}
		}
	}
}
