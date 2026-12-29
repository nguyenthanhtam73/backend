package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"log/slog"
	"math"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/platform/imgprep"
	"github.com/dadiary/backend/internal/service/ai"
	compatibilityuc "github.com/dadiary/backend/internal/usecase/compatibility"
	trafficuc "github.com/dadiary/backend/internal/usecase/traffic"
	"github.com/dadiary/backend/pkg/response"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

const (
	compatibilityMaxTextRunes   = 120
	compatibilityMaxImageBytes  = 2 * 1024 * 1024
	compatibilityMaxBodyBytes   = 8 * 1024 * 1024 // two 2 MB images as base64, plus fields
	compatibilityMaxImagePixels = 40_000_000

	compatibilityRefusal = "Công cụ chỉ kiểm tra 2 sản phẩm mỹ phẩm hoặc chăm sóc da."
)

// CompatibilityHandler serves /tools/check-compatibility.
type CompatibilityHandler struct {
	svc     *compatibilityuc.Service
	cfg     *config.Config
	traffic *trafficuc.Service // optional
}

// AttachTraffic counts answered AI checks in the daily traffic counters.
func (h *CompatibilityHandler) AttachTraffic(traffic *trafficuc.Service) {
	h.traffic = traffic
}

// NewCompatibilityHandler constructs the handler.
func NewCompatibilityHandler(svc *compatibilityuc.Service, cfg *config.Config) *CompatibilityHandler {
	return &CompatibilityHandler{svc: svc, cfg: cfg}
}

// inputError is a 400 for the request body.
type inputError struct{ code, message string }

func (e *inputError) Error() string { return e.message }

// Quota handles GET /tools/check-compatibility/quota.
func (h *CompatibilityHandler) Quota(c *fiber.Ctx) error {
	caller, ok := h.caller(c)
	if !ok {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "missing user")
	}
	quota, err := h.svc.Quota(c.UserContext(), caller)
	if err != nil {
		slog.Error("compatibility: quota failed", "error", err)
		return response.Error(c, fiber.StatusInternalServerError, "compatibility_error", "Chưa tải được lượt kiểm tra. Bạn thử lại nhé.")
	}
	return response.JSON(c, fiber.StatusOK, quota)
}

// Check handles POST /tools/check-compatibility.
func (h *CompatibilityHandler) Check(c *fiber.Ctx) error {
	caller, ok := h.caller(c)
	if !ok {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "missing user")
	}
	if h.cfg == nil || !h.cfg.HasOpenAIKey() {
		return response.Error(c, fiber.StatusServiceUnavailable, "openai_not_configured", "Tính năng kiểm tra đang tạm ngưng. Bạn thử lại sau nhé.")
	}
	in, err := parseCompatibilityInput(c)
	if err != nil {
		var bad *inputError
		if errors.As(err, &bad) {
			return response.Error(c, fiber.StatusBadRequest, bad.code, bad.message)
		}
		return err
	}

	res, err := h.svc.Check(c.UserContext(), caller, in)
	switch {
	case errors.Is(err, compatibilityuc.ErrQuotaExceeded):
		return compatibilityTooMany(c, "QUOTA_EXCEEDED", compatibilityQuotaMessage(res.Quota), res.Quota.NextAvailableAt, res.Quota)
	case errors.Is(err, compatibilityuc.ErrIPRateLimited):
		next := compatibilityuc.FormatTime(res.RetryAt)
		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(max(int(math.Ceil(time.Until(res.RetryAt).Seconds())), 1)))
		return compatibilityTooMany(c, "IP_RATE_LIMITED",
			"Mạng của bạn vừa gửi quá nhiều lượt kiểm tra. Bạn đợi một lúc rồi thử lại nhé.", &next, res.Quota)
	case errors.Is(err, compatibilityuc.ErrAnalysis):
		slog.Warn("compatibility: model failed", "error", err)
		return response.Error(c, fiber.StatusBadGateway, "AI_UNAVAILABLE", "Chưa kiểm tra được lúc này. Bạn thử lại nhé, lượt của bạn chưa bị trừ.")
	case err != nil:
		slog.Error("compatibility: check failed", "error", err)
		return response.Error(c, fiber.StatusInternalServerError, "compatibility_error", "Chưa kiểm tra được lúc này. Bạn thử lại nhé.")
	}
	// Admin and test accounts are left out of traffic reporting.
	if !caller.IsAdmin && !strings.HasSuffix(strings.ToLower(middleware.UserEmailFromLocals(c)), "@example.com") {
		h.traffic.RecordAIToolUse(c.UserContext(), caller.UserID, res.Analysis.DetectedActives)
	}

	if !res.Analysis.IsValidCosmetics {
		return response.JSON(c, fiber.StatusOK, dto.CompatibilityRefusedResponse{
			Message: compatibilityRefusal,
			Quota:   res.Quota,
		})
	}
	return response.JSON(c, fiber.StatusOK, dto.CompatibilityCheckResponse{
		CompatibilityAnalysis: res.Analysis,
		Quota:                 res.Quota,
	})
}

func (h *CompatibilityHandler) caller(c *fiber.Ctx) (compatibilityuc.Caller, bool) {
	uid := middleware.UserIDFromLocals(c)
	if uid == uuid.Nil {
		return compatibilityuc.Caller{}, false
	}
	return compatibilityuc.Caller{
		UserID:   uid,
		IsAdmin:  h.cfg != nil && h.cfg.IsAdminEmail(middleware.UserEmailFromLocals(c)),
		ClientIP: middleware.ClientIP(c),
	}, true
}

// compatibilityTooMany writes the usual error envelope and repeats code and
// message at the top level next to the quota.
func compatibilityTooMany(c *fiber.Ctx, code, message string, nextAvailableAt *string, quota dto.CompatibilityQuota) error {
	return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
		"success":           false,
		"error":             fiber.Map{"code": code, "message": message},
		"code":              code,
		"message":           message,
		"next_available_at": nextAvailableAt,
		"quota":             quota,
	})
}

func compatibilityQuotaMessage(q dto.CompatibilityQuota) string {
	period := "trong tuần này"
	if q.Tier == "admin" {
		period = "trong 24 giờ qua"
	}
	return "Bạn đã dùng hết lượt kiểm tra AI " + period + ". Bạn có thể dùng tab «Chọn theo hoạt chất» miễn phí không giới hạn."
}

func parseCompatibilityInput(c *fiber.Ctx) (ai.CompatibilityInput, error) {
	var in ai.CompatibilityInput
	if len(c.Body()) > compatibilityMaxBodyBytes {
		return in, &inputError{"image_too_large", "Mỗi ảnh tối đa 2 MB."}
	}
	contentType := strings.ToLower(c.Get(fiber.HeaderContentType))
	var texts [2]string
	var images [2][]byte

	switch {
	case strings.HasPrefix(contentType, fiber.MIMEMultipartForm):
		form, err := c.MultipartForm()
		if err != nil {
			return in, &inputError{"invalid_multipart", "Dữ liệu gửi lên chưa đúng. Bạn thử lại nhé."}
		}
		defer func() { _ = form.RemoveAll() }()
		for i, field := range []string{"item1", "item2"} {
			if v := form.Value[field+"_text"]; len(v) > 0 {
				texts[i] = v[0]
			}
			data, err := readCompatibilityFile(form.File[field+"_image"])
			if err != nil {
				return in, err
			}
			images[i] = data
		}
	case strings.HasPrefix(contentType, fiber.MIMEApplicationJSON):
		var body dto.CompatibilityCheckRequest
		if err := json.Unmarshal(c.Body(), &body); err != nil {
			return in, &inputError{"invalid_json", "Dữ liệu gửi lên chưa đúng. Bạn thử lại nhé."}
		}
		texts = [2]string{body.Item1Text, body.Item2Text}
		for i, raw := range []string{body.Item1Image, body.Item2Image} {
			data, err := decodeCompatibilityDataURL(raw)
			if err != nil {
				return in, err
			}
			images[i] = data
		}
	default:
		return in, &inputError{"invalid_content_type", "Dữ liệu gửi lên chưa đúng. Bạn thử lại nhé."}
	}

	var items [2]ai.CompatibilityItem
	for i := range items {
		text := strings.TrimSpace(texts[i])
		if utf8.RuneCountInString(text) > compatibilityMaxTextRunes {
			return in, &inputError{"text_too_long", "Tên sản phẩm tối đa 120 ký tự."}
		}
		items[i].Text = ai.SanitizeCompatibilityText(text)
		if images[i] != nil {
			prepared, err := prepareCompatibilityImage(images[i])
			if err != nil {
				return in, err
			}
			items[i].Image = prepared
		}
		if items[i].Text == "" && items[i].Image == nil {
			return in, &inputError{"missing_item", "Bạn nhập tên hoặc chụp nhãn cho cả 2 sản phẩm nhé."}
		}
	}
	return ai.CompatibilityInput{Item1: items[0], Item2: items[1]}, nil
}

var errCompatibilityImageSize = &inputError{"image_too_large", "Mỗi ảnh tối đa 2 MB."}
var errCompatibilityImage = &inputError{"invalid_image", "Chỉ nhận ảnh JPEG, PNG hoặc WebP rõ nét."}

// readCompatibilityFile returns nil bytes when the field was not sent.
func readCompatibilityFile(files []*multipart.FileHeader) ([]byte, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if len(files) > 1 {
		return nil, &inputError{"too_many_images", "Mỗi sản phẩm chỉ gửi 1 ảnh."}
	}
	if files[0].Size > compatibilityMaxImageBytes {
		return nil, errCompatibilityImageSize
	}
	data, err := readAllFromMultipartHeader(files[0])
	if err != nil || len(data) == 0 {
		return nil, errCompatibilityImage
	}
	return data, nil
}

// decodeCompatibilityDataURL accepts only base64 data URLs, never remote URLs.
func decodeCompatibilityDataURL(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	header, encoded, found := strings.Cut(raw, ",")
	if !found || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(header, ";base64") {
		return nil, errCompatibilityImage
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return nil, errCompatibilityImage
	}
	return data, nil
}

// prepareCompatibilityImage checks the real file type and size, then downsizes
// for the vision API. It runs before any quota is reserved.
func prepareCompatibilityImage(data []byte) ([]byte, error) {
	if len(data) > compatibilityMaxImageBytes {
		return nil, errCompatibilityImageSize
	}
	switch http.DetectContentType(data) {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, errCompatibilityImage
	}
	// A small file can declare a huge canvas; check before decoding pixels.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || int64(cfg.Width)*int64(cfg.Height) > compatibilityMaxImagePixels {
		return nil, errCompatibilityImage
	}
	prepared, err := imgprep.LimitForVisionAPI(data)
	if err != nil {
		return nil, errCompatibilityImage
	}
	return prepared, nil
}
