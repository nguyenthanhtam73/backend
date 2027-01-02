package checkinreminder

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/email"
	"github.com/dadiary/backend/internal/streaktime"
	resendhook "github.com/dadiary/backend/internal/usecase/resendhook"
)

func TestDeliverDue_SkipsAfterWebhookBounceAndKeepsSuppression(t *testing.T) {
	now := streaktime.Now()
	svc, users, _, db := setupReminderSvc(t, now)
	u := createUser(t, users, "bounced@users.fixture.net", StartOfVNDay(now).Add(10*time.Minute))
	if _, err := svc.RefreshWindow(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.EmailSendReceipt{}, &domain.EmailEngagementEvent{}); err != nil {
		t.Fatal(err)
	}

	hookSecret := "whsec_ERERERERERERERERERERERERERERERER"
	hook := resendhook.NewService(
		hookSecret,
		repository.NewEmailEngagementRepository(db),
		repository.NewEmailSendReceiptRepository(db),
		users,
	)
	hook.SetClock(func() time.Time { return time.Unix(1700000000, 0) })
	body := []byte(`{"type":"email.bounced","created_at":"2023-11-14T22:13:20Z","data":{"email_id":"re_bounce_rem","to":"bounced@users.fixture.net","bounce":{"type":"Permanent"}}}`)
	sig := signWebhookBody(t, "msg_br", "1700000000", body)
	if _, err := hook.Handle(context.Background(), "msg_br", "1700000000", sig, body); err != nil {
		t.Fatal(err)
	}
	loaded, err := users.GetByID(context.Background(), u.ID)
	if err != nil || loaded == nil || loaded.EmailReminderSuppressedAt == nil || loaded.EmailReminderHash == "" {
		t.Fatalf("webhook should suppress with hash: %+v err=%v", loaded, err)
	}

	mailer := &stubMailer{ready: true}
	receipts := repository.NewEmailSendReceiptRepository(db)
	svc.AttachOutbound(mailer, receipts, nil, nil, email.NewUnsubscribeSigner("secret", "https://api.test"), "https://dadiary.vn/check-in")
	res, err := svc.DeliverDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 || mailer.Attempts() != 0 {
		t.Fatalf("reminder must skip suppressed address: %+v attempts=%d", res, mailer.Attempts())
	}
	after, err := users.GetByID(context.Background(), u.ID)
	if err != nil || after == nil || after.EmailReminderSuppressedAt == nil || after.EmailReminderHash != loaded.EmailReminderHash {
		t.Fatalf("deliver must not clear webhook suppression: %+v err=%v", after, err)
	}
}

func TestDeliverDue_EligibleAfterEmailChangeDespiteSuppression(t *testing.T) {
	now := streaktime.Now()
	svc, users, _, db := setupReminderSvc(t, now)
	oldAddr := "old@users.fixture.net"
	u := createUser(t, users, oldAddr, StartOfVNDay(now).Add(10*time.Minute))
	sup := time.Now().UTC()
	hash := email.AddressHash(oldAddr)
	if err := users.SaveReminderEmailState(context.Background(), u.ID, domain.ReminderSuppressAfterRejections, hash, &sup); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&domain.User{}).Where("id = ?", u.ID).Update("email", "new@users.fixture.net").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshWindow(context.Background()); err != nil {
		t.Fatal(err)
	}
	mailer := &stubMailer{ready: true}
	svc.AttachOutbound(mailer, repository.NewEmailSendReceiptRepository(db), nil, nil, email.NewUnsubscribeSigner("secret", "https://api.test"), "https://dadiary.vn/check-in")
	res, err := svc.DeliverDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 {
		t.Fatalf("new email should be eligible: %+v", res)
	}
}

func signWebhookBody(t *testing.T, id, ts string, body []byte) string {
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
