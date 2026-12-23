package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	paymentuc "github.com/dadiary/backend/internal/usecase/payment"
	subscriptionuc "github.com/dadiary/backend/internal/usecase/subscription"
	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func sepayWebhookPaidBody(invoice, amount string) []byte {
	payload := map[string]any{
		"notification_type": "ORDER_PAID",
		"order": map[string]any{
			"order_invoice_number": invoice,
			"order_status":         "CAPTURED",
			"order_amount":         amount,
			"id":                   "ord-" + invoice,
		},
		"transaction": map[string]any{
			"transaction_id": "tx-" + invoice,
		},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return b
}

func newSePayWebhookTestApp(t *testing.T) (*fiber.App, *domain.User, *repository.GormUserRepository, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pay.db")
	dsn := dbPath + "?_txlock=immediate&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = sqlDB.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
		_ = sqlDB.Close()
		_ = os.Remove(dbPath + "-wal")
		_ = os.Remove(dbPath + "-shm")
	})
	if err := db.AutoMigrate(
		&domain.User{},
		&domain.PaymentOrder{},
		&domain.PlanChangeLog{},
		&domain.Subscription{},
	); err != nil {
		t.Fatal(err)
	}
	users := repository.NewUserRepository(db)
	orders := repository.NewPaymentOrderRepository(db)
	logs := repository.NewPlanChangeLogRepository(db)
	subsRepo := repository.NewSubscriptionRepository(db)
	cfg := &config.Config{
		SePay: config.SePayConfig{
			MerchantID:      "SP-TEST",
			SecretKey:       "spsk_test",
			Env:             "sandbox",
			CheckoutEnabled: false,
		},
		Subscription: config.SubscriptionConfig{TrialDays: 7, GraceDays: 3},
	}
	paySvc := paymentuc.NewService(db, cfg, orders, users, logs)
	subSvc := subscriptionuc.NewService(db, users, subsRepo, logs, 7, 3)
	paySvc.AttachSubscription(subSvc)

	u := &domain.User{
		Email:              "payer@test.com",
		Username:           "payer",
		PlanTier:           domain.PlanFree,
		SubscriptionStatus: domain.SubStatusNone,
		IsActive:           true,
	}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	invoice := "DD-NOOP-" + uuid.NewString()[:8]
	order := &domain.PaymentOrder{
		UserID:          u.ID,
		InvoiceNumber:   invoice,
		PlanTier:        domain.PlanPremium,
		BillingInterval: domain.BillingMonthly,
		AmountVND:       99000,
		Currency:        "VND",
		Status:          domain.PaymentPending,
		Provider:        domain.PaymentProviderSePay,
	}
	if err := orders.Create(context.Background(), order); err != nil {
		t.Fatal(err)
	}

	app := fiber.New()
	payH := NewPaymentSePayHandler(paySvc)
	app.Post("/api/v1/payment/sepay/webhook", payH.Webhook)
	return app, u, users, invoice
}

func postSePayWebhook(t *testing.T, app *fiber.App, body []byte, secret string) (*http.Response, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/payment/sepay/webhook", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("X-Secret-Key", secret)
	}
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	respBody, _ := io.ReadAll(resp.Body)
	return resp, respBody
}

func TestSePayWebhook_IgnoresDeliveriesAcks200(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	app, user, users, invoice := newSePayWebhookTestApp(t)
	body := sepayWebhookPaidBody(invoice, "99000")

	cases := []struct {
		name   string
		secret string
	}{
		{name: "no_secret_header", secret: ""},
		{name: "with_secret_header", secret: "spsk_test"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, respBody := postSePayWebhook(t, app, body, tc.secret)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status=%d body=%s", resp.StatusCode, respBody)
			}
			var ack map[string]any
			if err := json.Unmarshal(respBody, &ack); err != nil {
				t.Fatal(err)
			}
			if ack["success"] != true {
				t.Fatalf("ack=%v", ack)
			}

			got, err := users.GetByID(context.Background(), user.ID)
			if err != nil || got == nil {
				t.Fatalf("user: %v", err)
			}
			if got.PlanTier != domain.PlanFree {
				t.Fatalf("plan upgraded tier=%s", got.PlanTier)
			}
			if got.PlanExpiresAt != nil {
				t.Fatalf("unexpected plan_expires_at=%v", got.PlanExpiresAt)
			}
		})
	}

	logText := logs.String()
	if strings.Contains(logText, "signature_invalid") {
		t.Fatalf("unexpected signature_invalid in logs: %s", logText)
	}
	if strings.Contains(logText, "sepay webhook rejected") {
		t.Fatalf("unexpected rejection log: %s", logText)
	}
	if strings.Contains(logText, `"level":"ERROR"`) && strings.Contains(logText, "sepay") {
		t.Fatalf("unexpected sepay ERROR log: %s", logText)
	}
}

func TestSePayWebhook_NilHandlerStillAcks200(t *testing.T) {
	app := fiber.New()
	var payH *PaymentSePayHandler
	app.Post("/api/v1/payment/sepay/webhook", payH.Webhook)

	resp, body := postSePayWebhook(t, app, []byte(`{}`), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}
	var ack map[string]any
	if err := json.Unmarshal(body, &ack); err != nil {
		t.Fatal(err)
	}
	if ack["success"] != true {
		t.Fatalf("ack=%v", ack)
	}
}