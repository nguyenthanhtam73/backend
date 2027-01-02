package ai

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"sort"
	"strings"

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
	onboardingPhotoBlockRatioMin    = 2.0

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
	BlockBoundary float64
	BlockInner    float64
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
	if x1 <= x0 || y1 <= y0 {
		return OnboardingPhotoPixelMetrics{}
	}

	var centerL []float64
	var skinL []float64
	var sumGR, sumBR float64
	var centerN int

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
	if m.MeanGR > 0 || m.MeanBR > 0 {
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
	img, ok := decodeOnboardingPhotoPixels(imageData)
	if !ok {
		return
	}
	metrics := ComputeOnboardingPhotoPixelMetrics(img)
	reasons, tips := onboardingPhotoPixelGateTips(metrics, locale)
	if len(tips) == 0 {
		return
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
