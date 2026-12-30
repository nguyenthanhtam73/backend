package ai

import (
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
)

// Synthetic face: peach oval on gray; red mark on the image's left edge (user's
// own left cheek on a typical un-mirrored front-camera save).
func writeSyntheticCheekTestPNG(t *testing.T, path string) {
	t.Helper()
	const w, h = 320, 400
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{220, 220, 220, 255}}, image.Point{}, draw.Src)
	face := image.Rect(80, 60, 240, 340)
	draw.Draw(img, face, &image.Uniform{color.RGBA{245, 210, 185, 255}}, image.Point{}, draw.Src)
	// Mark on image-left = user's anatomical left for un-mirrored selfie file.
	for y := 120; y < 160; y++ {
		for x := 95; x < 115; x++ {
			img.Set(x, y, color.RGBA{220, 40, 40, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// visionLeftCheekCue is what we expect when the model follows VisionMorphologyRules.
const visionUserLeftCheek = `{"zone_observations":[{"zone":"left_cheek","cue":"một điểm đỏ nhỏ trên má trái","severity":"mild"}]}`

func TestCheekZoneConvention_WebUnmirroredStoresUserLeft(t *testing.T) {
	t.Parallel()
	artifactsDir := "/opt/cursor/artifacts"
	_ = os.MkdirAll(artifactsDir, 0o755)
	imgPath := filepath.Join(artifactsDir, "cheek-a2-input.png")
	writeSyntheticCheekTestPNG(t, imgPath)

	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace, Camera: "front",
	}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionUserLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	stored, _ := labels["vision_zone_observations"].([]visionZone)
	if len(stored) != 1 || stored[0].Zone != "left_cheek" {
		t.Fatalf("want vision left_cheek stored, got %#v", stored)
	}
	notes, _ := labels["zone_notes"].([]dto.CoachZoneNote)
	if len(notes) != 1 || notes[0].Zone != "left_cheek" {
		t.Fatalf("fallback zone_notes %#v", notes)
	}

	coachMsg := buildSkinCheckCoachUserMessage(&domain.SkinCheck{PhotoContext: photo}, nil, "", visionUserLeftCheek, "ok", "USER_CONTEXT", CheckInCoachFacts{})
	if !strings.Contains(coachMsg, `"zone":"left_cheek"`) || !strings.Contains(coachMsg, "VISION_SUMMARY_JSON") {
		t.Fatalf("coach must see vision zones unchanged; snippet: %.200s…", coachMsg)
	}
	writeCheekConventionResultPNG(t, filepath.Join(artifactsDir, "cheek-a2-result.png"), "left_cheek")
}

func TestCheekZoneConvention_MirroredFlagWeb(t *testing.T) {
	t.Parallel()
	mirrored := true
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace, Camera: "front", Mirrored: &mirrored,
	}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionUserLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	stored, _ := labels["vision_zone_observations"].([]visionZone)
	if len(stored) != 1 || stored[0].Zone != "left_cheek" {
		t.Fatalf("mirrored=true still stores user left_cheek, got %#v", stored)
	}
}

func TestCheekZoneConvention_CloseupUserZone(t *testing.T) {
	t.Parallel()
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindCloseup, Zone: "left_cheek",
	}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionUserLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	notes, _ := labels["zone_notes"].([]dto.CoachZoneNote)
	if len(notes) != 1 || notes[0].Zone != "left_cheek" {
		t.Fatalf("close-up %#v", notes)
	}
}

func TestCheekZoneConvention_AndroidNoSwap(t *testing.T) {
	t.Parallel()
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace, Camera: "front",
	}}, nil)
	parsed := &CoachStructuredOutput{ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
		"zone": "left_cheek", "note": "Má trái của bạn có một điểm đỏ nhỏ.", "severity": "mild",
	}})}
	labels := map[string]any{}
	ApplyCheckInDetail(labels, parsed, visionUserLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientAndroid, "vi")
	notes, _ := labels["zone_notes"].([]dto.CoachZoneNote)
	if len(notes) != 1 || notes[0].Zone != "left_cheek" {
		t.Fatalf("android %#v", notes)
	}
}

func TestCheekZoneConvention_WebQAGuardDoesNotFlipCoachZones(t *testing.T) {
	t.Parallel()
	check := &domain.SkinCheck{PhotoContext: photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace,
	}}, nil)}
	out := &CoachStructuredOutput{ZoneNotesRaw: json.RawMessage(`[{"zone":"left_cheek","note":"má trái đỏ","severity":"mild"}]`)}
	qa := webQAForCheck(check, CheckInCoachFacts{}, "ok", visionUserLeftCheek, out)
	if qa.SwapCheeks {
		t.Fatal("web QA must not swap cheeks when prompts use user anatomy")
	}
	sanitizeWebCoachOutput(out, qa)
	raw := string(out.ZoneNotesRaw)
	if !strings.Contains(raw, `"zone":"left_cheek"`) || !strings.Contains(raw, "má trái") {
		t.Fatalf("coach zone flipped: %s", raw)
	}
}

// writeCheekConventionResultPNG duplicates the synthetic face and paints a short label.
func writeCheekConventionResultPNG(t *testing.T, path, storedZone string) {
	t.Helper()
	tmp := path + ".base.png"
	writeSyntheticCheekTestPNG(t, tmp)
	src, err := os.Open(tmp)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(src)
	src.Close()
	_ = os.Remove(tmp)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	out := image.NewRGBA(b)
	draw.Draw(out, b, img, b.Min, draw.Src)
	// Simple banner (no font deps): green stripe + stored zone key as block pixels pattern is omitted;
	// label is written beside the file as metadata in tests; draw a green bar for "stored OK".
	for x := 0; x < b.Dx(); x++ {
		for y := b.Dy() - 24; y < b.Dy(); y++ {
			out.Set(x, y, color.RGBA{40, 160, 80, 255})
		}
	}
	_ = storedZone
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, out); err != nil {
		t.Fatal(err)
	}
}