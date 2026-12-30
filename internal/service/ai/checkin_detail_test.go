package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"golang.org/x/text/unicode/norm"
)

func TestNormalizeCheckInDetail_LenientAndDropsBadNotes(t *testing.T) {
	t.Parallel()
	vision := `{"visible_observations":["má: nốt nhỏ"],"zone_observations":[{"zone":"left_cheek","cue":"nốt nhỏ màu da nổi cao","severity":"mild"},{"zone":"chin","cue":"cằm hơi đỏ","severity":"moderate"}]}`
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{Index: 0, Kind: "closeup", Zone: "chin"}}, nil)

	// Wrong types never fail the surrounding parse.
	parsed, err := parseCoachStructuredOutput(`{"score":0.4,"zone_notes":"nope","skin_score_notes":["nope"],"summary_notes":"ok"}`, "test")
	if err != nil {
		t.Fatal(err)
	}
	notes, scores := NormalizeCheckInDetail(parsed.ZoneNotesRaw, parsed.SkinScoreNotesRaw, vision, photo, PhotoEvidenceOK, "vi", "")
	if scores != nil {
		t.Fatalf("bad score notes should drop, got %#v", scores)
	}
	// zone_notes was not an array, so the coach notes are empty and the ok photo
	// falls back to vision zones.
	if len(notes) != 2 {
		t.Fatalf("fallback notes %#v", notes)
	}
	for _, n := range notes {
		if !strings.Contains(n.Note, "Trông giống") {
			t.Fatalf("fallback must say trông giống: %q", n.Note)
		}
	}

	rawNotes := mustRawJSON(t, []any{
		map[string]any{"zone": "left_cheek", "note": "Má trông giống mụn ẩn.", "severity": "mild"},
		map[string]any{"zone": "forehead", "note": "Trán trông giống mụn ẩn."},
		map[string]any{"zone": "temple", "note": "Thái dương trông giống mụn ẩn."},
		map[string]any{"zone": "left_cheek", "note": "Má trông giống eczema và câu này phải bị bỏ cả đoạn, không được cắt còn lại.", "severity": "severe"},
		map[string]any{"zone": "chin", "note": "Cằm hơi đỏ vài nốt.", "severity": 3},
		map[string]any{"zone": "chin", "note": 12, "severity": "mild"},
		map[string]any{"zone": "left_cheek", "note": "Má của mày trông giống mụn ẩn, không phải chẩn đoán.", "severity": "nope"},
	})
	rawScores := mustRawJSON(t, map[string]any{
		"overall":   "Tổng thể hơi thấp vì má đỏ.",
		"hydration": "Má hơi bong vảy nên độ ẩm thấp.",
		"clarity":   4,
		"barrier":   "Độ ẩm thấp vì eczema nên câu này bỏ cả câu.",
		"extra":     "ignored",
	})
	notes, scores = NormalizeCheckInDetail(rawNotes, rawScores, vision, photo, PhotoEvidenceOK, "vi", "")
	if scores == nil || scores.Overall == "" || scores.Hydration == "" || scores.Clarity != "" || scores.Barrier != "" {
		t.Fatalf("score notes %#v", scores)
	}
	if strings.Contains(scores.Barrier, "eczema") || strings.Contains(scores.Hydration, "eczema") {
		t.Fatal("disease sentence must be dropped whole, not trimmed")
	}
	joined := joinNotes(notes)
	if strings.Contains(joined, "eczema") || strings.Contains(joined, "bỏ cả đoạn") {
		t.Fatalf("disease note was truncated instead of dropped: %s", joined)
	}
	if strings.Contains(joined, "forehead") || strings.Contains(joined, "Trán") || strings.Contains(joined, "Thái dương") {
		t.Fatalf("invented zone kept: %s", joined)
	}
	if strings.Contains(joined, "Cằm hơi đỏ") {
		t.Fatal("note without trông giống must be dropped whole")
	}
	foundCheek := false
	for _, n := range notes {
		if n.Zone == "left_cheek" && n.Note == "Má trông giống mụn ẩn." && n.Severity == "mild" {
			foundCheek = true
		}
		if n.Severity == "severe" || n.Severity == "nope" {
			t.Fatalf("bad severity kept on %#v", n)
		}
	}
	if !foundCheek {
		t.Fatalf("good cheek note missing: %#v", notes)
	}
}

func TestNormalizeCheckInDetail_CapsAtFiveWithoutCuttingText(t *testing.T) {
	t.Parallel()
	vision := `{"zone_observations":[{"zone":"left_cheek","cue":"a","severity":"mild"},{"zone":"right_cheek","cue":"b","severity":"mild"},{"zone":"chin","cue":"c","severity":"mild"},{"zone":"forehead","cue":"d","severity":"mild"},{"zone":"nose","cue":"e","severity":"mild"},{"zone":"jawline","cue":"f","severity":"mild"}]}`
	items := []any{}
	full := []string{
		"Má trái trông giống mụn ẩn và câu này dài nguyên vẹn.",
		"Má phải trông giống mụn ẩn và câu này dài nguyên vẹn.",
		"Cằm trông giống mụn ẩn và câu này dài nguyên vẹn.",
		"Trán trông giống mụn ẩn và câu này dài nguyên vẹn.",
		"Mũi trông giống mụn ẩn và câu này dài nguyên vẹn.",
		"Hàm trông giống mụn ẩn và câu này dài nguyên vẹn không được cắt cụt.",
	}
	zones := []string{"left_cheek", "right_cheek", "chin", "forehead", "nose", "jawline"}
	for i := range full {
		items = append(items, map[string]string{"zone": zones[i], "note": full[i], "severity": "mild"})
	}
	notes, _ := NormalizeCheckInDetail(mustRawJSON(t, items), nil, vision, nil, PhotoEvidenceOK, "vi", "")
	if len(notes) != 5 {
		t.Fatalf("len %d", len(notes))
	}
	if notes[4].Note != full[4] {
		t.Fatalf("fifth note was cut: %q", notes[4].Note)
	}
	if strings.Contains(joinNotes(notes), "không được cắt cụt") {
		t.Fatal("sixth note should be dropped whole")
	}
}

func TestNormalizeCheckInDetail_SkipHasNoZoneNotes(t *testing.T) {
	t.Parallel()
	vision := `{"zone_observations":[{"zone":"chin","cue":"nốt nhỏ","severity":"mild"}]}`
	raw := mustRawJSON(t, []map[string]string{{"zone": "chin", "note": "Cằm trông giống mụn ẩn.", "severity": "mild"}})
	notes, _ := NormalizeCheckInDetail(raw, nil, vision, nil, PhotoEvidenceSkip, "vi", "")
	if len(notes) != 0 {
		t.Fatalf("skip should clear zone notes, got %#v", notes)
	}
}

func TestApplyCheckInDetail_AndroidVoiceAndStoredVision(t *testing.T) {
	t.Parallel()
	vision := `{"visible_observations":["má của mày: nốt nhỏ"],"zone_observations":[{"zone":"left_cheek","cue":"nốt nhỏ màu da","severity":"mild"}]}`
	labels := map[string]any{"overall": 0.5, "hydration": 0.4}
	parsed := &CoachStructuredOutput{
		ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
			"zone": "right_cheek", "note": "Má phải của mày trông giống mụn ẩn.", "severity": "mild",
		}}),
		SkinScoreNotesRaw: mustRawJSON(t, map[string]string{
			"overall": "Tổng thể của mày hơi thấp.", "hydration": "Độ ẩm của mày thấp.",
			"clarity": "Màu khá đều.", "barrier": "Lớp bảo vệ ổn.",
		}),
	}
	ApplyCheckInDetail(labels, parsed, vision, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientAndroid, "vi")
	notes := labels["zone_notes"].([]dto.CoachZoneNote)
	if strings.Contains(notes[0].Note, "mày") || !strings.Contains(notes[0].Note, "bạn") {
		t.Fatalf("android note %q", notes[0].Note)
	}
	scores := labels["skin_score_notes"].(*dto.SkinCoachScoreNotes)
	if strings.Contains(scores.Overall, "mày") || !strings.Contains(scores.Overall, "bạn") {
		t.Fatalf("android score %q", scores.Overall)
	}
	if labels["overall"] != 0.5 || labels["hydration"] != 0.4 {
		t.Fatalf("numeric gauges changed: %#v", labels)
	}
	if _, ok := labels["visible_observations"].([]string); !ok {
		t.Fatal("visible_observations was dropped")
	}
	if _, ok := labels["vision_zone_observations"].([]visionZone); !ok {
		t.Fatalf("vision zones %#v", labels["vision_zone_observations"])
	}

	mirroredParsed := &CoachStructuredOutput{
		ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
			"zone": "left_cheek", "note": "Má trái của mày trông giống mụn ẩn.", "severity": "mild",
		}}),
		SkinScoreNotesRaw: parsed.SkinScoreNotesRaw,
	}
	web := map[string]any{}
	ApplyCheckInDetail(web, mirroredParsed, vision, mirroredFullFace(t), CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	webNotes := web["zone_notes"].([]dto.CoachZoneNote)
	if !strings.Contains(webNotes[0].Note, "mày") {
		t.Fatalf("web voice changed: %q", webNotes[0].Note)
	}
}

func TestApplyCheckInDetail_AndroidDropsStrayComma(t *testing.T) {
	t.Parallel()
	vision := `{"zone_observations":[{"zone":"left_cheek","cue":"nốt nhỏ màu da","severity":"mild"}]}`
	parsed := &CoachStructuredOutput{
		ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
			"zone": "right_cheek", "note": "Má phải của mày trông giống nốt nhỏ, đm.", "severity": "mild",
		}}),
		SkinScoreNotesRaw: mustRawJSON(t, map[string]string{
			"overall": "Tổng thể ổn.", "hydration": "Độ ẩm của mày, đm, thấp.",
			"clarity": "Màu đều.", "barrier": "Lớp bảo vệ ổn.",
		}),
	}
	labels := map[string]any{}
	ApplyCheckInDetail(labels, parsed, vision, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientAndroid, "vi")
	note := labels["zone_notes"].([]dto.CoachZoneNote)[0].Note
	if note != "Má phải của bạn trông giống nốt nhỏ." {
		t.Fatalf("zone note %q", note)
	}
	hydration := labels["skin_score_notes"].(*dto.SkinCoachScoreNotes).Hydration
	if hydration != "Độ ẩm của bạn, thấp." {
		t.Fatalf("score note %q", hydration)
	}
	questions := sanitizeQuestionList([]string{"Sờ vào, đm, thấy cứng?"})
	if len(questions) != 1 || questions[0] != "Sờ vào, thấy cứng?" {
		t.Fatalf("clarify question %#v", questions)
	}

	mirroredParsed := &CoachStructuredOutput{
		ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
			"zone": "left_cheek", "note": "Má trái của mày trông giống nốt nhỏ, đm.", "severity": "mild",
		}}),
		SkinScoreNotesRaw: parsed.SkinScoreNotesRaw,
	}
	web := map[string]any{}
	ApplyCheckInDetail(web, mirroredParsed, vision, mirroredFullFace(t), CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	webNote := web["zone_notes"].([]dto.CoachZoneNote)[0].Note
	if webNote != "Má trái của mày trông giống nốt nhỏ, đm." {
		t.Fatalf("web note %q", webNote)
	}
}

func TestCheckInDetailBlock_PhotoCheckInOnly(t *testing.T) {
	t.Parallel()
	if strings.Contains(CheckInDetailJSONFields, "tao") || strings.Contains(CheckInDetailJSONFields, "mày") {
		t.Fatal("detail schema must not pick a voice")
	}
	if !strings.Contains(CheckInDetailJSONFields, `"overall"`) || !strings.Contains(CheckInDetailJSONFields, "trông giống") {
		t.Fatal("detail schema missing overall or trông giống")
	}
	if !strings.Contains(CheckInDetailJSONFields, `Say "lớp bảo vệ da", never "hàng rào"`) {
		t.Fatal("barrier line must call the score lớp bảo vệ da and forbid hàng rào")
	}
	if strings.Contains(CoachOutputJSONSchemaBlock, `"zone_notes"`) || strings.Contains(coachOutputJSONSchemaBlockAndroid, `"zone_notes"`) {
		t.Fatal("shared coach schema must not carry the photo-only block")
	}
	msg := buildSkinCheckCoachUserMessage(&domain.SkinCheck{}, nil, "", `{"visible_observations":["má"]}`, "ok", "USER_INTERFACE_LOCALE: vi", CheckInCoachFacts{})
	if !strings.Contains(msg, `"zone_notes"`) || !strings.Contains(msg, `"skin_score_notes"`) {
		t.Fatal("photo check-in prompt missing detail keys")
	}
	_, daily := buildDailyFeedbackPromptForClient("Hôm nay da ổn", "beginner", "")
	if strings.Contains(daily, `"zone_notes"`) || strings.Contains(daily, `"skin_score_notes"`) {
		t.Fatal("daily feedback must not pay for check-in detail keys")
	}
	_, androidDaily := buildDailyFeedbackPromptForClient("Hôm nay da ổn", "beginner", domain.RefreshClientAndroid)
	if strings.Contains(androidDaily, `"zone_notes"`) {
		t.Fatal("android daily feedback picked up zone_notes")
	}
}

func TestNewCheckInFields_NeverContainHangRao(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"Má trông giống hàng rào da yếu.", "Má trông giống lớp bảo vệ da yếu."},
		{"Má trông giống hàng rào da da.", "Má trông giống lớp bảo vệ da."},
		{"hàng rào bảo vệ đang mỏng", "lớp bảo vệ da đang mỏng"},
		{"hàng rào bảo vệ da đang mỏng", "lớp bảo vệ da đang mỏng"},
		{"Hàng rào hơi yếu.", "Lớp bảo vệ da hơi yếu."},
		{"HÀNG RÀO DA yếu", "LỚP BẢO VỆ DA yếu"},
		{"lớp bảo vệ da ổn", "lớp bảo vệ da ổn"},
		{"Má của mày trông giống mụn ẩn.", "Má của mày trông giống mụn ẩn."},
	}
	for _, tc := range cases {
		got := rewriteBarrierWording(tc.in)
		if got != tc.want {
			t.Fatalf("rewrite %q => %q, want %q", tc.in, got, tc.want)
		}
		if strings.Contains(strings.ToLower(got), "hàng rào") {
			t.Fatalf("rewrite still says hàng rào: %q", got)
		}
	}
	if got := SanitizeAndroidVoiceText("Má hàng rào da yếu"); got != "Má hàng rào da yếu" {
		t.Fatalf("existing android sanitizer changed %q", got)
	}
	existing := &CoachStructuredOutput{SituationAnalysis: "Hàng rào da yếu, mày ơi."}
	SanitizeAndroidCoachOutput(existing)
	if !strings.Contains(existing.SituationAnalysis, "hàng rào") && !strings.Contains(existing.SituationAnalysis, "Hàng rào") {
		t.Fatalf("existing coach field was rewritten: %q", existing.SituationAnalysis)
	}

	vision := `{"zone_observations":[{"zone":"left_cheek","cue":"nốt nhỏ màu da","severity":"mild"}]}`
	parsed := &CoachStructuredOutput{
		ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
			"zone": "left_cheek", "note": "Má của mày trông giống hàng rào da yếu.", "severity": "mild",
		}}),
		SkinScoreNotesRaw: mustRawJSON(t, map[string]string{
			"overall":   "Tổng thể thấp vì hàng rào da.",
			"hydration": "Độ ẩm thấp vì hàng rào bảo vệ mỏng.",
			"clarity":   "Màu đều.",
			"barrier":   "HÀNG RÀO đang yếu.",
		}),
	}
	for _, client := range []string{domain.RefreshClientWeb, domain.RefreshClientAndroid} {
		labels := map[string]any{}
		ApplyCheckInDetail(labels, parsed, vision, mirroredFullFace(t), CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, client, "vi")
		notes := labels["zone_notes"].([]dto.CoachZoneNote)
		scores := labels["skin_score_notes"].(*dto.SkinCoachScoreNotes)
		blob := notes[0].Note + " " + scores.Overall + " " + scores.Hydration + " " + scores.Clarity + " " + scores.Barrier
		if qs, ok := labels["clarify_questions"].([]string); ok {
			blob += " " + strings.Join(qs, " ")
		}
		if strings.Contains(strings.ToLower(blob), "hàng rào") {
			t.Fatalf("%s still says hàng rào: %s", client, blob)
		}
		if strings.Contains(blob, "lớp bảo vệ da da") || strings.Contains(blob, "LỚP BẢO VỆ DA DA") {
			t.Fatalf("%s doubled da: %s", client, blob)
		}
		if client == domain.RefreshClientWeb && !strings.Contains(notes[0].Note, "mày") {
			t.Fatalf("web voice changed: %q", notes[0].Note)
		}
		if client == domain.RefreshClientAndroid && strings.Contains(notes[0].Note, "mày") {
			t.Fatalf("android voice missed: %q", notes[0].Note)
		}
	}
	questions := rewriteQuestionBarrier([]string{
		"Hàng rào da có yếu không?",
		"hàng rào bảo vệ da thế nào?",
		"Chụp sát vùng hàng rào.",
	})
	for _, q := range questions {
		if strings.Contains(strings.ToLower(q), "hàng rào") || strings.Contains(q, "da da") {
			t.Fatalf("question %q", q)
		}
	}
	if questions[0] != "Lớp bảo vệ da có yếu không?" || questions[1] != "lớp bảo vệ da thế nào?" || questions[2] != "Chụp sát vùng lớp bảo vệ da." {
		t.Fatalf("questions %#v", questions)
	}
}

func TestKeepScoreSentenceAndZoneNotes_RewriteHangRao(t *testing.T) {
	t.Parallel()
	if got := keepScoreSentence("Hàng rào da hơi yếu."); got != "Lớp bảo vệ da hơi yếu." {
		t.Fatalf("score sentence %q", got)
	}
	if got := keepScoreSentence("Hàng rào (da) hơi yếu."); got != "Lớp bảo vệ da hơi yếu." {
		t.Fatalf("parenthetical %q", got)
	}
	nfd := norm.NFD.String("Hàng rào da hơi yếu.")
	if nfd == "Hàng rào da hơi yếu." {
		t.Fatal("expected a decomposed string")
	}
	if got := keepScoreSentence(nfd); got != "Lớp bảo vệ da hơi yếu." || strings.Contains(norm.NFC.String(strings.ToLower(got)), "hàng rào") {
		t.Fatalf("nfd score sentence %q", got)
	}
	if got := keepScoreSentence("HÀNG RÀO hơi yếu."); got != "LỚP BẢO VỆ DA hơi yếu." {
		t.Fatalf("upper score sentence %q", got)
	}

	vision := `{"zone_observations":[{"zone":"FOREHEAD","cue":"nốt nhỏ","severity":"MILD"}]}`
	parsed := &CoachStructuredOutput{
		ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
			"zone": "FOREHEAD", "note": norm.NFD.String("Trán trông giống HÀNG RÀO DA."), "severity": "mild",
		}}),
		SkinScoreNotesRaw: mustRawJSON(t, map[string]string{
			"overall":   norm.NFD.String("Hàng rào da hơi yếu."),
			"hydration": "HÀNG RÀO BẢO VỆ mỏng.",
			"clarity":   "Màu đều.",
			"barrier":   "Hàng rào (da) đang yếu.",
		}),
	}
	for _, client := range []string{domain.RefreshClientWeb, domain.RefreshClientAndroid} {
		labels := map[string]any{}
		ApplyCheckInDetail(labels, parsed, vision, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, client, "vi")
		notes := labels["zone_notes"].([]dto.CoachZoneNote)
		scores := labels["skin_score_notes"].(*dto.SkinCoachScoreNotes)
		blob := notes[0].Note + "\n" + scores.Overall + "\n" + scores.Hydration + "\n" + scores.Clarity + "\n" + scores.Barrier
		if strings.Contains(norm.NFC.String(strings.ToLower(blob)), "hàng rào") {
			t.Fatalf("%s still says hàng rào: %s", client, blob)
		}
		if notes[0].Zone != "forehead" {
			t.Fatalf("zone %q", notes[0].Zone)
		}
	}
}

func TestNoteFilter_NFCAndWordBoundaryDisease(t *testing.T) {
	t.Parallel()
	vision := `{"zone_observations":[{"zone":"chin","cue":"nốt nhỏ","severity":"mild"}]}`
	nfdLooks := norm.NFD.String("Cằm trông giống nốt nhỏ màu da.")
	if nfdLooks == "Cằm trông giống nốt nhỏ màu da." {
		t.Fatal("expected decomposed looks-like")
	}
	parsed := &CoachStructuredOutput{
		ZoneNotesRaw: mustRawJSON(t, []map[string]string{
			{"zone": "chin", "note": nfdLooks, "severity": "mild"},
			{"zone": "chin", "note": norm.NFD.String("Cằm trông giống chàm."), "severity": "mild"},
			{"zone": "chin", "note": "Cằm trông giống đèn Trung thu.", "severity": "mild"},
		}),
		SkinScoreNotesRaw: mustRawJSON(t, map[string]string{
			"overall":   norm.NFD.String("Da yếu vì chàm."),
			"hydration": "Da yếu vì CHÀM.",
			"clarity":   "Da yếu vì ROSACEA.",
			"barrier":   "Da yếu vì cham.",
		}),
	}
	notes, scores := NormalizeCheckInDetail(parsed.ZoneNotesRaw, parsed.SkinScoreNotesRaw, vision, nil, PhotoEvidenceOK, "vi", "")
	joined := norm.NFC.String(joinNotes(notes))
	if !strings.Contains(joined, "nốt nhỏ") || strings.Contains(strings.ToLower(joined), "chàm") {
		t.Fatalf("zone notes %q", joined)
	}
	if !strings.Contains(joined, "Trung thu") {
		t.Fatalf("Trung thu was treated as ung thu: %q", joined)
	}
	if scores != nil {
		blob := scores.Overall + scores.Hydration + scores.Clarity + scores.Barrier
		if strings.TrimSpace(blob) != "" {
			t.Fatalf("disease score notes kept: %#v", scores)
		}
	}
	for _, bad := range []string{"viêm da", "nấm da", "lang ben", "mụn cóc", "viêm nang lông", "dày sừng", "u mềm lây", "ung thu"} {
		if !noteNamesDisease("Da có " + bad + " rõ.") {
			t.Fatalf("missed %q", bad)
		}
	}
	if noteNamesDisease("Trung thu vui.") {
		t.Fatal("ung thu matched inside Trung thu")
	}
}

func TestVisionZoneObservations_StoredJSONShape(t *testing.T) {
	t.Parallel()
	vision := `{"zone_observations":[{"zone":"FOREHEAD","cue":"nốt nhỏ màu da","severity":"MILD"},{"zone":"not_a_zone","cue":"bỏ","severity":"mild"}]}`
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, vision, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	raw, err := json.Marshal(labels["vision_zone_observations"])
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	if strings.Contains(got, `"Zone"`) || strings.Contains(got, `"Cue"`) || strings.Contains(got, `"Severity"`) || strings.Contains(got, "FOREHEAD") {
		t.Fatalf("stored shape %s", got)
	}
	if !strings.Contains(got, `"zone":"forehead"`) || !strings.Contains(got, `"cue":"nốt nhỏ màu da"`) || !strings.Contains(got, `"severity":"mild"`) {
		t.Fatalf("stored shape %s", got)
	}
	if strings.Contains(got, "not_a_zone") {
		t.Fatalf("unknown zone stored: %s", got)
	}
}

func TestSanitizeCheckInVisionJSON_KeepsZoneObservations(t *testing.T) {
	t.Parallel()
	raw := `{"photo_assessment":{"lighting":"ok","angle_clarity":"ok","limitations":""},` +
		`"visible_observations":["má: nhiều nốt màu da nổi cao, trông giống mụn thịt"],` +
		`"zone_observations":[{"zone":"left_cheek","cue":"má: trông giống mụn thịt","severity":"moderate"},{"zone":"chin","cue":"cằm hơi bóng","severity":"mild"}],` +
		`"texture_and_oil_cues":"bề mặt hơi gồ","redness_or_discoloration_cues":"không đỏ","uncertainty_note":""}`
	out, changed := SanitizeCheckInVisionJSON(raw, "vi")
	if !changed {
		t.Fatal("expected a rewrite")
	}
	for _, must := range []string{`"zone":"left_cheek"`, `"severity":"moderate"`, "cằm hơi bóng", `"zone":"chin"`, "bề mặt hơi gồ"} {
		if !strings.Contains(out, must) {
			t.Fatalf("sanitizing dropped %q from %s", must, out)
		}
	}
	if strings.Contains(out, "mụn thịt") {
		t.Fatalf("zone cue still says mụn thịt: %s", out)
	}
}

func TestSavedZone_MapsImageEdgeVisionToUserCheek(t *testing.T) {
	t.Parallel()
	vision := `{"zone_observations":[{"zone":"left_cheek","cue":"small red bump","severity":"mild"}]}`
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{Index: 0, Kind: dto.PhotoKindFullFace, Camera: "front"}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, &CoachStructuredOutput{}, vision, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	notes, _ := labels["zone_notes"].([]dto.CoachZoneNote)
	if len(notes) != 1 || notes[0].Zone != "right_cheek" || notes[0].Note != "Trông giống nốt đỏ nhỏ." {
		t.Fatalf(`image-edge left_cheek saved as %#v`, notes)
	}
	stored, _ := labels["vision_zone_observations"].([]visionZone)
	if len(stored) != 1 || stored[0].Zone != "right_cheek" {
		t.Fatalf("stored vision zone %#v", stored)
	}

	closeup := photoContextJSON(t, []dto.PhotoMetaImage{{Index: 0, Kind: dto.PhotoKindCloseup, Zone: "left_cheek"}}, nil)
	closeLabels := map[string]any{}
	ApplyCheckInDetail(closeLabels, &CoachStructuredOutput{}, vision, closeup, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	closeNotes, _ := closeLabels["zone_notes"].([]dto.CoachZoneNote)
	if len(closeNotes) != 1 || closeNotes[0].Zone != "left_cheek" || closeNotes[0].Note != "Trông giống nốt đỏ nhỏ." {
		t.Fatalf("user-picked close-up %#v", closeNotes)
	}

	parsed := &CoachStructuredOutput{ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
		"zone": "right_cheek", "note": "Má phải trông giống nốt đỏ nhỏ.", "severity": "mild",
	}})}
	keptLabels := map[string]any{}
	ApplyCheckInDetail(keptLabels, parsed, vision, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	kept, _ := keptLabels["zone_notes"].([]dto.CoachZoneNote)
	if len(kept) != 1 || kept[0].Zone != "right_cheek" || kept[0].Note != "Má phải trông giống nốt đỏ nhỏ." {
		t.Fatalf("coach zone note dropped %#v", kept)
	}

	android := &CoachStructuredOutput{ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
		"zone": "right_cheek", "note": "Má phải của bạn trông giống nốt đỏ nhỏ.", "severity": "mild",
	}})}
	androidLabels := map[string]any{}
	ApplyCheckInDetail(androidLabels, android, vision, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientAndroid, "vi")
	androidNotes, _ := androidLabels["zone_notes"].([]dto.CoachZoneNote)
	if len(androidNotes) != 1 || androidNotes[0].Zone != "right_cheek" || androidNotes[0].Note != "Má phải của bạn trông giống nốt đỏ nhỏ." {
		t.Fatalf("android zone changed %#v", androidNotes)
	}
}

func TestSavedZone_NoPhotoMetaSwapsToUserRight(t *testing.T) {
	t.Parallel()
	const text = "Má phải có một nốt đỏ nhỏ."
	vision := `{"zone_observations":[{"zone":"left_cheek","cue":"một nốt đỏ nhỏ","severity":"mild"}]}`
	parsed := &CoachStructuredOutput{ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
		"zone": "right_cheek", "note": text, "severity": "mild",
	}})}
	labels := map[string]any{}
	ApplyCheckInDetail(labels, parsed, vision, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	notes, _ := labels["zone_notes"].([]dto.CoachZoneNote)
	if len(notes) != 1 || notes[0].Zone != "right_cheek" {
		t.Fatalf("no photo_meta saved %#v; text %q", notes, text)
	}
	stored, _ := labels["vision_zone_observations"].([]visionZone)
	if len(stored) != 1 || stored[0].Zone != "right_cheek" {
		t.Fatalf("vision zone %#v", stored)
	}
}

func TestFallbackZoneNotes_KeepsUnaccentedVietnamese(t *testing.T) {
	t.Parallel()
	for _, note := range []string{
		"da hơi khô ở hai bên cằm",
		"vài nốt sau mũi",
		"vết thâm cho thấy mụn cũ",
		"mun tham kho nhe rat o mat mui da hai sau cho",
	} {
		if leftoverEnglish(note) {
			t.Fatalf("flagged English: %q", note)
		}
		vision := `{"zone_observations":[{"zone":"chin","cue":"` + note + `","severity":"mild"}]}`
		notes, _ := NormalizeCheckInDetail(nil, nil, vision, nil, PhotoEvidenceOK, "vi", "")
		want := "Trông giống " + note + "."
		if len(notes) != 1 || notes[0].Note != want {
			t.Fatalf("%q -> %#v", note, notes)
		}
	}
	blackhead := `{"zone_observations":[{"zone":"nose","cue":"vài blackhead ở mũi","severity":"mild"}]}`
	notes, _ := NormalizeCheckInDetail(nil, nil, blackhead, nil, PhotoEvidenceOK, "vi", "")
	if len(notes) != 1 || notes[0].Note != "Trông giống vài đầu đen ở mũi." || strings.Contains(notes[0].Note, "blackhead") {
		t.Fatalf("blackhead -> %#v", notes)
	}
}

func TestFallbackZoneNotes_GoodSkinSkipsPrefix(t *testing.T) {
	t.Parallel()
	vision := `{"zone_observations":[{"zone":"chin","cue":"da mịn màng, không thấy mụn","severity":"mild"}]}`
	notes, _ := NormalizeCheckInDetail(nil, nil, vision, nil, PhotoEvidenceOK, "vi", "")
	if len(notes) != 1 || notes[0].Note != "Da mịn màng, không thấy mụn." {
		t.Fatalf("good skin %#v", notes)
	}
	raw := mustRawJSON(t, []map[string]string{{
		"zone": "chin", "note": "Trông giống da mịn màng, không có dấu hiệu mụn.", "severity": "mild",
	}})
	kept, _ := NormalizeCheckInDetail(raw, nil, vision, nil, PhotoEvidenceOK, "vi", "")
	if len(kept) != 1 || kept[0].Note != "Da mịn màng, không có dấu hiệu mụn." {
		t.Fatalf("stripped prefix %#v", kept)
	}
	sign := `{"zone_observations":[{"zone":"chin","cue":"nốt đỏ nhỏ","severity":"mild"}]}`
	signed, _ := NormalizeCheckInDetail(nil, nil, sign, nil, PhotoEvidenceOK, "vi", "")
	if len(signed) != 1 || signed[0].Note != "Trông giống nốt đỏ nhỏ." {
		t.Fatalf("sign %#v", signed)
	}
	same := `{"zone_observations":[` +
		`{"zone":"chin","cue":"da mịn màng, không thấy mụn","severity":"mild"},` +
		`{"zone":"forehead","cue":"da mịn màng, không thấy mụn","severity":"mild"},` +
		`{"zone":"nose","cue":"da mịn màng, không thấy mụn","severity":"mild"},` +
		`{"zone":"left_cheek","cue":"da mịn màng, không thấy mụn","severity":"mild"}]}`
	many, _ := NormalizeCheckInDetail(nil, nil, same, nil, PhotoEvidenceOK, "vi", "")
	if len(many) != 4 {
		t.Fatalf("same good-skin note on 4 zones -> %#v", many)
	}
	for _, n := range many {
		if n.Note != "Da mịn màng, không thấy mụn." {
			t.Fatalf("zone %s note %q", n.Zone, n.Note)
		}
	}
	lower := mustRawJSON(t, []map[string]string{{
		"zone": "chin", "note": "má trông giống một nốt đỏ.", "severity": "mild",
	}})
	capped, _ := NormalizeCheckInDetail(lower, nil, vision, nil, PhotoEvidenceOK, "vi", "")
	if len(capped) != 1 || capped[0].Note != "Má trông giống một nốt đỏ." {
		t.Fatalf("capitalize %#v", capped)
	}
	quoted := mustRawJSON(t, []map[string]string{{
		"zone": "chin", "note": "«má trông giống một nốt đỏ.", "severity": "mild",
	}})
	quotedNotes, _ := NormalizeCheckInDetail(quoted, nil, vision, nil, PhotoEvidenceOK, "vi", "")
	if len(quotedNotes) != 1 || quotedNotes[0].Note != "«Má trông giống một nốt đỏ." {
		t.Fatalf("quoted %#v", quotedNotes)
	}
	rough := mustRawJSON(t, []map[string]string{{
		"zone": "chin", "note": "Trông giống da mịn màng, hơi sần.", "severity": "mild",
	}})
	roughNotes, _ := NormalizeCheckInDetail(rough, nil, vision, nil, PhotoEvidenceOK, "vi", "")
	if len(roughNotes) != 1 || roughNotes[0].Note != "Trông giống da mịn màng, hơi sần." {
		t.Fatalf("sần %#v", roughNotes)
	}
}

func TestFallbackZoneNotes_EnglishLocaleKeepsEnglish(t *testing.T) {
	t.Parallel()
	const want = "Looks like a small red bump."
	vision := `{"zone_observations":[{"zone":"chin","cue":"a small red bump","severity":"mild"}]}`
	notes, _ := NormalizeCheckInDetail(nil, nil, vision, nil, PhotoEvidenceOK, "en", "")
	if len(notes) != 1 || notes[0].Note != want {
		t.Fatalf("en fallback %#v", notes)
	}
	raw := mustRawJSON(t, []map[string]string{{
		"zone": "chin", "note": want, "severity": "mild",
	}})
	kept, _ := NormalizeCheckInDetail(raw, nil, vision, nil, PhotoEvidenceOK, "en", "")
	if len(kept) != 1 || kept[0].Note != want {
		t.Fatalf("en note %#v", kept)
	}
	oilyVision := `{"zone_observations":[{"zone":"chin","cue":"oily","severity":"mild"}]}`
	oily, _ := NormalizeCheckInDetail(nil, nil, oilyVision, nil, PhotoEvidenceOK, "en", "")
	if len(oily) != 1 || oily[0].Note != "Looks like oily." {
		t.Fatalf("en oily %#v", oily)
	}
	viOily := mustRawJSON(t, []map[string]string{{
		"zone": "chin", "note": "Trông giống oily.", "severity": "mild",
	}})
	dropped, _ := NormalizeCheckInDetail(viOily, nil, oilyVision, nil, PhotoEvidenceOK, "vi", "")
	if len(dropped) != 0 {
		t.Fatalf("Trông giống oily. kept %#v", dropped)
	}
	web := map[string]any{}
	ApplyCheckInDetail(web, &CoachStructuredOutput{ZoneNotesRaw: raw}, vision, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "en")
	if _, ok := web["zone_notes"]; !ok {
		t.Fatal("en web zone list was null")
	}
	android := map[string]any{}
	ApplyCheckInDetail(android, &CoachStructuredOutput{ZoneNotesRaw: raw}, vision, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientAndroid, "en")
	if _, ok := android["zone_notes"]; !ok {
		t.Fatal("en android zone list was null")
	}
}

func TestFallbackZoneNotes_EnglishIsDropped(t *testing.T) {
	t.Parallel()
	cues := []string{
		"Trông giống enlarged pores visible",
		"dry flaking near nasolabial folds",
		"oily sheen",
		"post-inflammatory hyperpigmentation spots",
	}
	for _, cue := range cues {
		vision := `{"zone_observations":[{"zone":"chin","cue":"` + cue + `","severity":"mild"}]}`
		notes, _ := NormalizeCheckInDetail(nil, nil, vision, nil, PhotoEvidenceOK, "vi", "")
		if len(notes) != 0 || strings.Contains(joinNotes(notes), "Trông giống một điểm trên ảnh") {
			t.Fatalf("%q -> %#v", cue, notes)
		}
	}
	for _, cue := range []string{
		"vài blackheads ở mũi",
		"da hơi greasy",
		"comedones on chin",
		"dark marks",
		"whiteheads",
		"irritated skin",
		"PIH",
		"oily",
		"pore",
		"pores",
		"tone",
		"tones",
		"tiny",
		"pale",
		"mole",
		"moles",
		"nose",
		"noses",
	} {
		vision := `{"zone_observations":[{"zone":"chin","cue":"` + cue + `","severity":"mild"}]}`
		notes, _ := NormalizeCheckInDetail(nil, nil, vision, nil, PhotoEvidenceOK, "vi", "")
		if len(notes) != 0 {
			t.Fatalf("%q leaked %#v", cue, notes)
		}
	}
	var zones strings.Builder
	zones.WriteString(`{"zone_observations":[`)
	for i, cue := range cues {
		if i > 0 {
			zones.WriteString(",")
		}
		zones.WriteString(`{"zone":"chin","cue":"` + cue + `","severity":"mild"}`)
	}
	zones.WriteString(`]}`)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, zones.String(), nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	if notes, ok := labels["zone_notes"]; ok {
		t.Fatalf("all English notes should leave an empty zone list, got %#v", notes)
	}
}

func mirroredFullFace(t *testing.T) json.RawMessage {
	t.Helper()
	mirrored := true
	return photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace, Mirrored: &mirrored,
	}}, nil)
}

func photoContextJSON(t *testing.T, images []dto.PhotoMetaImage, skin *dto.SkinContextInput) json.RawMessage {
	t.Helper()
	return mustRawJSON(t, dto.StoredPhotoContext{Images: images, SkinContext: skin})
}

func mustRawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func joinNotes(notes []dto.CoachZoneNote) string {
	parts := make([]string, 0, len(notes))
	for _, n := range notes {
		parts = append(parts, n.Zone+" "+n.Note)
	}
	return strings.Join(parts, " | ")
}
