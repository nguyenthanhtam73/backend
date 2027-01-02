package ai

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log/slog"
	"math"
	"sort"
	"strings"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	_ "golang.org/x/image/webp"
)

const (
	onboardingPhotoPixelMaxPixels = 2_000_000

	onboardingPhotoOverexposedMedianL     = 205
	onboardingPhotoOverexposedBrightFrac  = 0.10
	onboardingPhotoOverexposedMinSkinFrac = 0.02

	onboardingPhotoBlockInnerMax    = 0.5
	onboardingPhotoBlockBoundaryMin = 1.0
	onboardingPhotoBlockRatioMin    = 3.0

	onboardingPhotoFaceBoxColorCastMin = 8.0

	PhotoLimitedReasonBeautyFilter     = "beauty_filter"
	PhotoLimitedReasonPixelOverexposed = "pixel_overexposed"
	PhotoLimitedReasonPixelColorCast   = "pixel_color_cast"
	PhotoLimitedReasonPixelBlocky      = "pixel_blocky"
)

// OnboardingPhotoPixelMetrics holds raw probes for onboarding photo-quality pixel gates.
type OnboardingPhotoPixelMetrics struct {
	MedianSkinL   float64
	BrightFrac    float64
	SkinFrac      float64
	MeanGR        float64
	MeanBR        float64
	FaceBoxMeanGR float64
	FaceBoxMeanBR float64
	BlockBoundary float64
	BlockInner    float64
}

// BlockRatio returns boundary/inner; zero when inner is zero.
func (m OnboardingPhotoPixelMetrics) BlockRatio() float64 {
	if m.BlockInner <= 0 {
		return 0
	}
	return m.BlockBoundary / m.BlockInner
}

// ComputeOnboardingPhotoPixelMetrics measures luminance and blockiness on a decoded image.
func ComputeOnboardingPhotoPixelMetrics(img image.Image) OnboardingPhotoPixelMetrics {
	img = downscaleOnboardingPhotoForPixelMetrics(img)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 2 || h < 2 {
		return OnboardingPhotoPixelMetrics{}
	}

	x0, x1 := w/5, (4*w)/5
	y0, y1 := h/5, (4*h)/5
	fx0, fx1 := int(0.3*float64(w)), int(0.7*float64(w))
	fy0, fy1 := int(0.3*float64(h)), int(0.7*float64(h))
	if fx1 <= fx0 || fy1 <= fy0 {
		fx0, fx1 = x0, x1
		fy0, fy1 = y0, y1
	}

	var centerL []float64
	var skinL []float64
	var sumGR, sumBR float64
	var faceSumGR, faceSumBR float64
	var centerN, faceN int

	gray := make([][]float64, h)
	for y := 0; y < h; y++ {
		gray[y] = make([]float64, w)
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			R := float64(r >> 8)
			G := float64(g >> 8)
			B := float64(bl >> 8)
			L := 0.299*R + 0.587*G + 0.114*B
			gray[y][x] = L
			if x >= x0 && x < x1 && y >= y0 && y < y1 {
				centerN++
				centerL = append(centerL, L)
				sumGR += G - R
				sumBR += B - R
				if isOnboardingSkinPixel(R, G, B, L) {
					skinL = append(skinL, L)
				}
			}
			if x >= fx0 && x < fx1 && y >= fy0 && y < fy1 {
				faceN++
				faceSumGR += G - R
				faceSumBR += B - R
			}
		}
	}

	metrics := OnboardingPhotoPixelMetrics{}
	if centerN > 0 {
		metrics.MeanGR = sumGR / float64(centerN)
		metrics.MeanBR = sumBR / float64(centerN)
		metrics.SkinFrac = float64(len(skinL)) / float64(centerN)
		var bright int
		for _, L := range centerL {
			if L >= 235 {
				bright++
			}
		}
		metrics.BrightFrac = float64(bright) / float64(centerN)
	}
	if faceN > 0 {
		metrics.FaceBoxMeanGR = faceSumGR / float64(faceN)
		metrics.FaceBoxMeanBR = faceSumBR / float64(faceN)
	}
	if len(skinL) > 0 {
		sort.Float64s(skinL)
		metrics.MedianSkinL = skinL[len(skinL)/2]
	}

	var innerSum, innerN, boundSum, boundN float64
	for y := 0; y < h; y++ {
		for x := 0; x < w-1; x++ {
			dx := math.Abs(gray[y][x+1] - gray[y][x])
			if x%8 == 7 {
				boundSum += dx
				boundN++
			} else {
				innerSum += dx
				innerN++
			}
		}
	}
	if innerN > 0 {
		metrics.BlockInner = innerSum / innerN
	}
	if boundN > 0 {
		metrics.BlockBoundary = boundSum / boundN
	}
	return metrics
}

func isOnboardingSkinPixel(R, G, B, L float64) bool {
	return R > G && G > B && (R-B) > 15 && L > 60
}

func downscaleOnboardingPhotoForPixelMetrics(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w*h <= onboardingPhotoPixelMaxPixels {
		return img
	}
	scale := math.Sqrt(float64(onboardingPhotoPixelMaxPixels) / float64(w*h))
	nw := int(math.Floor(float64(w) * scale))
	nh := int(math.Floor(float64(h) * scale))
	if nw < 2 {
		nw = 2
	}
	if nh < 2 {
		nh = 2
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		sy := b.Min.Y + y*h/nh
		for x := 0; x < nw; x++ {
			sx := b.Min.X + x*w/nw
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	return dst
}

func decodeOnboardingPhotoPixels(data []byte) (image.Image, bool) {
	if len(data) == 0 {
		return nil, false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	return img, true
}

func onboardingPhotoPixelGateTips(m OnboardingPhotoPixelMetrics, locale string) (reasons []string, tips []string) {
	if m.SkinFrac >= onboardingPhotoOverexposedMinSkinFrac &&
		m.MedianSkinL >= onboardingPhotoOverexposedMedianL &&
		m.BrightFrac >= onboardingPhotoOverexposedBrightFrac {
		reasons = append(reasons, PhotoLimitedReasonPixelOverexposed)
		tips = append(tips, onboardingPhotoGateTip(locale, "pixel_overexposed"))
	}
	if m.FaceBoxMeanGR > onboardingPhotoFaceBoxColorCastMin || m.FaceBoxMeanBR > onboardingPhotoFaceBoxColorCastMin {
		reasons = append(reasons, PhotoLimitedReasonPixelColorCast)
		tips = append(tips, onboardingPhotoGateTip(locale, "pixel_color_cast"))
	}
	inner := m.BlockInner
	boundary := m.BlockBoundary
	blocky := false
	if inner < onboardingPhotoBlockInnerMax && boundary > onboardingPhotoBlockBoundaryMin {
		blocky = true
	}
	if inner > 0 && boundary/inner >= onboardingPhotoBlockRatioMin {
		blocky = true
	}
	if blocky {
		reasons = append(reasons, PhotoLimitedReasonPixelBlocky)
		tips = append(tips, onboardingPhotoGateTip(locale, "pixel_blocky"))
	}
	return reasons, tips
}

func applyOnboardingPhotoPixelGate(out *dto.OnboardingSkinAnalyzeResponse, imageData []byte, locale string) {
	if out == nil || len(imageData) == 0 || !out.PhotoQuality.Sufficient {
		return
	}
	visionSufficient := out.PhotoQuality.Sufficient
	visionFilter, visionMakeup := visionFilterMakeupFromChecks(out.PhotoQuality.Checks)

	img, ok := decodeOnboardingPhotoPixels(imageData)
	if !ok {
		slog.Info("onboarding_photo_pixel_gate_decode_failed")
		return
	}
	metrics := ComputeOnboardingPhotoPixelMetrics(img)
	reasons, tips := onboardingPhotoPixelGateTips(metrics, locale)
	gateEnabled := config.OnboardingPixelGateEnabled()
	wouldBlock := len(tips) > 0
	blocked := wouldBlock && gateEnabled

	if blocked {
		for _, r := range reasons {
			switch r {
			case PhotoLimitedReasonPixelOverexposed:
				recordOnboardingPhotoGateBlock("pixel_overexposed")
			case PhotoLimitedReasonPixelColorCast:
				recordOnboardingPhotoGateBlock("pixel_color_cast")
			case PhotoLimitedReasonPixelBlocky:
				recordOnboardingPhotoGateBlock("pixel_blocky")
			}
		}
		out.PhotoQuality.Sufficient = false
		if out.PhotoQuality.LimitedReason == "" && len(reasons) > 0 {
			out.PhotoQuality.LimitedReason = reasons[0]
		}
		out.PhotoQuality.Tips = appendOnboardingPhotoGateTips(out.PhotoQuality.Tips, tips...)
		if out.Confidence > 0.4 {
			out.Confidence = 0.4
		}
	}

	slog.Info("onboarding_photo_pixel_gate",
		"median_skin_l", metrics.MedianSkinL,
		"bright_frac", metrics.BrightFrac,
		"skin_frac", metrics.SkinFrac,
		"face_gr", metrics.FaceBoxMeanGR,
		"face_br", metrics.FaceBoxMeanBR,
		"block_ratio", metrics.BlockRatio(),
		"block_inner", metrics.BlockInner,
		"blocked", blocked,
		"reasons", strings.Join(reasons, ","),
		"gate_enabled", gateEnabled,
		"vision_sufficient", visionSufficient,
		"vision_filter", visionFilter,
		"vision_makeup_filter", visionMakeup,
		"counts_since_boot", onboardingPhotoGateCountsSinceBoot(),
	)
}

func visionFilterMakeupFromChecks(checks *dto.OnboardingPhotoQualityChecks) (filter, makeup string) {
	if checks == nil {
		return "", ""
	}
	return strings.TrimSpace(checks.Filter), strings.TrimSpace(checks.MakeupFilter)
}

const maxOnboardingPhotoGateTips = 3

func appendOnboardingPhotoGateTips(dst []string, tips ...string) []string {
	for _, tip := range tips {
		tip = strings.TrimSpace(tip)
		if tip == "" {
			continue
		}
		dup := false
		for _, existing := range dst {
			if existing == tip {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		if len(dst) >= maxOnboardingPhotoGateTips {
			return dst
		}
		dst = append(dst, tip)
	}
	return dst
}
