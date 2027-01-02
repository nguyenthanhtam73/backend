package ai

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func encodeTestPNG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func TestOnboardingPhotoPixelMetrics_SkinGradientPassesGates(t *testing.T) {
	t.Parallel()
	const size = 200
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			jitter := float64((x+y)%7) * 2
			R := uint8(170 + jitter)
			G := uint8(130 + jitter*0.6)
			B := uint8(105 + jitter*0.3)
			img.Set(x, y, color.RGBA{R, G, B, 255})
		}
	}
	m := ComputeOnboardingPhotoPixelMetrics(img)
	_, tips := onboardingPhotoPixelGateTips(m, "vi")
	if len(tips) != 0 {
		t.Fatalf("expected pass, metrics=%+v tips=%v", m, tips)
	}
}

func TestOnboardingPhotoPixelGate_Overexposed(t *testing.T) {
	t.Parallel()
	const size = 240
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			j := float64((x*3 + y*5) % 11)
			img.Set(x, y, color.RGBA{
				R: uint8(245 + j*0.5),
				G: uint8(240 + j*0.4),
				B: uint8(230 + j*0.2),
				A: 255,
			})
		}
	}
	out := &dto.OnboardingSkinAnalyzeResponse{}
	raw := onboardingVisionRawJSON(
		`{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		"good", "")
	mapped := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	*out = mapped
	applyOnboardingPhotoPixelGate(out, encodeTestPNG(img), "vi")
	if out.PhotoQuality.Sufficient {
		t.Fatalf("want insufficient")
	}
	if len(out.PhotoQuality.Tips) == 0 || out.PhotoQuality.Tips[0] != onboardingPhotoGateTip("vi", "pixel_overexposed") {
		t.Fatalf("tips=%v", out.PhotoQuality.Tips)
	}
}

func TestOnboardingPhotoPixelGate_ColorCastGreen(t *testing.T) {
	t.Parallel()
	const size = 200
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.Set(x, y, color.RGBA{80, 160, 70, 255})
		}
	}
	reasons, tips := onboardingPhotoPixelGateTips(ComputeOnboardingPhotoPixelMetrics(img), "en")
	if len(tips) == 0 {
		t.Fatal("expected color cast")
	}
	if tips[0] != onboardingPhotoGateTip("en", "pixel_color_cast") {
		t.Fatalf("tips=%v reasons=%v", tips, reasons)
	}
}

func TestOnboardingPhotoPixelGate_Blocky(t *testing.T) {
	t.Parallel()
	const size = 64
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			block := (x / 8) + (y / 8)
			v := uint8(120 + (block%3)*40)
			img.Set(x, y, color.RGBA{v + 40, v + 10, v, 255})
		}
	}
	_, tips := onboardingPhotoPixelGateTips(ComputeOnboardingPhotoPixelMetrics(img), "vi")
	found := false
	for _, tip := range tips {
		if tip == onboardingPhotoGateTip("vi", "pixel_blocky") {
			found = true
		}
	}
	if !found {
		m := ComputeOnboardingPhotoPixelMetrics(img)
		t.Fatalf("want blocky tip metrics=%+v tips=%v", m, tips)
	}
}

func TestOnboardingPhotoPixelGate_DecodeFailureSkipped(t *testing.T) {
	t.Parallel()
	out := &dto.OnboardingSkinAnalyzeResponse{Summary: "x"}
	out.PhotoQuality.Sufficient = true
	applyOnboardingPhotoPixelGate(out, []byte("not-an-image"), "vi")
	if !out.PhotoQuality.Sufficient {
		t.Fatal("decode failure must not block")
	}
}

func TestEvaluateOnboardingPhotoAssessmentGate_FilterMakeupTips(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRawJSON(
		`{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"light","makeup_filter":"light_or_unsure"}`,
		"good", "")
	out := mapAndScrubOnboarding(raw, "vi")
	if out.PhotoQuality.Sufficient {
		t.Fatal("want insufficient")
	}
	if len(out.PhotoQuality.Tips) != 2 {
		t.Fatalf("want two tips got %v", out.PhotoQuality.Tips)
	}
	want := []string{
		onboardingPhotoGateTip("vi", "filter_beauty"),
		onboardingPhotoGateTip("vi", "makeup_retake"),
	}
	for i, w := range want {
		if out.PhotoQuality.Tips[i] != w {
			t.Fatalf("tip[%d]=%q want %q all=%v", i, out.PhotoQuality.Tips[i], w, out.PhotoQuality.Tips)
		}
	}
}

func TestEvaluateOnboardingPhotoAssessmentGate_FilterNoneMakeupNone(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRawJSON(
		`{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		"good", "")
	out := mapAndScrubOnboarding(raw, "en")
	if !out.PhotoQuality.Sufficient {
		t.Fatalf("want sufficient reason=%q tips=%v", out.PhotoQuality.LimitedReason, out.PhotoQuality.Tips)
	}
}

func TestOnboardingPhotoPixelGate_SkipsWhenAlreadyInsufficient(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRawJSON(
		`{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"overexposed","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		"good", "")
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if out.PhotoQuality.Sufficient {
		t.Fatal("want vision insufficient")
	}
	wantReason := out.PhotoQuality.LimitedReason
	wantTips := append([]string(nil), out.PhotoQuality.Tips...)

	const size = 240
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			j := float64((x*3 + y*5) % 11)
			img.Set(x, y, color.RGBA{R: uint8(245 + j*0.5), G: uint8(240 + j*0.4), B: uint8(230 + j*0.2), A: 255})
		}
	}
	applyOnboardingPhotoPixelGate(&out, encodeTestPNG(img), "vi")
	if out.PhotoQuality.LimitedReason != wantReason {
		t.Fatalf("reason=%q want %q", out.PhotoQuality.LimitedReason, wantReason)
	}
	if len(out.PhotoQuality.Tips) != len(wantTips) {
		t.Fatalf("tips=%v want %v", out.PhotoQuality.Tips, wantTips)
	}
	for i := range wantTips {
		if out.PhotoQuality.Tips[i] != wantTips[i] {
			t.Fatalf("tip[%d]=%q want %q", i, out.PhotoQuality.Tips[i], wantTips[i])
		}
	}
}

func TestOnboardingPhotoPixelGate_ENTips(t *testing.T) {
	t.Parallel()
	if got := onboardingPhotoGateTip("en", "filter_beauty"); got != "Turn off beauty filters and retake." {
		t.Fatalf("%q", got)
	}
	if got := onboardingPhotoGateTip("en", "makeup_retake"); got != "Remove makeup and retake so your skin shows clearly." {
		t.Fatalf("%q", got)
	}
}

// Ensure pixel gate leaves JSON-marshalable response (smoke).
func TestOnboardingPhotoPixelGate_ResponseJSON(t *testing.T) {
	t.Parallel()
	out := mapAndScrubOnboarding(onboardingVisionRawJSON(
		`{"face_count":1,"face_frontal_full":"yes","occlusion":"none","lighting":"ok","sharpness":"ok","compression":"ok","filter":"none","makeup_filter":"none"}`,
		"good", ""), "vi")
	if _, err := json.Marshal(out); err != nil {
		t.Fatal(err)
	}
}
