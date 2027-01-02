package winback

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/email"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/dadiary/backend/internal/token"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func vnAt(y, m, d, h, min int) time.Time {
	return time.Date(y, time.Month(m), d, h, min, 0, 0, streaktime.Location)
}

func setupWinback(t *testing.T, now time.Time) (*Service, *repository.GormUserRepository, *repository.GormSkinCheckRepository, *gorm.DB, *stubMailer) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:winback_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&domain.User{},
		&domain.SkinCheck{},
		&domain.SkinAnalysis{},
		&domain.WinbackEmailStep{},
		&domain.ReminderEmailDaily{},
		&domain.AuthQuickLinkToken{},
		&domain.RefreshSession{},
		&domain.AuthEmailLimitHit{},
		&domain.WinbackEmailRunDay{},
		&domain.WinbackEmailDryRunDay{},
		&domain.EmailSendReceipt{},
	); err != nil {
		t.Fatal(err)
	}
	users := repository.NewUserRepository(db)
	checks := repository.NewSkinCheckRepository(db)
	svc := NewService(users, checks, repository.NewWinbackEmailRepository(db),
		repository.NewReminderEmailDailyRepository(db), repository.NewAuthEmailCodeRepository(db))
	svc.now = func() time.Time { return now }
	svc.Configure(true, 50, 20, "https://dadiary.vn", func(email string) bool {
		return strings.Contains(email, "staff@skinreview.test")
	})
	mailer := &stubMailer{ready: true}
	authRepo := repository.NewAuthRepository(db)
	tok, err := token.NewService(config.JWTConfig{
		Secret:     "winback-test-jwt-secret-32-chars-min",
		AccessTTL:  time.Hour,
		RefreshTTL: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	authSvc := authuc.NewUsecase(authRepo, tok)
	authSvc.AttachSessions(repository.NewRefreshSessionRepository(db))
	quick := authuc.NewQuickLinks(authSvc, repository.NewAuthQuickLinkRepository(db), svc.staff)
	svc.AttachOutbound(mailer, email.NewUnsubscribeSigner("secret", "https://api.test"), quick)
	svc.AttachReceipts(repository.NewEmailSendReceiptRepository(db))
	return svc, users, checks, db, mailer
}

type gateMailer struct {
	stubMailer
	mu sync.Mutex
}

func (m *gateMailer) Send(ctx context.Context, msg email.Message) (string, error) {
	m.mu.Lock()
	m.attempts++
	attempt := m.attempts
	m.mu.Unlock()
	if attempt > 1 {
		return "", &email.Failure{Status: 429}
	}
	m.mu.Lock()
	m.sent = append(m.sent, msg)
	m.mu.Unlock()
	return "re_stub", nil
}

func setupWinbackDB(t *testing.T, now time.Time) (*gorm.DB, *gateMailer) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:winback_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&domain.User{},
		&domain.SkinCheck{},
		&domain.SkinAnalysis{},
		&domain.WinbackEmailStep{},
		&domain.ReminderEmailDaily{},
		&domain.AuthQuickLinkToken{},
		&domain.RefreshSession{},
		&domain.AuthEmailLimitHit{},
		&domain.WinbackEmailRunDay{},
		&domain.WinbackEmailDryRunDay{},
		&domain.EmailSendReceipt{},
	); err != nil {
		t.Fatal(err)
	}
	return db, &gateMailer{stubMailer: stubMailer{ready: true}}
}

func newWinbackFromDB(t *testing.T, db *gorm.DB, now time.Time, mailer *gateMailer) *Service {
	t.Helper()
	users := repository.NewUserRepository(db)
	checks := repository.NewSkinCheckRepository(db)
	svc := NewService(users, checks, repository.NewWinbackEmailRepository(db),
		repository.NewReminderEmailDailyRepository(db), repository.NewAuthEmailCodeRepository(db))
	svc.now = func() time.Time { return now }
	svc.Configure(true, 50, 20, "https://dadiary.vn", nil)
	authRepo := repository.NewAuthRepository(db)
	tok, err := token.NewService(config.JWTConfig{
		Secret:     "winback-test-jwt-secret-32-chars-min",
		AccessTTL:  time.Hour,
		RefreshTTL: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	authSvc := authuc.NewUsecase(authRepo, tok)
	authSvc.AttachSessions(repository.NewRefreshSessionRepository(db))
	quick := authuc.NewQuickLinks(authSvc, repository.NewAuthQuickLinkRepository(db), nil)
	svc.AttachOutbound(mailer, email.NewUnsubscribeSigner("secret", "https://api.test"), quick)
	svc.AttachReceipts(repository.NewEmailSendReceiptRepository(db))
	return svc
}

func createUser(t *testing.T, users *repository.GormUserRepository, email string, created time.Time) *domain.User {
	t.Helper()
	u := &domain.User{
		Email:    email,
		Username: strings.ReplaceAll(strings.ReplaceAll(email, "@", "_"), ".", "_"),
		IsActive: true,
	}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if err := users.SetCreatedAtForTest(context.Background(), u.ID, created); err != nil {
		t.Fatal(err)
	}
	got, err := users.GetByID(context.Background(), u.ID)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	return got
}

func insertCheck(t *testing.T, checks *repository.GormSkinCheckRepository, user *domain.User, day time.Time) {
	t.Helper()
	row := &domain.SkinCheck{
		UserID:    user.ID,
		ImageURLs: json.RawMessage(`[]`),
		CheckDate: streaktime.DateOf(day),
	}
	if err := checks.CreateWithAnalysis(context.Background(), row, &domain.SkinAnalysis{}); err != nil {
		t.Fatal(err)
	}
}

type stubMailer struct {
	ready          bool
	sendErr        error
	failOnAttempt  int
	sent           []email.Message
	attempts       int
	hookAfterSend  func()
	hookBeforeFail func()
}

func (m *stubMailer) Configured() bool { return m != nil && m.ready }

func (m *stubMailer) Send(_ context.Context, msg email.Message) (string, error) {
	m.attempts++
	if m.sendErr != nil && (m.failOnAttempt == 0 || m.attempts <= m.failOnAttempt) {
		if m.hookBeforeFail != nil {
			m.hookBeforeFail()
		}
		return "", m.sendErr
	}
	m.sent = append(m.sent, msg)
	if m.hookAfterSend != nil {
		m.hookAfterSend()
	}
	return "re_stub", nil
}

func TestDeliverWinback_DisabledNoSend(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, _, mailer := setupWinback(t, now)
	svc.Configure(false, 50, 20, "https://dadiary.vn", nil)
	createUser(t, users, "new@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.DryRun != 1 || len(mailer.sent) != 0 {
		t.Fatalf("dry=%d mails=%d", res.DryRun, len(mailer.sent))
	}
}

func TestDeliverWinback_D1AfterSignupNoCheckIn(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	u := createUser(t, users, "new@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 || len(mailer.sent) != 1 {
		t.Fatalf("sent=%d mails=%d", res.EmailSent, len(mailer.sent))
	}
	var rec domain.EmailSendReceipt
	if err := db.Where("user_id = ? AND kind = ?", u.ID, ReceiptKindD1).First(&rec).Error; err != nil {
		t.Fatalf("winback receipt: %v", err)
	}
	if rec.ResendEmailID != "re_stub" {
		t.Fatalf("resend id=%q", rec.ResendEmailID)
	}
	if !strings.Contains(mailer.sent[0].Subject, "Bé Da để dành chỗ cho bạn nè") {
		t.Fatalf("subject=%q", mailer.sent[0].Subject)
	}
	var step domain.WinbackEmailStep
	if err := db.Where("user_id = ? AND step = 1", u.ID).First(&step).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDeliverWinback_SkipsAfterLaterCheckIn(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, checks, _, mailer := setupWinback(t, now)
	u := createUser(t, users, "back@users.fixture.net", vnAt(2026, 10, 4, 10, 0))
	insertCheck(t, checks, u, vnAt(2026, 10, 5, 9, 0))
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 || len(mailer.sent) != 0 {
		t.Fatalf("should skip after return check-in: %+v", res)
	}
}

func TestDeliverWinback_EligibleAfterEmailChangeDespiteSuppression(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	old := "old@users.fixture.net"
	u := createUser(t, users, old, vnAt(2026, 10, 5, 10, 0))
	sup := time.Now().UTC()
	if err := users.SaveReminderEmailState(context.Background(), u.ID, domain.ReminderSuppressAfterRejections, email.AddressHash(old), &sup); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&domain.User{}).Where("id = ?", u.ID).Update("email", "fresh@users.fixture.net").Error; err != nil {
		t.Fatal(err)
	}
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 || len(mailer.sent) != 1 {
		t.Fatalf("new email eligible for win-back: %+v", res)
	}
}

func TestDeliverWinback_ExcludesSuppressedFromCandidates(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, _, mailer := setupWinback(t, now)
	u := createUser(t, users, "muted@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	sup := time.Now().UTC()
	hash := email.AddressHash(u.Email)
	if err := users.SaveReminderEmailState(context.Background(), u.ID, domain.ReminderSuppressAfterRejections, hash, &sup); err != nil {
		t.Fatal(err)
	}
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 || len(mailer.sent) != 0 {
		t.Fatalf("suppressed: %+v", res)
	}
}

func TestDeliverWinback_ExcludesTestAndStaff(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, _, _ := setupWinback(t, now)
	createUser(t, users, "x@example.com", vnAt(2026, 10, 5, 10, 0))
	createUser(t, users, "a@dadiary.test", vnAt(2026, 10, 5, 10, 0))
	createUser(t, users, "staff@skinreview.test", vnAt(2026, 10, 5, 10, 0))
	createUser(t, users, "ops+goalacne1003@mail.provider.test", vnAt(2026, 10, 5, 10, 0))
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 {
		t.Fatalf("expected no sends, got %d", res.EmailSent)
	}
}

func TestDeliverWinback_TransientErrorHaltsRunSameDay(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	first := createUser(t, users, "a@users.fixture.net", vnAt(2026, 10, 5, 11, 0))
	second := createUser(t, users, "b@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	mailer.sendErr = &email.Failure{Status: 429}
	mailer.failOnAttempt = 1
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 || len(mailer.sent) != 0 {
		t.Fatalf("transient aborts before success: %+v mails=%d", res, len(mailer.sent))
	}
	if mailer.attempts != 1 {
		t.Fatalf("second user must not be attempted, attempts=%d", mailer.attempts)
	}
	var stepsFirst int64
	db.Model(&domain.WinbackEmailStep{}).Where("user_id = ?", first.ID).Count(&stepsFirst)
	if stepsFirst != 1 {
		t.Fatalf("first user keeps step claim, steps=%d", stepsFirst)
	}
	var stepsSecond int64
	db.Model(&domain.WinbackEmailStep{}).Where("user_id = ?", second.ID).Count(&stepsSecond)
	if stepsSecond != 0 {
		t.Fatalf("second user must not be claimed, steps=%d", stepsSecond)
	}
	var runDay domain.WinbackEmailRunDay
	if err := db.Where("vn_date = ?", "2026-10-06").First(&runDay).Error; err != nil || !runDay.Halted {
		t.Fatalf("day must be halted: %+v err=%v", runDay, err)
	}
	mailer.sendErr = nil
	mailer.sent = nil
	mailer.attempts = 0
	res, err = svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 || mailer.attempts != 0 {
		t.Fatalf("second tick same halted day sends nothing: %+v", res)
	}
}

func TestDeliverWinback_PermanentErrorReleasesClaimAndContinues(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	first := createUser(t, users, "bad@users.fixture.net", vnAt(2026, 10, 5, 11, 0))
	second := createUser(t, users, "good@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	perm := &email.Failure{Status: 422, Body: `{"name":"invalid_to_address","message":""}`}
	mailer.sendErr = perm
	mailer.failOnAttempt = 1
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 || len(mailer.sent) != 1 {
		t.Fatalf("continue after permanent: %+v mails=%d", res, len(mailer.sent))
	}
	if mailer.attempts != 2 {
		t.Fatalf("attempts=%d want 2", mailer.attempts)
	}
	var stepsFirst int64
	db.Model(&domain.WinbackEmailStep{}).Where("user_id = ?", first.ID).Count(&stepsFirst)
	if stepsFirst != 0 {
		t.Fatalf("permanent releases first claim, steps=%d", stepsFirst)
	}
	var stepsSecond int64
	db.Model(&domain.WinbackEmailStep{}).Where("user_id = ?", second.ID).Count(&stepsSecond)
	if stepsSecond != 1 {
		t.Fatalf("second user sent, steps=%d", stepsSecond)
	}
	var runDay domain.WinbackEmailRunDay
	if err := db.Where("vn_date = ?", "2026-10-06").First(&runDay).Error; err != nil || runDay.Halted {
		t.Fatalf("full pass finishes without provider halt: %+v err=%v", runDay, err)
	}
}

func TestDeliverWinback_OldSignupNotCandidate(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, _, mailer := setupWinback(t, now)
	createUser(t, users, "old@users.fixture.net", vnAt(2026, 9, 1, 10, 0))
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Candidates != 0 || res.EmailSent != 0 {
		t.Fatalf("old user: %+v", res)
	}
	svc.Configure(false, 50, 20, "https://dadiary.vn", nil)
	res, err = svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.DryRun != 0 || res.Candidates != 0 {
		t.Fatalf("dry run should ignore 30d user: %+v", res)
	}
	_ = mailer
}

func TestDeliverWinback_Day8Nothing(t *testing.T) {
	now := vnAt(2026, 10, 9, 19, 45)
	svc, users, _, _, mailer := setupWinback(t, now)
	createUser(t, users, "eight@users.fixture.net", vnAt(2026, 10, 1, 10, 0))
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Candidates != 0 || res.EmailSent != 0 {
		t.Fatalf("day 8: %+v", res)
	}
	_ = mailer
}

func TestDeliverWinback_Day5SendsD3NotD1(t *testing.T) {
	signup := vnAt(2026, 10, 1, 10, 0)
	svc, users, _, db, mailer := setupWinback(t, vnAt(2026, 10, 6, 19, 45))
	u := createUser(t, users, "late@users.fixture.net", signup)

	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 || !strings.Contains(mailer.sent[0].Subject, "Da bạn mấy hôm nay") {
		t.Fatalf("day 5 expected D3: %+v subj=%q", res, mailer.sent[0].Subject)
	}
	var step domain.WinbackEmailStep
	if err := db.Where("user_id = ?", u.ID).First(&step).Error; err != nil || step.Step != 3 {
		t.Fatalf("step=%+v err=%v", step, err)
	}

	svc.now = func() time.Time { return vnAt(2026, 10, 7, 19, 45) }
	mailer.sent = nil
	res, err = svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 {
		t.Fatalf("day 6 should wait: %+v", res)
	}

	svc.now = func() time.Time { return vnAt(2026, 10, 8, 19, 45) }
	res, err = svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 || !strings.Contains(mailer.sent[0].Subject, "Thư cuối từ Bé Da") {
		t.Fatalf("day 7 expected D7: %+v", res)
	}
	var n int64
	db.Model(&domain.WinbackEmailStep{}).Where("user_id = ? AND step = 1", u.ID).Count(&n)
	if n != 0 {
		t.Fatal("D1 must never be sent when D3 was first")
	}
}

func TestDeliverWinback_StopsAtResendCeilingMidRun(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	createUser(t, users, "one@users.fixture.net", vnAt(2026, 10, 5, 11, 0))
	createUser(t, users, "two@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	ceiling := int(email.ReminderSendCeiling(20))
	for i := 0; i < ceiling-1; i++ {
		if err := db.Create(&domain.AuthEmailLimitHit{
			ID:        uuid.New(),
			Scope:     domain.AuthEmailHitSend,
			CreatedAt: now.UTC(),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 || mailer.attempts != 1 {
		t.Fatalf("only first send before ceiling: %+v attempts=%d", res, mailer.attempts)
	}
}

func TestDeliverWinback_DailyCap(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	svc.Configure(true, 1, 20, "https://dadiary.vn", nil)
	createUser(t, users, "one@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	createUser(t, users, "two@users.fixture.net", vnAt(2026, 10, 5, 11, 0))
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 || len(mailer.sent) != 1 {
		t.Fatalf("cap 1: sent=%d mails=%d", res.EmailSent, len(mailer.sent))
	}
	var n int64
	db.Model(&domain.WinbackEmailStep{}).Count(&n)
	if n != 1 {
		t.Fatalf("steps=%d", n)
	}
}

func TestDeliverWinback_SkipsWhenReminderSentToday(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, _ := setupWinback(t, now)
	u := createUser(t, users, "busy@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	if err := db.Create(&domain.ReminderEmailDaily{
		UserID: u.ID,
		VnDate: "2026-10-06",
		SentAt: now.UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 {
		t.Fatalf("expected skip, sent=%d", res.EmailSent)
	}
}

func TestWinbackTemplate_ApprovedCopy(t *testing.T) {
	t.Parallel()
	d1 := email.BuildWinbackTemplate(email.WinbackD1, "https://x", "https://api/unsub")
	if !strings.Contains(d1.Subject, "Bé Da để dành chỗ cho bạn nè") {
		t.Fatal("d1 subject")
	}
	if !strings.Contains(d1.Text, "Chào bạn,") {
		t.Fatal("greeting in plain text")
	}
	if !strings.Contains(d1.Text, "Hôm qua bạn ghé DaDiary") {
		t.Fatal("d1 body")
	}
}

func TestDeliverWinback_D1OnlyOnDayOne(t *testing.T) {
	now := vnAt(2026, 10, 7, 19, 45) // day 2 after signup Oct 5
	svc, users, _, db, mailer := setupWinback(t, now)
	createUser(t, users, "missed@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 || len(mailer.sent) != 0 {
		t.Fatalf("day 2 must not send missed D1: %+v", res)
	}
	var n int64
	db.Model(&domain.WinbackEmailStep{}).Count(&n)
	if n != 0 {
		t.Fatal("no step row for missed D1")
	}
}

func TestDeliverWinback_ShutdownMidRunDoesNotClosePass(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	createUser(t, users, "a@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	createUser(t, users, "b@users.fixture.net", vnAt(2026, 10, 5, 11, 0))
	ctx, cancel := context.WithCancel(context.Background())
	mailer.hookAfterSend = func() { cancel() }
	_, err := svc.DeliverWinbackEmails(ctx)
	if err == nil {
		t.Fatal("expected cancel error")
	}
	var n int64
	db.Model(&domain.WinbackEmailRunDay{}).Where("vn_date = ?", "2026-10-06").Count(&n)
	if n != 0 {
		t.Fatalf("shutdown mid-run must not close pass, rows=%d", n)
	}
	mailer.hookAfterSend = nil
	mailer.sent = nil
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 {
		t.Fatalf("resume same VN day: %+v", res)
	}
}

func TestDeliverWinback_TimeoutKeepsClaimNoRetryNextDay(t *testing.T) {
	signup := vnAt(2026, 10, 5, 10, 0)
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	u := createUser(t, users, "a@users.fixture.net", signup)
	mailer.sendErr = context.DeadlineExceeded
	_, err := svc.DeliverWinbackEmails(context.Background())
	var res DeliveryResult
	if err != nil {
		t.Fatal(err)
	}
	var steps int64
	db.Model(&domain.WinbackEmailStep{}).Where("user_id = ?", u.ID).Count(&steps)
	if steps != 1 {
		t.Fatalf("claim kept steps=%d", steps)
	}
	var runDay domain.WinbackEmailRunDay
	if err := db.Where("vn_date = ?", "2026-10-06").First(&runDay).Error; err != nil || !runDay.Halted {
		t.Fatalf("timeout must halt day: %+v err=%v", runDay, err)
	}
	mailer.sendErr = nil
	mailer.sent = nil
	res, err = svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 {
		t.Fatalf("halted same day — no sends: %+v", res)
	}
	svc.now = func() time.Time { return vnAt(2026, 10, 7, 19, 45) }
	mailer.sent = nil
	res, err = svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 {
		t.Fatalf("D1 step already claimed — no retry: %+v", res)
	}
}

func TestDeliverWinback_DryRunOncePerVNDay(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	svc.Configure(false, 50, 20, "https://dadiary.vn", nil)
	createUser(t, users, "new@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.DryRun != 1 {
		t.Fatalf("dry=%d", res.DryRun)
	}
	var dryRows int64
	db.Model(&domain.WinbackEmailDryRunDay{}).Where("vn_date = ?", "2026-10-06").Count(&dryRows)
	if dryRows != 1 {
		t.Fatalf("dry rows=%d", dryRows)
	}
	res, err = svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.DryRun != 0 {
		t.Fatalf("second tick should not dry-run again: %+v", res)
	}
	svc.Configure(true, 50, 20, "https://dadiary.vn", nil)
	mailer.sent = nil
	res, err = svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 {
		t.Fatalf("live run same day allowed: %+v", res)
	}
}

func TestDeliverWinback_Rolling24hResendQuota(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	createUser(t, users, "u@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	ceiling := int(email.ReminderSendCeiling(20))
	oldTime := now.UTC().Add(-25 * time.Hour)
	for i := 0; i < ceiling; i++ {
		if err := db.Create(&domain.AuthEmailLimitHit{
			ID:        uuid.New(),
			Scope:     domain.AuthEmailHitSend,
			CreatedAt: oldTime,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 {
		t.Fatalf("hits older than 24h must not count toward ceiling: %+v", res)
	}

	mailer.sent = nil
	for i := 0; i < ceiling-1; i++ {
		if err := db.Create(&domain.AuthEmailLimitHit{
			ID:        uuid.New(),
			Scope:     domain.AuthEmailHitSend,
			CreatedAt: now.UTC().Add(-1 * time.Hour),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc.now = func() time.Time { return vnAt(2026, 10, 7, 19, 45) }
	createUser(t, users, "u2@users.fixture.net", vnAt(2026, 10, 6, 10, 0))
	res, err = svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 1 || mailer.attempts != 2 {
		t.Fatalf("only one slot left in rolling window: %+v attempts=%d", res, mailer.attempts)
	}
}

func TestDeliverWinback_Rolling24hCountsLoginBeforeVNMorning(t *testing.T) {
	// Evening Oct 6; login hit at 05:30 VN same day is inside rolling 24h but before 07:00 VN.
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	createUser(t, users, "u@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	ceiling := int(email.ReminderSendCeiling(20))
	earlyVN := vnAt(2026, 10, 6, 5, 30)
	for i := 0; i < ceiling-1; i++ {
		if err := db.Create(&domain.AuthEmailLimitHit{
			ID:        uuid.New(),
			Scope:     domain.AuthEmailHitSend,
			CreatedAt: now.UTC().Add(-2 * time.Hour),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&domain.AuthEmailLimitHit{
		ID:        uuid.New(),
		Scope:     domain.AuthEmailHitSend,
		CreatedAt: earlyVN.UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 0 || mailer.attempts != 0 {
		t.Fatalf("early-morning hit must count in rolling window: %+v attempts=%d", res, mailer.attempts)
	}
}

func TestDeliverWinback_ConcurrentHaltStopsPeer(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	signup := vnAt(2026, 10, 5, 10, 0)
	db, mailer := setupWinbackDB(t, now)
	svcA := newWinbackFromDB(t, db, now, mailer)
	svcB := newWinbackFromDB(t, db, now, mailer)
	users := repository.NewUserRepository(db)
	for i := 0; i < 4; i++ {
		createUser(t, users, fmt.Sprintf("c%d@users.fixture.net", i), signup.Add(time.Duration(i)*time.Minute))
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = svcA.DeliverWinbackEmails(context.Background())
	}()
	go func() {
		defer wg.Done()
		_, _ = svcB.DeliverWinbackEmails(context.Background())
	}()
	wg.Wait()
	if len(mailer.sent) != 1 {
		t.Fatalf("expected exactly one successful send, got %d attempts=%d", len(mailer.sent), mailer.attempts)
	}
	if mailer.attempts < 2 {
		t.Fatalf("expected a failing attempt after the first success, attempts=%d", mailer.attempts)
	}
	closed, err := repository.NewWinbackEmailRepository(db).IsRunDayClosed(context.Background(), "2026-10-06")
	if err != nil || !closed {
		t.Fatalf("halted day closed=%v err=%v", closed, err)
	}
}

func TestDeliverWinback_HaltPersistsDespiteCancelledJobCtx(t *testing.T) {
	now := vnAt(2026, 10, 6, 19, 45)
	svc, users, _, db, mailer := setupWinback(t, now)
	createUser(t, users, "x@users.fixture.net", vnAt(2026, 10, 5, 10, 0))
	mailer.sendErr = &email.Failure{Status: 503}
	ctx, cancel := context.WithCancel(context.Background())
	mailer.hookBeforeFail = cancel
	_, _ = svc.DeliverWinbackEmails(ctx)
	closed, err := repository.NewWinbackEmailRepository(db).IsRunDayClosed(context.Background(), "2026-10-06")
	if err != nil || !closed {
		t.Fatalf("halt must persist via fresh ctx despite cancelled job ctx: closed=%v err=%v", closed, err)
	}
	var runDay domain.WinbackEmailRunDay
	if err := db.Where("vn_date = ?", "2026-10-06").First(&runDay).Error; err != nil || !runDay.Halted {
		t.Fatalf("expected halted run day: %+v err=%v", runDay, err)
	}
}
