package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	wardrobeuc "github.com/dadiary/backend/internal/usecase/wardrobe"
	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type wardrobeFixture struct {
	t      *testing.T
	app    *fiber.App
	db     *gorm.DB
	userID uuid.UUID
}

func newWardrobeFixture(t *testing.T) *wardrobeFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:wardrobe_http_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.SkincareProduct{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	user := &domain.User{Email: "shelf@dadiary.test", Username: "shelf_user", IsActive: true}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("user: %v", err)
	}
	h := NewWardrobeHandler(wardrobeuc.NewService(repository.NewSkincareProductRepository(db), nil, nil), nil)
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals(middleware.LocalsUserID, user.ID)
		return c.Next()
	})
	app.Get("/wardrobe", h.List)
	app.Post("/wardrobe/products", h.CreateProduct)
	app.Patch("/wardrobe/products/:id", h.UpdateProduct)
	return &wardrobeFixture{t: t, app: app, db: db, userID: user.ID}
}

func (f *wardrobeFixture) do(method, path, body string) (int, []byte) {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := f.app.Test(req, -1)
	if err != nil {
		f.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatalf("read body: %v", err)
	}
	return res.StatusCode, raw
}

func (f *wardrobeFixture) save(method, path, body string, wantStatus int) dto.WardrobeProductResponse {
	f.t.Helper()
	status, raw := f.do(method, path, body)
	if status != wantStatus {
		f.t.Fatalf("%s %s %s: status %d, body %s", method, path, body, status, raw)
	}
	var env struct {
		Data dto.WardrobeProductResponse `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		f.t.Fatalf("decode %s: %v", raw, err)
	}
	return env.Data
}

func (f *wardrobeFixture) create(body string) dto.WardrobeProductResponse {
	f.t.Helper()
	return f.save(http.MethodPost, "/wardrobe/products", body, http.StatusCreated)
}

func (f *wardrobeFixture) patch(id, body string) dto.WardrobeProductResponse {
	f.t.Helper()
	return f.save(http.MethodPatch, "/wardrobe/products/"+id, body, http.StatusOK)
}

func (f *wardrobeFixture) listed(id string) (dto.WardrobeProductResponse, map[string]any) {
	f.t.Helper()
	status, raw := f.do(http.MethodGet, "/wardrobe", "")
	if status != http.StatusOK {
		f.t.Fatalf("list: status %d, body %s", status, raw)
	}
	var typed struct {
		Data dto.WardrobeListResponse `json:"data"`
	}
	var loose struct {
		Data struct {
			Products []map[string]any `json:"products"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &typed); err != nil {
		f.t.Fatalf("decode %s: %v", raw, err)
	}
	if err := json.Unmarshal(raw, &loose); err != nil {
		f.t.Fatalf("decode %s: %v", raw, err)
	}
	for i, p := range typed.Data.Products {
		if p.ID == id {
			return p, loose.Data.Products[i]
		}
	}
	f.t.Fatalf("product %s not listed: %s", id, raw)
	return dto.WardrobeProductResponse{}, nil
}

type wardrobeShelf struct {
	openedAt, expiresAt, usageTime, usageTip string
	pao                                      int // 0 = absent
}

func assertShelf(t *testing.T, got dto.WardrobeProductResponse, want wardrobeShelf) {
	t.Helper()
	pao := 0
	if got.PAOMonths != nil {
		pao = *got.PAOMonths
	}
	have := wardrobeShelf{
		openedAt:  got.OpenedAt,
		expiresAt: got.ExpiresAt,
		usageTime: got.UsageTime,
		usageTip:  got.UsageTip,
		pao:       pao,
	}
	if have != want {
		t.Fatalf("shelf fields: got %+v, want %+v", have, want)
	}
}

var wardrobeShelfKeys = []string{"pao_months", "expires_at", "usage_time", "usage_tip"}

const wardrobeFullBody = `{"name":"Serum B5","opened_at":"2026-09-01","pao_months":6,` +
	`"expires_at":"2027-03-31","usage_time":"both","usage_tip":"2 giọt sau toner"}`

var wardrobeFullShelf = wardrobeShelf{
	openedAt:  "2026-09-01",
	pao:       6,
	expiresAt: "2027-03-31",
	usageTime: "both",
	usageTip:  "2 giọt sau toner",
}

func TestWardrobeShelfFields_CreateUpdateAndList(t *testing.T) {
	f := newWardrobeFixture(t)
	cases := []struct {
		pao       string
		usageTime string
		want      wardrobeShelf
	}{
		{"3", "morning", wardrobeShelf{pao: 3, usageTime: "morning"}},
		{"6", "evening", wardrobeShelf{pao: 6, usageTime: "evening"}},
		{"12", "both", wardrobeShelf{pao: 12, usageTime: "both"}},
		{"24", "morning", wardrobeShelf{pao: 24, usageTime: "morning"}},
		{"1", "both", wardrobeShelf{pao: 1, usageTime: "both"}},
		{"60", "both", wardrobeShelf{pao: 60, usageTime: "both"}},
	}
	for _, tc := range cases {
		want := tc.want
		want.openedAt = "2026-09-01"
		want.expiresAt = "2027-03-31"
		want.usageTip = "Chấm mỏng"

		created := f.create(`{"name":"Kem","opened_at":"2026-09-01","pao_months":` + tc.pao +
			`,"expires_at":" 2027-03-31 ","usage_time":"` + tc.usageTime + `","usage_tip":"  Chấm mỏng  "}`)
		assertShelf(t, created, want)
		listed, _ := f.listed(created.ID)
		assertShelf(t, listed, want)

		bare := f.create(`{"name":"Toner"}`)
		updated := f.patch(bare.ID, `{"name":"Toner","opened_at":"2026-09-01","pao_months":`+tc.pao+
			`,"expires_at":"2027-03-31","usage_time":"`+tc.usageTime+`","usage_tip":"Chấm mỏng"}`)
		assertShelf(t, updated, want)
		listed, _ = f.listed(bare.ID)
		assertShelf(t, listed, want)
	}
}

func TestWardrobeShelfFields_PatchClears(t *testing.T) {
	f := newWardrobeFixture(t)
	cases := []struct {
		body  string
		clear func(*wardrobeShelf)
	}{
		{`"pao_months":0`, func(s *wardrobeShelf) { s.pao = 0 }},
		{`"expires_at":""`, func(s *wardrobeShelf) { s.expiresAt = "" }},
		{`"usage_time":""`, func(s *wardrobeShelf) { s.usageTime = "" }},
		{`"usage_tip":"   "`, func(s *wardrobeShelf) { s.usageTip = "" }},
	}
	for _, tc := range cases {
		created := f.create(wardrobeFullBody)
		want := wardrobeFullShelf
		tc.clear(&want)
		assertShelf(t, f.patch(created.ID, `{"name":"Serum B5","opened_at":"2026-09-01",`+tc.body+`}`), want)
		listed, _ := f.listed(created.ID)
		assertShelf(t, listed, want)
	}

	created := f.create(wardrobeFullBody)
	f.patch(created.ID, `{"name":"Serum B5","pao_months":0,"expires_at":"","usage_time":"","usage_tip":""}`)
	listed, keys := f.listed(created.ID)
	assertShelf(t, listed, wardrobeShelf{})
	for _, k := range wardrobeShelfKeys {
		if _, ok := keys[k]; ok {
			t.Fatalf("cleared %s is still in the response: %v", k, keys)
		}
	}
}

func TestWardrobeShelfFields_PatchKeepsUnsentAndNull(t *testing.T) {
	f := newWardrobeFixture(t)
	created := f.create(wardrobeFullBody)

	// An older client sends only the fields it knows about.
	want := wardrobeFullShelf
	want.openedAt = "2026-09-02"
	assertShelf(t, f.patch(created.ID, `{"name":"Serum B5 mới","opened_at":"2026-09-02"}`), want)
	listed, _ := f.listed(created.ID)
	assertShelf(t, listed, want)

	nulls := `{"name":"Serum B5","opened_at":"2026-09-02","pao_months":null,` +
		`"expires_at":null,"usage_time":null,"usage_tip":null}`
	assertShelf(t, f.patch(created.ID, nulls), want)

	// opened_at keeps its original rule: leaving it out clears it.
	want.openedAt = ""
	assertShelf(t, f.patch(created.ID, `{"name":"Serum B5"}`), want)
}

func TestWardrobeShelfFields_InvalidValuesReturn400(t *testing.T) {
	f := newWardrobeFixture(t)
	created := f.create(wardrobeFullBody)

	cases := []struct{ field, code string }{
		{`"pao_months":-1`, "invalid_input"},
		{`"pao_months":61`, "invalid_input"},
		{`"pao_months":"6"`, "invalid_json"},
		{`"pao_months":6.5`, "invalid_json"},
		{`"expires_at":"31/03/2027"`, "invalid_input"},
		{`"expires_at":"2027-02-30"`, "invalid_input"},
		{`"expires_at":"2027-03-31T00:00:00Z"`, "invalid_input"},
		{`"usage_time":"noon"`, "invalid_input"},
		{`"usage_time":"Morning"`, "invalid_input"},
	}
	for _, tc := range cases {
		body := `{"name":"Đổi tên",` + tc.field + `}`
		for _, req := range []struct{ method, path string }{
			{http.MethodPost, "/wardrobe/products"},
			{http.MethodPatch, "/wardrobe/products/" + created.ID},
		} {
			status, raw := f.do(req.method, req.path, body)
			var env struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(raw, &env); err != nil {
				t.Fatalf("decode %s: %v", raw, err)
			}
			if status != http.StatusBadRequest || env.Error.Code != tc.code {
				t.Fatalf("%s %s: status %d, body %s", req.method, tc.field, status, raw)
			}
		}
	}

	var n int64
	if err := f.db.Model(&domain.SkincareProduct{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("rejected creates stored rows: %d", n)
	}
	listed, _ := f.listed(created.ID)
	if listed.Name != "Serum B5" {
		t.Fatalf("rejected patch changed the name: %q", listed.Name)
	}
	assertShelf(t, listed, wardrobeFullShelf)
}

func TestWardrobeShelfFields_UsageTipIsCutByRunes(t *testing.T) {
	f := newWardrobeFixture(t)
	long := strings.Repeat("ữ", domain.MaxUsageTipRunes+20)
	want := strings.Repeat("ữ", domain.MaxUsageTipRunes)

	created := f.create(`{"name":"Kem","usage_tip":"` + long + `"}`)
	if created.UsageTip != want {
		t.Fatalf("create tip: %d runes", len([]rune(created.UsageTip)))
	}
	if got := f.patch(created.ID, `{"name":"Kem","usage_tip":"`+long+`"}`); got.UsageTip != want {
		t.Fatalf("patch tip: %d runes", len([]rune(got.UsageTip)))
	}
}

func TestWardrobeShelfFields_ClientsThatOmitThem(t *testing.T) {
	f := newWardrobeFixture(t)

	created := f.create(`{"name":"Sữa rửa mặt","brand":"CeraVe","category":"cleanser","notes":"dịu","opened_at":"2026-09-01"}`)
	zero := f.create(`{"name":"Toner","pao_months":0,"expires_at":"","usage_time":"","usage_tip":""}`)

	// A row written before the columns existed has NULL in all four.
	legacyID := uuid.New()
	if err := f.db.Exec(
		`INSERT INTO skincare_products (id, user_id, name, created_at, updated_at)
		 VALUES (?, ?, 'Kem cũ', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		legacyID, f.userID,
	).Error; err != nil {
		t.Fatalf("legacy row: %v", err)
	}

	for _, id := range []string{created.ID, zero.ID, legacyID.String()} {
		_, keys := f.listed(id)
		for _, k := range wardrobeShelfKeys {
			if _, ok := keys[k]; ok {
				t.Fatalf("unset %s must be omitted: %v", k, keys)
			}
		}
	}

	got := f.patch(legacyID.String(), `{"name":"Kem cũ","opened_at":"2026-09-03"}`)
	assertShelf(t, got, wardrobeShelf{openedAt: "2026-09-03"})
}
