package resendhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/email"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupResendHook(t *testing.T, secret string) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:resendhook_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.EmailSendReceipt{}, &domain.EmailEngagementEvent{}); err != nil {
		t.Fatal(err)
	}
	users := repository.NewUserRepository(db)
	svc := NewService(secret, repository.NewEmailEngagementRepository(db), repository.NewEmailSendReceiptRepository(db), users)
	svc.SetClock(func() time.Time { return time.Unix(1700000000, 0) })
	return svc, db
}

func signTestResendBody(t *testing.T, id, ts string, body []byte) string {
	t.Helper()
	key, err := base64.StdEncoding.DecodeString("ERERERERERERERERERERERERERERERER")
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + ts + "."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestResendHook_HardBounceSuppressesUser(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	users := repository.NewUserRepository(db)
	u := &domain.User{Email: "bounce@test.com", Username: "bounce", IsActive: true}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&domain.EmailSendReceipt{
		UserID: u.ID, Kind: "d1", ResendEmailID: "re_b1", CreatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"email.bounced","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_b1","to":"bounce@test.com","bounce":{"type":"Permanent"}}}`)
	sig := signTestResendBody(t, "msg_b1", "1700000000", body)
	out, err := svc.Handle(ctx, "msg_b1", "1700000000", sig, body)
	if err != nil || !out.Stored {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	loaded, err := users.GetByID(context.Background(), u.ID)
	if err != nil || loaded == nil || loaded.EmailReminderSuppressedAt == nil {
		t.Fatalf("expected suppression loaded=%+v err=%v", loaded, err)
	}
	if loaded.EmailReminderHash != email.AddressHash(u.Email) {
		t.Fatalf("hash=%q want %q", loaded.EmailReminderHash, email.AddressHash(u.Email))
	}
}

func TestResendHook_UndeterminedBounceDoesNotSuppress(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	u := &domain.User{Email: "unk@test.com", Username: "unk", IsActive: true}
	if err := db.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"email.bounced","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_u1","to":"unk@test.com","bounce":{"type":"Undetermined"}}}`)
	sig := signTestResendBody(t, "msg_u1", "1700000000", body)
	out, err := svc.Handle(ctx, "msg_u1", "1700000000", sig, body)
	if err != nil || !out.Ignored {
		t.Fatalf("non-suppressing bounce ignored: out=%+v err=%v", out, err)
	}
	var loaded domain.User
	if err := db.First(&loaded, "id = ?", u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if loaded.EmailReminderSuppressedAt != nil {
		t.Fatal("undetermined bounce must not suppress")
	}
}

func TestResendHook_BounceViaReceiptEmailIDSuppressesUser(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	users := repository.NewUserRepository(db)
	u := &domain.User{Email: "receipt-only@example.com", Username: "rcpt", IsActive: true}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&domain.EmailSendReceipt{
		UserID: u.ID, Kind: "wb_d1", ResendEmailID: "re_rcpt_99", CreatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"email.bounced","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_rcpt_99","bounce":{"type":"Permanent"}}}`)
	sig := signTestResendBody(t, "msg_rcpt", "1700000000", body)
	out, err := svc.Handle(ctx, "msg_rcpt", "1700000000", sig, body)
	if err != nil || !out.Stored {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	loaded, err := users.GetByID(context.Background(), u.ID)
	if err != nil || loaded == nil || loaded.EmailReminderSuppressedAt == nil {
		t.Fatalf("receipt user should be suppressed loaded=%+v err=%v", loaded, err)
	}
}

func TestResendHook_SoftBounceDoesNotSuppress(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	u := &domain.User{Email: "soft@test.com", Username: "soft", IsActive: true}
	if err := db.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"email.bounced","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_s1","to":"soft@test.com","bounce":{"type":"Temporary"}}}`)
	sig := signTestResendBody(t, "msg_s1", "1700000000", body)
	out, err := svc.Handle(ctx, "msg_s1", "1700000000", sig, body)
	if err != nil || !out.Ignored {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	var loaded domain.User
	if err := db.First(&loaded, "id = ?", u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if loaded.EmailReminderSuppressedAt != nil {
		t.Fatal("soft bounce must not suppress")
	}
}

func TestResendHook_ComplaintSuppressesUser(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	users := repository.NewUserRepository(db)
	u := &domain.User{Email: "spam@test.com", Username: "spam", IsActive: true}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&domain.EmailSendReceipt{
		UserID: u.ID, Kind: "d1", ResendEmailID: "re_c1", CreatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"email.complained","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_c1","to":"spam@test.com"}}`)
	sig := signTestResendBody(t, "msg_c1", "1700000000", body)
	out, err := svc.Handle(ctx, "msg_c1", "1700000000", sig, body)
	if err != nil || !out.Stored {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	loaded, err := users.GetByID(context.Background(), u.ID)
	if err != nil || loaded == nil || loaded.EmailReminderSuppressedAt == nil {
		t.Fatalf("complaint should suppress loaded=%+v err=%v", loaded, err)
	}
	if loaded.EmailReminderHash != email.AddressHash(u.Email) {
		t.Fatal("complaint must set address hash")
	}
}

func TestResendHook_BounceToAsJSONArray(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	users := repository.NewUserRepository(db)
	u := &domain.User{Email: "arr@test.com", Username: "arr", IsActive: true}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"email.bounced","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_arr","to":["arr@test.com"],"bounce":{"type":"Permanent"}}}`)
	sig := signTestResendBody(t, "msg_arr", "1700000000", body)
	out, err := svc.Handle(ctx, "msg_arr", "1700000000", sig, body)
	if err != nil || !out.Stored {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	loaded, _ := users.GetByID(ctx, u.ID)
	if loaded == nil || loaded.EmailReminderSuppressedAt == nil {
		t.Fatal("array to should suppress")
	}
	_ = db
}

func TestResendHook_BounceRecipientCaseInsensitive(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	users := repository.NewUserRepository(db)
	u := &domain.User{Email: "mixed@test.com", Username: "mix", IsActive: true}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"email.bounced","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_mix","to":"Mixed@Test.com","bounce":{"type":"Permanent"}}}`)
	sig := signTestResendBody(t, "msg_mix", "1700000000", body)
	out, err := svc.Handle(ctx, "msg_mix", "1700000000", sig, body)
	if err != nil || !out.Stored {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	loaded, _ := users.GetByID(ctx, u.ID)
	if loaded == nil || loaded.EmailReminderSuppressedAt == nil {
		t.Fatal("case-insensitive match should suppress")
	}
	_ = db
}

func TestResendHook_UnknownRecipientNoErrorNoSuppress(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	body := []byte(`{"type":"email.bounced","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_none","to":"nobody@example.com","bounce":{"type":"Permanent"}}}`)
	sig := signTestResendBody(t, "msg_nobody", "1700000000", body)
	out, err := svc.Handle(ctx, "msg_nobody", "1700000000", sig, body)
	if err != nil || !out.Stored {
		t.Fatalf("unknown recipient is no-op success: out=%+v err=%v", out, err)
	}
	var n int64
	db.Model(&domain.User{}).Where("email_reminder_suppressed_at IS NOT NULL").Count(&n)
	if n != 0 {
		t.Fatalf("unexpected suppressions=%d", n)
	}
}

func TestResendHook_WinbackOpenStoresShortKind(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	users := repository.NewUserRepository(db)
	u := &domain.User{Email: "open@test.com", Username: "open", IsActive: true}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&domain.EmailSendReceipt{
		UserID: u.ID, Kind: "wb_d1", ResendEmailID: "re_wb_open", CreatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"email.opened","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_wb_open","to":"open@test.com"}}`)
	sig := signTestResendBody(t, "msg_wb_open", "1700000000", body)
	out, err := svc.Handle(ctx, "msg_wb_open", "1700000000", sig, body)
	if err != nil || !out.Stored {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	var ev domain.EmailEngagementEvent
	if err := db.Where("resend_event_id = ?", "msg_wb_open").First(&ev).Error; err != nil {
		t.Fatal(err)
	}
	if ev.Kind != "wb_d1" || len(ev.Kind) > 8 {
		t.Fatalf("kind=%q len=%d", ev.Kind, len(ev.Kind))
	}
}

func TestResendHook_BadSignatureRejected(t *testing.T) {
	svc, db := setupResendHook(t, "whsec_ERERERERERERERERERERERERERERERER")
	ctx := context.Background()
	u := &domain.User{Email: "victim@test.com", Username: "v", IsActive: true}
	if err := db.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"email.bounced","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_bad","to":"victim@test.com","bounce":{"type":"Permanent"}}}`)
	_, err := svc.Handle(ctx, "msg_bad", "1700000000", "v1,invalid", body)
	if err == nil || !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("want ErrInvalidSignature, got %v", err)
	}
	var loaded domain.User
	if err := db.First(&loaded, "id = ?", u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if loaded.EmailReminderSuppressedAt != nil {
		t.Fatal("bad signature must not suppress")
	}
}
