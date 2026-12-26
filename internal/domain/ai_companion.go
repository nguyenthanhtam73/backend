package domain

import (
	"time"

	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

// Persona ids of the Bé Da AI companions. They are part of the wire contract.
const (
	AICompanionMay   = "be_may"
	AICompanionCam   = "be_cam"
	AICompanionTra   = "be_tra"
	AICompanionSuong = "be_suong"
	AICompanionGio   = "be_gio"
	AICompanionMam   = "be_mam"
)

// Closet ids the lobby and shared room draw (frontend lib/mascot/game/look.ts).
// An id the frontend does not know is drawn as the default pajamas, so the
// companions only wear these and the boy ids below.
const (
	ClosetOutfitAoLen     = "outfit_ao_len"
	ClosetOutfitHoodie    = "outfit_hoodie"
	ClosetOutfitAoThunYem = "outfit_ao_thun_yem"
	ClosetOutfitVayHoa    = "outfit_vay_hoa"
	ClosetOutfitAoDai     = "outfit_ao_dai"
	ClosetHairHighPony    = "hair_high_pony"
	ClosetHairShortBob    = "hair_short_bob"
	ClosetHairTwinTails   = "hair_twin_tails"
	ClosetClipFlower      = "accessory_flower_clip"
	ClosetClipRibbonBow   = "accessory_ribbon_bow"
)

// Closet ids only the male companions wear. The frontend draws them from
// these exact ids.
const (
	ClosetHairBoyShort     = "hair_boy_short"
	ClosetHairBoyParted    = "hair_boy_parted"
	ClosetOutfitBoyTee     = "outfit_boy_tee"
	ClosetOutfitBoyHoodie  = "outfit_boy_hoodie"
	ClosetOutfitBoyPajamas = "outfit_boy_pajamas"
	ClosetBlueHeadband     = "accessory_blue_headband"
)

// AIBuddyGiftCoins is the once-a-day xu from a real person's first gesture to
// a lobby companion on a Vietnam calendar day.
const AIBuddyGiftCoins int64 = 5

// CoinReasonAIBuddyGift is the user_coin_ledger reason for that gift.
const CoinReasonAIBuddyGift = "ai_buddy_daily"

// AICompanion is one fixed persona. MemberID is the user_id of its
// mascot_room_members row (kind "ai"). No users row has that id.
type AICompanion struct {
	ID       string
	Name     string
	MemberID uuid.UUID
	// Gender is MascotGenderMale or MascotGenderFemale.
	Gender         string
	Hair           string
	WeekdayOutfit  string
	WeekendOutfit  string
	DayAccessory   string
	NightOutfit    string
	NightAccessory string
}

// CompanionLook is what a persona wears at one moment.
type CompanionLook struct {
	Outfit    string
	Hair      string
	Accessory string
}

// The first four are Hall 1's residents in join order, alternating female and
// male so two, three, or four of them are always mixed.
var aiCompanions = [...]AICompanion{
	{
		ID: AICompanionMay, Name: "Bé Mây", MemberID: uuid.MustParse("beda0a10-0000-4000-8000-000000000001"),
		Gender: MascotGenderFemale, Hair: MascotItemHairSleepBuns, WeekdayOutfit: ClosetOutfitAoLen, WeekendOutfit: ClosetOutfitVayHoa,
		DayAccessory: ClosetClipFlower, NightOutfit: MascotDefaultTrialOutfit, NightAccessory: MascotItemAccessoryPinkHeadband,
	},
	{
		ID: AICompanionGio, Name: "Bé Gió", MemberID: uuid.MustParse("beda0a10-0000-4000-8000-000000000005"),
		Gender: MascotGenderMale, Hair: ClosetHairBoyShort, WeekdayOutfit: ClosetOutfitBoyTee, WeekendOutfit: ClosetOutfitBoyHoodie,
		NightOutfit: ClosetOutfitBoyPajamas, NightAccessory: ClosetBlueHeadband,
	},
	{
		ID: AICompanionCam, Name: "Bé Cam", MemberID: uuid.MustParse("beda0a10-0000-4000-8000-000000000002"),
		Gender: MascotGenderFemale, Hair: ClosetHairHighPony, WeekdayOutfit: ClosetOutfitHoodie, WeekendOutfit: ClosetOutfitAoDai,
		DayAccessory: ClosetClipRibbonBow, NightOutfit: MascotDefaultTrialOutfit, NightAccessory: MascotItemAccessoryPinkHeadband,
	},
	{
		ID: AICompanionMam, Name: "Bé Mầm", MemberID: uuid.MustParse("beda0a10-0000-4000-8000-000000000006"),
		Gender: MascotGenderMale, Hair: ClosetHairBoyParted, WeekdayOutfit: ClosetOutfitBoyHoodie, WeekendOutfit: ClosetOutfitBoyTee,
		NightOutfit: ClosetOutfitBoyPajamas,
	},
	{
		ID: AICompanionTra, Name: "Bé Trà", MemberID: uuid.MustParse("beda0a10-0000-4000-8000-000000000003"),
		Gender: MascotGenderFemale, Hair: ClosetHairShortBob, WeekdayOutfit: ClosetOutfitAoThunYem, WeekendOutfit: ClosetOutfitVayHoa,
		DayAccessory: ClosetClipFlower, NightOutfit: MascotDefaultTrialOutfit, NightAccessory: MascotItemAccessoryPinkHeadband,
	},
	{
		ID: AICompanionSuong, Name: "Bé Sương", MemberID: uuid.MustParse("beda0a10-0000-4000-8000-000000000004"),
		Gender: MascotGenderFemale, Hair: ClosetHairTwinTails, WeekdayOutfit: ClosetOutfitHoodie, WeekendOutfit: ClosetOutfitAoDai,
		DayAccessory: ClosetClipRibbonBow, NightOutfit: MascotDefaultTrialOutfit, NightAccessory: MascotItemAccessoryPinkHeadband,
	},
}

// AICompanions returns the personas in their fixed order.
func AICompanions() []AICompanion {
	out := make([]AICompanion, len(aiCompanions))
	copy(out, aiCompanions[:])
	return out
}

// AICompanionByID finds a persona by its wire id.
func AICompanionByID(id string) (AICompanion, bool) {
	for _, c := range aiCompanions {
		if c.ID == id {
			return c, true
		}
	}
	return AICompanion{}, false
}

// AICompanionByMemberID finds the persona behind a room member row.
func AICompanionByMemberID(id uuid.UUID) (AICompanion, bool) {
	for _, c := range aiCompanions {
		if c.MemberID == id {
			return c, true
		}
	}
	return AICompanion{}, false
}

// LookAt dresses the persona by the Asia/Ho_Chi_Minh clock. 18:00–05:59 is
// the persona's pajamas and night accessory every day. Daytime is casual
// Monday to Friday and an outing outfit on Saturday and Sunday.
func (c AICompanion) LookAt(t time.Time) CompanionLook {
	local := t.In(streaktime.Location)
	look := CompanionLook{Outfit: c.WeekdayOutfit, Hair: c.Hair, Accessory: c.DayAccessory}
	if h := local.Hour(); h < 6 || h >= 18 {
		look.Outfit = c.NightOutfit
		look.Accessory = c.NightAccessory
		return look
	}
	if d := local.Weekday(); d == time.Saturday || d == time.Sunday {
		look.Outfit = c.WeekendOutfit
	}
	return look
}
