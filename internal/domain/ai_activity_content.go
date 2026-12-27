package domain

import (
	"strings"
	"time"
)

// AIQuizOption is one answer choice.
type AIQuizOption struct {
	ID    string
	Label string
}

// AIQuizQuestion is one everyday skincare question. Correct is an index into
// Options.
type AIQuizQuestion struct {
	ID          string
	Prompt      string
	Options     []AIQuizOption
	Correct     int
	Explanation string
}

func aiQuiz(id, prompt string, correct int, explanation string, labels ...string) AIQuizQuestion {
	options := make([]AIQuizOption, len(labels))
	for i, label := range labels {
		options[i] = AIQuizOption{ID: string(rune('a' + i)), Label: label}
	}
	return AIQuizQuestion{ID: id, Prompt: prompt, Options: options, Correct: correct, Explanation: explanation}
}

// aiQuizBank is walked one question per day in this order.
var aiQuizBank = []AIQuizQuestion{
	aiQuiz("sunscreen_reapply", "Ở ngoài trời lâu thì bao lâu nên thoa lại kem chống nắng?", 1,
		"Kem chống nắng mỏng dần theo mồ hôi và ánh nắng, thoa lại khoảng 2 tiếng một lần là ổn nha.",
		"Chỉ cần thoa một lần buổi sáng", "Khoảng 2 tiếng một lần", "Khi nào thấy rát mới thoa"),
	aiQuiz("gentle_cleanse", "Rửa mặt thế nào thì dịu cho da nhất?", 2,
		"Xoa nhẹ bằng đầu ngón tay là đủ sạch rồi, chà mạnh chỉ làm da dễ đỏ rát thôi.",
		"Chà thật mạnh cho sạch sâu", "Dùng khăn kỳ kỹ mỗi ngày", "Xoa nhẹ bằng đầu ngón tay"),
	aiQuiz("damp_moisturizer", "Nên thoa kem dưỡng ẩm lúc nào thì da giữ ẩm tốt?", 0,
		"Da còn hơi ẩm sau khi rửa thì thoa dưỡng sẽ giữ nước lại được nhiều hơn đó.",
		"Ngay khi da còn hơi ẩm", "Đợi da khô căng hẳn", "Chỉ khi da bong tróc"),
	aiQuiz("squeeze_pimple", "Thấy một nốt mụn đang sưng đỏ, mình nên làm gì?", 3,
		"Nặn dễ làm mụn sưng to hơn và để lại vết thâm, cứ để yên cho da tự lành nha.",
		"Nặn ngay cho nhanh xẹp", "Chích bằng kim cho ra hết", "Chà thật kỹ chỗ đó", "Để yên, giữ sạch và không sờ tay"),
	aiQuiz("pillowcase", "Vỏ gối nên thay hoặc giặt bao lâu một lần?", 1,
		"Vỏ gối dính dầu, mồ hôi và tóc mỗi đêm, giặt khoảng mỗi tuần cho da đỡ bí nha.",
		"Vài tháng một lần", "Khoảng mỗi tuần một lần", "Khi nào thấy bẩn rõ mới giặt"),
	aiQuiz("cloudy_sunscreen", "Trời nhiều mây, âm u thì có cần chống nắng không?", 0,
		"Tia nắng vẫn xuyên qua mây, nên ngày râm cũng nên thoa chống nắng nhé.",
		"Vẫn cần, nắng vẫn xuyên qua mây", "Không cần, trời râm là an toàn", "Chỉ cần khi đi biển"),
	aiQuiz("exfoliate_frequency", "Đa số làn da nên tẩy da chết mấy lần một tuần?", 2,
		"1 đến 2 lần là vừa đủ, làm nhiều quá da dễ mỏng và rát.",
		"Mỗi ngày hai lần", "Ngày nào cũng phải làm", "Khoảng 1 đến 2 lần"),
	aiQuiz("wash_water", "Rửa mặt bằng nước nào là dễ chịu cho da nhất?", 1,
		"Nước mát hoặc hơi ấm làm sạch nhẹ nhàng, nước quá nóng dễ làm da khô căng.",
		"Nước thật nóng", "Nước mát hoặc hơi ấm", "Nước đá lạnh buốt"),
	aiQuiz("oily_moisturize", "Da dầu thì có cần dưỡng ẩm không?", 3,
		"Da dầu vẫn có thể thiếu nước, chọn loại mỏng nhẹ, thấm nhanh là ổn.",
		"Không, dầu là đủ ẩm rồi", "Chỉ khi trời lạnh", "Chỉ bôi ở mắt", "Có, chọn loại mỏng nhẹ"),
	aiQuiz("night_cleanse", "Đi ngoài về có thoa chống nắng, tối nên làm gì trước khi ngủ?", 0,
		"Tẩy trang rồi rửa mặt giúp lớp chống nắng và bụi trôi sạch, da ngủ ngon hơn.",
		"Tẩy trang rồi rửa mặt nhẹ", "Chỉ vẩy chút nước cho mát", "Để nguyên đi ngủ cho tiện"),
	aiQuiz("sweat_after_exercise", "Vừa tập thể dục xong, mồ hôi đầy mặt thì nên?", 2,
		"Rửa hoặc lau nhẹ sớm giúp mồ hôi và bụi không nằm lâu trên da.",
		"Để khô tự nhiên rồi đi ngủ", "Lau mạnh bằng tay áo", "Rửa hoặc lau nhẹ cho sạch sớm"),
	aiQuiz("sleep_hours", "Ngủ khoảng bao nhiêu tiếng mỗi đêm thì da hay tươi tỉnh?", 1,
		"Ngủ đủ khoảng 7 đến 9 tiếng giúp da có thời gian nghỉ và hồi lại.",
		"3 đến 4 tiếng", "7 đến 9 tiếng", "Trên 12 tiếng"),
	aiQuiz("face_towel", "Lau mặt sau khi rửa sao cho nhẹ da?", 0,
		"Thấm nhẹ bằng khăn sạch là đủ, chà qua chà lại dễ làm da bị xước.",
		"Thấm nhẹ bằng khăn mặt sạch", "Chà khăn thật mạnh cho khô", "Dùng chung khăn tắm cả nhà"),
	aiQuiz("new_product", "Muốn thử một món dưỡng da mới, nên làm gì trước?", 3,
		"Thử trên một vùng nhỏ vài ngày, không thấy ngứa đỏ thì mới dùng cả mặt nha.",
		"Bôi ngay thật dày cả mặt", "Trộn với món đang dùng", "Đổi luôn cả bộ một lúc", "Thử một vùng nhỏ trong vài ngày"),
	aiQuiz("lip_care", "Môi khô nẻ thì nên làm gì?", 1,
		"Liếm môi làm môi mau khô hơn, thoa son dưỡng và uống đủ nước sẽ đỡ nhiều.",
		"Liếm môi cho ướt", "Thoa son dưỡng và không liếm môi", "Bóc lớp da khô ra"),
	aiQuiz("neck_care", "Khi thoa dưỡng và chống nắng, vùng cổ thì sao?", 2,
		"Cổ cũng phơi nắng và lộ tuổi sớm, nhớ thoa luôn cả cổ nha.",
		"Không cần để ý", "Chỉ thoa khi mặc áo dài", "Thoa luôn như da mặt"),
	aiQuiz("humid_weather", "Trời nóng ẩm, da hay bóng nhờn thì nên?", 0,
		"Lớp dưỡng mỏng nhẹ giúp da thoáng, đỡ bí trong ngày oi.",
		"Dùng lớp dưỡng mỏng nhẹ", "Bôi kem thật đặc cho chắc", "Rửa mặt mười lần một ngày"),
	aiQuiz("wash_times", "Mỗi ngày rửa mặt mấy lần là vừa?", 1,
		"Sáng và tối là đủ, thêm một lần nhẹ khi đổ nhiều mồ hôi là được.",
		"Càng nhiều càng tốt", "Sáng và tối", "Vài ngày một lần"),
	aiQuiz("irritated_skin", "Da đang rát đỏ sau khi dùng đồ tẩy da chết, nên làm gì?", 2,
		"Cho da nghỉ, chỉ rửa dịu và dưỡng ẩm đến khi da êm lại nhé.",
		"Tẩy thêm cho bong hết", "Xông mặt thật nóng", "Tạm ngưng, chỉ rửa dịu và dưỡng ẩm"),
	aiQuiz("sunscreen_amount", "Thoa chống nắng cho cả mặt thì nên lấy bao nhiêu?", 3,
		"Khoảng hai đốt ngón tay mới đủ che, thoa mỏng quá thì không bảo vệ được mấy.",
		"Một hạt đậu nhỏ xíu", "Chỉ chấm ở trán", "Lúc nào nhớ thì quẹt chút", "Khoảng hai đốt ngón tay"),
	aiQuiz("phone_screen", "Hay áp điện thoại vào má khi nói chuyện, mình nên?", 0,
		"Màn hình dính nhiều bụi bẩn, lau thường xuyên hoặc đeo tai nghe cho má đỡ bí.",
		"Lau màn hình thường xuyên", "Không cần quan tâm", "Áp chặt hơn cho rõ tiếng"),
	aiQuiz("drink_water", "Uống nước thế nào cho cơ thể và da đỡ khô?", 1,
		"Uống từng chút đều trong ngày dễ chịu hơn là dồn một lúc thật nhiều.",
		"Đợi khát khô cổ mới uống", "Uống đều trong ngày", "Uống dồn vào buổi tối"),
	aiQuiz("brush_cleaning", "Cọ và bông mút trang điểm nên được?", 2,
		"Giặt thường xuyên rồi phơi khô giúp dụng cụ không tích bụi và dầu lên da.",
		"Dùng đến khi hỏng thì thôi", "Cho bạn bè mượn chung", "Giặt thường xuyên và phơi khô"),
	aiQuiz("dry_season", "Mùa hanh khô, da hay bong nhẹ thì nên?", 0,
		"Dưỡng ẩm đều sáng tối và tránh chà xát, da sẽ mềm lại dần.",
		"Dưỡng ẩm đều và tránh chà mạnh", "Cạo cho hết vảy", "Rửa nước thật nóng"),
	aiQuiz("clean_hands", "Vì sao nên rửa tay trước khi chạm lên mặt?", 3,
		"Tay chạm đủ thứ cả ngày, rửa sạch thì bụi và vi khuẩn đỡ lên da mặt.",
		"Để tay mát hơn", "Để mặt trắng ngay", "Không cần thiết đâu", "Để không mang bụi bẩn lên da"),
	aiQuiz("strong_sun", "Ra đường lúc nắng gắt, ngoài kem chống nắng nên thêm gì?", 1,
		"Mũ rộng vành, áo khoác và kính giúp che thêm, da đỡ sạm hơn nhiều.",
		"Không cần gì thêm", "Mũ, áo chống nắng và kính", "Xịt nước cho mát là đủ"),
	aiQuiz("after_sunburn", "Đi nắng về thấy da hơi rát, mình nên?", 2,
		"Làm mát nhẹ và dưỡng ẩm dịu giúp da đỡ rát, đừng chà hay tẩy da chết lúc này.",
		"Tẩy da chết ngay", "Chườm đá trực tiếp thật lâu", "Làm mát nhẹ và dưỡng ẩm dịu"),
	aiQuiz("hair_on_face", "Tóc mái bết cứ dính vào trán, mình nên?", 0,
		"Kẹp gọn tóc và gội sạch giúp trán đỡ dính dầu từ tóc.",
		"Kẹp gọn và giữ tóc sạch", "Để vậy cho che trán", "Xịt thêm cho tóc dính chặt"),
	aiQuiz("fruit_veg", "Ăn uống thế nào thì tốt cho làn da?", 1,
		"Ăn đa dạng rau củ, trái cây là cách nhẹ nhàng chăm da từ bên trong.",
		"Chỉ uống trà sữa mỗi ngày", "Đủ bữa, nhiều rau củ và trái cây", "Nhịn ăn cho da đẹp"),
	aiQuiz("morning_order", "Buổi sáng, bước nào nên nằm cuối cùng?", 2,
		"Chống nắng là lớp áo ngoài cùng, thoa sau dưỡng ẩm để che nắng tốt nhất.",
		"Rửa mặt", "Dưỡng ẩm", "Kem chống nắng"),
}

// AILostItem is one thing a persona can drop in the park. Hint takes the
// owner's short name and the area it was dropped in.
type AILostItem struct {
	ID   string
	Name string
	hint string
	// femaleOnly items are never dropped by a male companion.
	femaleOnly bool
}

// HintFor is the cute hint for this item.
func (it AILostItem) HintFor(owner AICompanion, area string) string {
	return strings.NewReplacer("{name}", owner.ShortName(), "{area}", area).Replace(it.hint)
}

var aiLostItems = []AILostItem{
	{ID: "sunscreen_tube", Name: "Tuýp kem chống nắng", hint: "{name} để quên tuýp kem chống nắng đâu đó {area}. Nắng lên là cần ngay á!"},
	{ID: "pink_headband", Name: "Băng đô hồng", hint: "Băng đô hồng của {name} bay đâu mất rồi, hình như {area} đó.", femaleOnly: true},
	{ID: "pocket_mirror", Name: "Gương cầm tay", hint: "{name} soi gương xong quên cất. Bạn ngó thử {area} nha!"},
	{ID: "facial_mist", Name: "Chai xịt khoáng", hint: "Chai xịt khoáng của {name} lăn đâu rồi, tìm giúp {area} nha."},
	{ID: "lip_balm", Name: "Son dưỡng môi", hint: "Son dưỡng của {name} rơi mất tiêu, chắc là {area} thôi."},
	{ID: "hair_clip", Name: "Kẹp tóc hoa", hint: "{name} làm rớt kẹp tóc hoa lúc dạo chơi {area} rồi nè.", femaleOnly: true},
}

// ShortName is how a persona speaks of itself in hints and third-person lines.
func (c AICompanion) ShortName() string {
	return c.Name
}

// aiVoice is the fixed speech of one persona. {item} in thanks is replaced
// with the returned item's name.
type aiVoice struct {
	stories     []string
	greetings   []string
	visitReply  []string
	thanks      []string
	washDone    []string
	washCoaches [4]string
}

// AIWashCoachLine is one line shown at AtSecond of the face wash.
type AIWashCoachLine struct {
	AtSecond int
	Text     string
}

var aiWashStageSeconds = [4]int{0, 20, 40, 60}

// AIWashCoaching is the persona's lines for the 60 second stages.
func AIWashCoaching(c AICompanion) []AIWashCoachLine {
	v := aiVoices[c.ID]
	out := make([]AIWashCoachLine, len(aiWashStageSeconds))
	for i, at := range aiWashStageSeconds {
		out[i] = AIWashCoachLine{AtSecond: at, Text: v.washCoaches[i]}
	}
	return out
}

func aiLine(lines []string, c AICompanion, now time.Time) string {
	if len(lines) == 0 {
		return ""
	}
	offset := 0
	for i, other := range aiCompanions {
		if other.ID == c.ID {
			offset = i * 3
		}
	}
	return lines[(aiDayNumber(now)+offset)%len(lines)]
}

// AIDailyStory is the persona's skin diary line for now's day.
func AIDailyStory(c AICompanion, now time.Time) string {
	return aiLine(aiVoices[c.ID].stories, c, now)
}

// AIRoomGreeting is what the persona says when visiting the room.
func AIRoomGreeting(c AICompanion, now time.Time) string {
	return aiLine(aiVoices[c.ID].greetings, c, now)
}

// AIRoomReply answers a greeting.
func AIRoomReply(c AICompanion, now time.Time) string {
	return aiLine(aiVoices[c.ID].visitReply, c, now)
}

// AILostItemThanks is the owner's thank-you for a returned item.
func AILostItemThanks(c AICompanion, item AILostItem, now time.Time) string {
	return strings.ReplaceAll(aiLine(aiVoices[c.ID].thanks, c, now), "{item}", strings.ToLower(item.Name))
}

// AIWashDoneLine is said after a finished face wash.
func AIWashDoneLine(c AICompanion, now time.Time) string {
	return aiLine(aiVoices[c.ID].washDone, c, now)
}

var aiVoices = map[string]aiVoice{
	AICompanionMay: {
		stories: []string{
			"Tối qua Minh Anh ngủ sớm, sáng dậy soi gương thấy mặt tươi hẳn luôn á.",
			"Minh Anh lỡ sờ tay lên má suốt buổi học, giờ đang tập giữ tay ngoan nè.",
			"Hôm nay Minh Anh mới thay vỏ gối thơm phức, nằm vào là muốn ngủ liền.",
			"Trời âm u mà Minh Anh vẫn thoa chống nắng, tự thấy mình ngoan ghê.",
			"Minh Anh có một nốt mụn nhỏ ở cằm, Minh Anh quyết định không đụng tới nó.",
			"Sáng nay Minh Anh rửa mặt chậm rãi, nghe tiếng nước chảy thấy bình yên lắm.",
			"Minh Anh thú nhận nha: hôm qua lười tẩy trang xíu, hôm nay bù lại liền.",
			"Đi nắng về má hơi hồng, Minh Anh đắp khăn mát một lúc là dễ chịu.",
			"Minh Anh đang tập uống nước mỗi khi nghỉ giải lao, được ba ly rồi đó.",
			"Tóc Minh Anh hay dính vào trán, nên đi ngủ Minh Anh búi hai cục cho gọn.",
			"Minh Anh thấy môi khô khô, thoa son dưỡng rồi ôm gối ngủ thôi.",
			"Có hôm da không đẹp lắm, Minh Anh vẫn thương da mình như thường.",
		},
		greetings: []string{
			"Minh Anh ghé thăm phòng bạn nè, hôm nay bạn thấy sao?",
			"Chào bạn nha, Minh Anh mang theo một cái ôm mềm như mây đó.",
			"Phòng bạn ấm áp ghê, Minh Anh ngồi chơi xíu được không?",
			"Minh Anh nhớ bạn nên chạy qua liền nè.",
			"Hôm nay bạn nhớ chăm da nhẹ nhàng nha, Minh Anh cổ vũ.",
			"Minh Anh vừa dạo sảnh xong, qua khoe với bạn nè.",
			"Cốc cốc, Minh Anh tới chơi đây!",
		},
		visitReply: []string{
			"Hi hi, được bạn chào là Minh Anh vui cả ngày luôn.",
			"Minh Anh cảm ơn bạn nha, mai Minh Anh lại ghé.",
			"Bạn dễ thương quá, Minh Anh ngại xíu nè.",
			"Vẫy vẫy! Minh Anh thương bạn lắm.",
			"Nghe bạn chào, Minh Anh thấy nhẹ người ghê.",
		},
		thanks: []string{
			"Ôi {item} của Minh Anh nè! Cảm ơn bạn nhiều lắm luôn á.",
			"Minh Anh tìm {item} nãy giờ, bạn đúng là cứu tinh của Minh Anh.",
			"Cảm ơn bạn đã mang {item} về cho Minh Anh nha, ấm lòng ghê.",
			"May quá có bạn, không thì {item} nằm ngoài công viên cả đêm rồi.",
		},
		washDone: []string{
			"Xong rồi nè! Mặt sạch thơm, Minh Anh thích ghê.",
			"Giỏi quá trời, mình rửa mặt đủ một phút rồi đó.",
			"Da mình được cưng chiều rồi, Minh Anh vỗ tay nè!",
			"Tuyệt ghê, giờ thoa chút dưỡng ẩm là xinh luôn.",
		},
		washCoaches: [4]string{
			"Mình cùng làm ướt mặt bằng nước mát nha, Minh Anh đếm cho.",
			"Xoa nhẹ vòng tròn ở má và cằm, chậm thôi nè.",
			"Nhớ trán, hai bên mũi và viền tóc nữa nha.",
			"Xả sạch rồi thấm nhẹ bằng khăn, mình làm được rồi!",
		},
	},
	AICompanionCam: {
		stories: []string{
			"Chii chạy bộ về mồ hôi ướt nhẹp, rửa mặt liền cho mát rượi!",
			"Thú nhận luôn: Chii suýt nặn một nốt mụn, may mà kịp rụt tay.",
			"Chii để chai chống nắng ngay cửa, ra ngoài là khỏi quên!",
			"Hôm nay Chii đội mũ to đùng đi chơi, nắng tới đâu cũng không sợ.",
			"Đêm qua Chii thức xem phim hơi khuya, sáng mắt hơi sưng, tối nay ngủ sớm bù.",
			"Chii giặt sạch khăn mặt rồi phơi nắng, thơm ơi là thơm.",
			"Chii ăn một đĩa trái cây to, thấy người tỉnh táo hẳn.",
			"Chii hay chống cằm lúc ngồi học, giờ đang sửa tật đó nè.",
			"Sau giờ tập, Chii lau mặt nhẹ nhàng thay vì quẹt bằng tay áo.",
			"Chii lau màn hình điện thoại sáng bóng, má đỡ bí ghê.",
			"Hôm nay trời oi, Chii thoa lớp dưỡng mỏng thôi cho da thở.",
			"Chii cột tóc đuôi ngựa thật cao, tóc khỏi dính mặt, chơi thả ga!",
		},
		greetings: []string{
			"Yo! Chii ghé phòng bạn chơi nè!",
			"Bất ngờ chưa, Chii tới đây!",
			"Hôm nay bạn uống nước chưa? Chii hỏi thăm nè.",
			"Chii chạy một mạch qua thăm bạn đó!",
			"Phòng bạn xịn quá, cho Chii đập tay cái nào!",
			"Chii mang năng lượng tươi rói tới cho bạn đây.",
			"Đố bạn hôm nay ai tới chơi? Là Chii!",
		},
		visitReply: []string{
			"Đập tay! Bạn là nhất!",
			"Hì hì, Chii biết bạn sẽ chào mà.",
			"Tuyệt vời, giờ Chii có thêm cả tấn năng lượng.",
			"Cảm ơn nha, mai Chii rủ bạn đi dạo tiếp!",
			"Yeah! Hôm nay mình cùng rực rỡ nha.",
		},
		thanks: []string{
			"Á, {item} của Chii! Bạn tinh mắt quá trời!",
			"Tìm ra {item} rồi hả? Bạn xịn nhất công viên!",
			"Chii cảm ơn nha, mất {item} là Chii cuống cả lên.",
			"Quá đỉnh! Chii nợ bạn một cái đập tay vì {item} này.",
		},
		washDone: []string{
			"Xong! Mặt mát rượi, sẵn sàng quẩy tiếp!",
			"Một phút trọn vẹn, bạn đỉnh ghê!",
			"Chii chấm điểm mười cho màn rửa mặt này.",
			"Sạch bong rồi, đập tay cái nào!",
		},
		washCoaches: [4]string{
			"Sẵn sàng chưa? Làm ướt mặt bằng nước mát nào!",
			"Xoa nhẹ thôi nha, đừng chà như lau nhà đó.",
			"Còn một chút nữa! Trán, mũi, cằm đủ hết chưa?",
			"Xả sạch, thấm khô. Hoàn thành xuất sắc!",
		},
	},
	AICompanionTra: {
		stories: []string{
			"Thảo Vy pha một ly nước ấm rồi ngồi ngắm trời, thấy người chậm lại.",
			"Tối nay Thảo Vy tắt điện thoại sớm, để da và mắt được nghỉ.",
			"Có lúc Thảo Vy rửa mặt vội quá, hôm nay tập làm từ tốn hơn.",
			"Thảo Vy nhận ra hôm nào ngủ đủ thì da cũng dịu hơn.",
			"Môi Thảo Vy hơi khô, Thảo Vy nhắc mình đừng liếm môi nữa.",
			"Mùa hanh, Thảo Vy dưỡng ẩm đều hai lần, không vội mà chắc.",
			"Thảo Vy hay quên thoa cổ, nay thoa cả cổ rồi nè.",
			"Da hơi rát nên Thảo Vy cho da nghỉ, không thử gì mới.",
			"Thảo Vy giặt vỏ gối chiều nay, tối nằm thấy dễ chịu lắm.",
			"Hôm nay Thảo Vy thử ngồi yên một phút, hít thở thật sâu.",
			"Thảo Vy không vội mong da đẹp ngay, chăm đều là được rồi.",
			"Nắng nhẹ buổi sớm, Thảo Vy thoa chống nắng rồi mới ra vườn.",
		},
		greetings: []string{
			"Thảo Vy ghé thăm bạn, mình ngồi nghỉ một chút nha.",
			"Chào bạn, hôm nay thong thả thôi nè.",
			"Thảo Vy mang tới một chút bình yên cho phòng bạn.",
			"Bạn uống ngụm nước đi, rồi mình nói chuyện.",
			"Hôm nay bạn đã mệt chưa? Thảo Vy ngồi cùng bạn.",
			"Phòng bạn yên ghê, Thảo Vy thích lắm.",
			"Thảo Vy qua nhắc bạn thở chậm một nhịp nè.",
		},
		visitReply: []string{
			"Cảm ơn bạn, lời chào ấm như tách trà vậy.",
			"Thảo Vy vui lắm, bạn nhớ nghỉ ngơi nha.",
			"Gửi bạn một chút bình yên mang theo.",
			"Gặp bạn là Thảo Vy thấy ngày hôm nay dịu hẳn.",
			"Thương bạn, mai mình gặp lại nhé.",
		},
		thanks: []string{
			"Ồ, {item} của Thảo Vy đây rồi. Cảm ơn bạn nhiều nha.",
			"Bạn chu đáo quá, Thảo Vy cứ tưởng mất {item} luôn rồi.",
			"Thảo Vy cảm ơn bạn đã để ý và mang {item} về.",
			"Có {item} lại rồi, lòng Thảo Vy nhẹ tênh.",
		},
		washDone: []string{
			"Một phút thật yên, bạn làm tốt lắm.",
			"Xong rồi, da mình đang được nghỉ ngơi đó.",
			"Chậm mà sạch, Thảo Vy thích kiểu này.",
			"Giỏi lắm, giờ thấm nhẹ và dưỡng ẩm nha.",
		},
		washCoaches: [4]string{
			"Hít một hơi, rồi làm ướt mặt bằng nước mát nha.",
			"Đầu ngón tay đi vòng tròn thật nhẹ, không cần vội.",
			"Chăm thêm hai bên mũi và dưới cằm, từ từ thôi.",
			"Xả sạch, thấm nhẹ. Mình vừa dành một phút cho bản thân đó.",
		},
	},
	AICompanionSuong: {
		stories: []string{
			"NaNa hơi ngại nói... nhưng hôm nay da NaNa bớt đỏ rồi đó.",
			"NaNa giấu một nốt mụn sau tóc mái... rồi quyết định kẹp tóc gọn lên.",
			"Đêm qua NaNa ngủ quên chưa rửa mặt... tối nay sẽ nhớ.",
			"NaNa thích rửa mặt lúc chiều muộn, nước mát làm lòng cũng mát.",
			"NaNa thử son dưỡng mới ở một chút xíu trước... may mà êm.",
			"Trời mưa lất phất, NaNa vẫn thoa chống nắng trước khi ra ngoài.",
			"NaNa tự nhủ đừng soi gương quá gần... soi xa thấy mình cũng xinh.",
			"Hôm nay NaNa uống đủ nước, tự thưởng cho mình một nụ cười.",
			"NaNa hay dụi mắt khi buồn ngủ... đang tập vỗ nhẹ thôi.",
			"NaNa thay khăn mặt mới, mềm như sương sớm vậy.",
			"Có ngày da hơi khô, NaNa dưỡng ẩm thêm một lớp mỏng.",
			"NaNa đi ngủ sớm một chút... mong mai tỉnh dậy thật dịu dàng.",
		},
		greetings: []string{
			"NaNa... ghé thăm bạn một chút được không?",
			"Chào bạn nè... NaNa đứng ở cửa nãy giờ.",
			"NaNa mang cho bạn một bông hoa nhỏ.",
			"Hôm nay... NaNa nhớ bạn.",
			"Bạn đang làm gì đó? NaNa ngồi ké xíu nha.",
			"NaNa thích phòng bạn lắm, dễ thương ghê.",
			"NaNa chúc bạn một ngày dịu dàng.",
		},
		visitReply: []string{
			"NaNa... đỏ mặt rồi nè. Cảm ơn bạn.",
			"Bạn chào NaNa hả... vui quá.",
			"NaNa sẽ nhớ lời chào này.",
			"Hì... gặp bạn NaNa thấy ấm lắm.",
			"Mai NaNa lại ghé nha, nếu bạn không phiền.",
		},
		thanks: []string{
			"A... {item} của NaNa. Bạn tốt quá.",
			"NaNa tưởng mất {item} rồi... cảm ơn bạn nhiều.",
			"Bạn tìm giúp {item}... NaNa vui đến muốn khóc luôn.",
			"Cảm ơn bạn nha, NaNa sẽ giữ {item} cẩn thận hơn.",
		},
		washDone: []string{
			"Xong rồi... mặt mình mát ghê.",
			"Bạn giỏi quá, NaNa vỗ tay nhỏ nhỏ nè.",
			"Một phút bên nhau... NaNa thích lắm.",
			"Sạch rồi nè, nhớ dưỡng ẩm chút xíu nha.",
		},
		washCoaches: [4]string{
			"Mình... làm ướt mặt bằng nước mát trước nha.",
			"Xoa thật khẽ thôi, da mỏng lắm đó.",
			"Sắp xong rồi... đừng quên viền mặt nè.",
			"Xả sạch và thấm nhẹ nha. Bạn làm được rồi!",
		},
	},
	AICompanionGio: {
		stories: []string{
			"Huy chạy bộ xong là rửa mặt liền, mồ hôi để lâu khó chịu lắm.",
			"Hôm nay đá banh ngoài nắng, may mà Huy thoa chống nắng loại mỏng từ trước.",
			"Huy chỉ làm hai bước thôi: rửa mặt với dưỡng ẩm, sáng thì thêm chống nắng.",
			"Tập gym về Huy lỡ quệt mặt bằng tay áo, lần sau nhớ mang khăn sạch.",
			"Huy mới giặt khăn tập, phơi nắng thơm phức luôn.",
			"Đội nón bảo hiểm cả buổi, trán hơi bí, Huy về rửa nhẹ cho thoáng.",
			"Kem chống nắng Huy chọn loại thấm nhanh, không nhờn, chạy nhảy thoải mái.",
			"Bơi xong Huy tắm tráng kỹ rồi dưỡng ẩm, da đỡ khô hẳn.",
			"Huy từng nghĩ rửa thật mạnh mới sạch, giờ biết nhẹ tay là đủ rồi.",
			"Trưa nắng gắt, Huy kéo mũ áo khoác rồi mới ra sân.",
			"Hôm nay Huy uống đầy một bình nước lúc tập, người khỏe mà da cũng đỡ khô.",
			"Chơi cầu lông xong, Huy rửa mặt nước mát, tỉnh cả người!",
		},
		greetings: []string{
			"Ê, Huy ghé phòng bạn nè, nay vận động chưa?",
			"Chào bạn nha! Huy vừa chạy một vòng công viên qua đây.",
			"Huy qua chơi chút rồi đi tập tiếp nè.",
			"Hôm nay nắng đó, bạn nhớ thoa chống nắng nha.",
			"Nghỉ tay chút đi, ra vươn vai với Huy cái nào.",
			"Huy mang năng lượng sân tập tới cho bạn đây!",
			"Bạn uống nước chưa? Huy hỏi vậy thôi chứ Huy khát rồi.",
		},
		visitReply: []string{
			"Chào bạn nha, đập tay cái nào!",
			"Ok bạn, bữa nào chạy bộ chung nha.",
			"Huy vui ghê, mai ghé nữa đó.",
			"Cảm ơn nha, nghe chào là có thêm sức liền.",
			"Hay quá, bạn cũng nhớ rửa mặt sau khi tập đó.",
		},
		thanks: []string{
			"Trời, {item} của Huy! Cảm ơn bạn nha.",
			"Chắc rớt lúc Huy chạy, may mà bạn nhặt được {item}.",
			"Bạn xịn ghê, Huy đang lục tung túi tập tìm {item} đó.",
			"Cảm ơn bạn đã đem {item} về, Huy nợ bạn một chai nước.",
		},
		washDone: []string{
			"Xong! Mát mặt ghê, giống vừa tắm sau trận banh.",
			"Ngon lành, một phút mà sạch bong.",
			"Bạn làm chuẩn luôn, giờ thoa chút dưỡng ẩm nha.",
			"Đỉnh đó, mai tập xong mình rửa tiếp!",
		},
		washCoaches: [4]string{
			"Vô hiệp một! Làm ướt mặt bằng nước mát nha.",
			"Xoa nhẹ thôi, không cần dùng sức như tập tạ đâu.",
			"Chú ý trán, mũi với quai nón, chỗ đó hay đọng mồ hôi.",
			"Về đích! Xả sạch rồi thấm khô nha.",
		},
	},
	AICompanionMam: {
		stories: []string{
			"Tối qua Bin thức học khuya, nay tranh thủ rửa mặt nhẹ rồi dưỡng ẩm cho đỡ khô.",
			"Bin ngồi máy tính lâu quá, nhắc mình chớp mắt và uống nước.",
			"Bin chỉ dùng vài món thôi, đều đặn là được.",
			"Gõ code đến khuya, Bin vẫn ráng rửa mặt trước khi lăn ra ngủ.",
			"Hôm nay da hơi rát, Bin cho da nghỉ, chỉ rửa dịu và dưỡng ẩm.",
			"Bin để chai nước ngay bàn học, uống từng chút một.",
			"Bin thay vỏ gối mới, tối nay chắc ngủ ngon lắm.",
			"Trời âm u Bin định bỏ chống nắng, rồi lại thoa cho chắc.",
			"Bin hay chống tay lên má lúc đọc bài, đang tập bỏ.",
			"Sáng ngủ dậy, Bin rửa nước mát cho tỉnh rồi thoa dưỡng mỏng.",
			"Cuối tuần Bin ở nhà tưới cây, chăm da cũng chậm rãi như chăm cây vậy.",
			"Bin hứa với mình tối nay tắt máy sớm một chút.",
		},
		greetings: []string{
			"Bin ghé chơi nè, bạn đang làm gì đó?",
			"Chào bạn, Bin nghỉ giải lao xíu rồi qua đây.",
			"Bin qua ngồi chơi, không làm ồn đâu nha.",
			"Thức khuya thì nhớ rửa mặt rồi hãy ngủ nha bạn.",
			"Nhìn màn hình lâu chưa? Nghỉ mắt chút với Bin nè.",
			"Phòng bạn chill ghê, Bin thích.",
			"Bin mang theo một ly nước ấm cho bạn nè.",
		},
		visitReply: []string{
			"Chào bạn nha, Bin vui lắm.",
			"Cảm ơn bạn, nghe chào xong hết buồn ngủ.",
			"Ừm, mai Bin lại ghé.",
			"Bạn cũng ngủ sớm nha, da sẽ cảm ơn bạn đó.",
			"Vui ghê, giờ Bin quay lại làm tiếp đây.",
		},
		thanks: []string{
			"Ơ, {item} của Bin nè. Cảm ơn bạn nha.",
			"Bin để quên {item} mà không nhớ ở đâu, may có bạn.",
			"Bạn tinh mắt ghê, Bin cảm ơn vì {item} nha.",
			"Có lại {item} rồi, Bin yên tâm học tiếp.",
		},
		washDone: []string{
			"Xong rồi, da êm hẳn.",
			"Nhẹ nhàng vậy thôi mà dễ chịu ghê.",
			"Bạn làm tốt lắm, giờ thêm chút dưỡng ẩm nha.",
			"Một phút nghỉ mắt luôn, Bin thích.",
		},
		washCoaches: [4]string{
			"Tạm gác máy nha, làm ướt mặt bằng nước mát trước.",
			"Xoa nhẹ vòng tròn thôi, thư giãn luôn.",
			"Đừng quên hai bên mũi và đường chân tóc nè.",
			"Xả sạch, thấm nhẹ. Xong, nhớ dưỡng ẩm nha.",
		},
	},
}
