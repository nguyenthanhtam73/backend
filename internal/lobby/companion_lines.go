package lobby

import (
	"time"

	"github.com/dadiary/backend/internal/domain"
)

// companionVoice is how one persona behaves. The speech is fixed text; there
// is no model call.
type companionVoice struct {
	replyAfter  time.Duration
	strollEvery time.Duration
	spot        int
	greetings   []string
	replies     map[string][]string
	gift        string
}

var companionVoices = map[string]companionVoice{
	domain.AICompanionMay: {
		replyAfter: 1200 * time.Millisecond, strollEvery: 9 * time.Second, spot: 1,
		greetings: []string{"Chào bạn mới ghé sảnh nè!", "Bạn tới rồi, Mây vui ghê!"},
		replies: map[string][]string{
			OpWave:       {"Mây vẫy lại nè!", "Hi hi, chào bạn nha!"},
			OpHeart:      {"Tim của Mây gửi bạn nè!", "Ấm lòng ghê á!"},
			OpCheer:      {"Cố lên nha, Mây tin bạn!", "Hôm nay mình cùng cố nè!"},
			OpPoke:       {"Ui, nhột quá à!", "Chọc lại bạn nè!"},
			OpCompliment: {"Bạn cũng xinh lắm luôn!", "Mây ngại quá, cảm ơn nha!"},
		},
		gift: "Bé Mây tặng bạn 5 xu nè!",
	},
	domain.AICompanionCam: {
		replyAfter: time.Second, strollEvery: 7 * time.Second, spot: 4,
		greetings: []string{"Hello bạn! Cam đang dạo nè!", "Vào chơi với Cam đi!"},
		replies: map[string][]string{
			OpWave:       {"Yo! Chào bạn nha!", "Cam vẫy hai tay luôn!"},
			OpHeart:      {"Tim bay vèo vèo!", "Cam thích lắm á!"},
			OpCheer:      {"Quẩy lên nào!", "Năng lượng cam tươi đây!"},
			OpPoke:       {"Á, bắt được Cam rồi!", "Đố bạn chọc trúng lần nữa!"},
			OpCompliment: {"Cam biết mà, hì hì!", "Cảm ơn nha, bạn tinh mắt ghê!"},
		},
		gift: "Bé Cam tặng bạn 5 xu nè!",
	},
	domain.AICompanionTra: {
		replyAfter: 1600 * time.Millisecond, strollEvery: 12 * time.Second, spot: 7,
		greetings: []string{"Chào bạn, ngồi nghỉ xíu nha.", "Trà chào bạn nè, nhớ uống nước đó."},
		replies: map[string][]string{
			OpWave:       {"Chào bạn nha, thong thả thôi.", "Trà thấy bạn rồi nè."},
			OpHeart:      {"Gửi bạn một chút bình yên.", "Thương bạn ghê."},
			OpCheer:      {"Từ từ mà chắc nha bạn.", "Bạn làm tốt lắm rồi đó."},
			OpPoke:       {"Ơ, Trà đang mơ màng mà.", "Chọc nhẹ thôi nha."},
			OpCompliment: {"Cảm ơn bạn, dễ thương ghê.", "Nghe xong vui cả ngày."},
		},
		gift: "Bé Trà tặng bạn 5 xu nè!",
	},
	domain.AICompanionSuong: {
		replyAfter: 1800 * time.Millisecond, strollEvery: 15 * time.Second, spot: 9,
		greetings: []string{"Chào bạn... Sương vui khi gặp bạn.", "Bạn ghé rồi nè, dạo cùng Sương nha."},
		replies: map[string][]string{
			OpWave:       {"Sương chào bạn nè...", "Gặp bạn vui quá."},
			OpHeart:      {"Sương giữ tim này nha.", "Tim nhỏ xíu cho bạn."},
			OpCheer:      {"Sương cổ vũ bạn nè!", "Mình cùng cố nha."},
			OpPoke:       {"Ui, giật mình à.", "Bạn nghịch ghê đó."},
			OpCompliment: {"Sương đỏ mặt rồi nè.", "Bạn nói vậy Sương vui lắm."},
		},
		gift: "Bé Sương tặng bạn 5 xu nè!",
	},
}

// companionReplyOp is the gesture a companion answers with.
func companionReplyOp(op string) string {
	if op == OpCompliment {
		return OpHeart
	}
	return op
}
