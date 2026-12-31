package mascot

// Missed-day moods are a data table. A new stage is another row: the mood
// string is free-form, so it does not need a schema change.
// The row used is the one with the greatest MinDay that is still <= missed days.
// Day 0 (a finished session, or no routine yet) is not in the table.

const (
	minNormal      = 1
	minSleepy      = 2
	minSadPillow   = 3
	minPouty       = 4
	minBackTurned  = 6
	minNote        = 8
	minPot         = 10
	minSuitcase    = 12
	minWaitingDoor = 13
	minAbandoned   = 14
)

type stage struct {
	MinDay int
	Mood   string
	LineVI string
	LineEN string
}

// missedStages is ordered by MinDay ascending. stageFor relies on that.
var missedStages = []stage{
	{minNormal, "normal", "Nay chăm da chưa nè?", "Skincare today yet?"},
	{minSleepy, "sleepy", "Hôm nay mình chăm da cùng nhau nha?", "Shall we do skincare together today?"},
	{minSadPillow, "sad_pillow", "Bé Da ôm gối chờ bạn chăm da nè.", "Bé Da is hugging a pillow, waiting for skincare time."},
	{minPouty, "pouty_arms_crossed", "Bé Da khoanh tay đợi bạn nè.", "Bé Da crossed her arms, waiting for you."},
	{minBackTurned, "pouty_arms_crossed", "Bé Da vẫn ngồi đây chờ bạn quay lại chăm da nè.", "Bé Da is still here, waiting for you to come back to your skincare."},
	{minNote, "note_on_mirror", "Bé Da để lại lời nhắn: nhớ bạn lắm đó!", "Bé Da left a note: missing you!"},
	{minPot, "pot_on_head_corner", "Bé Da đội nồi làm trò, chờ bạn quay lại nè.", "Bé Da is goofing around with a pot, waiting for you."},
	{minSuitcase, "suitcase_leaving", "Bé Da ra ngoài dạo một chút, bạn về thì gọi Bé Da nha.", "Bé Da went out for a little walk. Call when you're back!"},
	{minWaitingDoor, "waiting_door_sign", "Bé Da chờ bạn ở cửa nè.", "Bé Da is waiting for you at the door."},
	{minAbandoned, "waiting_door_sign", "Bé Da nhớ bạn rồi đó, quay lại chăm da với Bé Da nha.", "Bé Da misses you. Come back for skincare together!"},
}

func stageFor(missed int) (stage, bool) {
	var hit stage
	ok := false
	for _, s := range missedStages {
		if missed >= s.MinDay {
			hit = s
			ok = true
		}
	}
	return hit, ok
}

// MessyLevel is how untidy the room looks, from missed days.
// 0 below day 4, 1 from 4, 2 from 8, 3 from 10, 4 from 14.
// A check-in today or one ticked routine step today resets missed days, so
// the level resets with them.
func MessyLevel(missed int) int {
	switch {
	case missed >= minAbandoned:
		return 4
	case missed >= minPot:
		return 3
	case missed >= minNote:
		return 2
	case missed >= minPouty:
		return 1
	default:
		return 0
	}
}
