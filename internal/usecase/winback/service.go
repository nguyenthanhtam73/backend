package winback

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/email"
	"github.com/dadiary/backend/internal/streaktime"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
	"github.com/google/uuid"
)

const (
	defaultDailyCap    = 50
	closeRunDayTimeout = 5 * time.Second
)

// DeliveryResult summarises one win-back evening pass.
type DeliveryResult struct {
	Candidates   int `json:"candidates"`
	EmailSent    int `json:"email_sent"`
	EmailSkipped int `json:"email_skipped"`
	EmailFailed  int `json:"email_failed"`
	DryRun       int `json:"dry_run"`
}

// Service sends signup win-back emails inside the evening window.
type Service struct {
	users      *repository.GormUserRepository
	checks     *repository.GormSkinCheckRepository
	steps      *repository.WinbackEmailRepository
	daily      *repository.ReminderEmailDailyRepository
	authSends  *repository.AuthEmailCodeRepository
	receipts   *repository.EmailSendReceiptRepository
	quickLinks *authuc.QuickLinks
	mailer     email.Sender
	unsub      *email.UnsubscribeSigner
	staff      StaffFilter
	webOrigin  string
	authCap    int
	enabled    bool
	dailyCap   int
	now        func() time.Time
}

// NewService wires dependencies.
func NewService(
	users *repository.GormUserRepository,
	checks *repository.GormSkinCheckRepository,
	steps *repository.WinbackEmailRepository,
	daily *repository.ReminderEmailDailyRepository,
	authSends *repository.AuthEmailCodeRepository,
) *Service {
	return &Service{
		users:     users,
		checks:    checks,
		steps:     steps,
		daily:     daily,
		authSends: authSends,
		dailyCap:  defaultDailyCap,
		now:       time.Now,
	}
}

// Configure sets runtime flags from app config.
func (s *Service) Configure(enabled bool, dailyCap, authDailyCap int, webOrigin string, staff StaffFilter) {
	if s == nil {
		return
	}
	s.enabled = enabled
	if dailyCap > 0 {
		s.dailyCap = dailyCap
	}
	s.authCap = authDailyCap
	s.webOrigin = strings.TrimRight(strings.TrimSpace(webOrigin), "/")
	s.staff = staff
}

// AttachOutbound wires ESP and quick-link minting.
func (s *Service) AttachOutbound(mailer email.Sender, unsub *email.UnsubscribeSigner, quick *authuc.QuickLinks) {
	if s == nil {
		return
	}
	s.mailer = mailer
	s.unsub = unsub
	s.quickLinks = quick
}

// AttachReceipts wires Resend email id storage for bounce/click correlation.
func (s *Service) AttachReceipts(receipts *repository.EmailSendReceiptRepository) {
	if s == nil {
		return
	}
	s.receipts = receipts
}

// DeliverWinbackEmails runs the 19:30 win-back pass.
func (s *Service) DeliverWinbackEmails(ctx context.Context) (DeliveryResult, error) {
	var out DeliveryResult
	if s == nil || s.steps == nil {
		return out, nil
	}
	now := s.clock().In(streaktime.Location)
	today := streaktime.DateOf(now)
	vnToday := today.Format("2006-01-02")
	since := s.clock().UTC().Add(-24 * time.Hour)

	if !s.enabled {
		dryClosed, err := s.steps.IsDryRunDayClosed(ctx, vnToday)
		if err != nil {
			return out, err
		}
		if dryClosed {
			return out, nil
		}
		cands, err := s.steps.ListCandidates(ctx, today, 5000)
		if err != nil {
			return out, err
		}
		dry := s.countDryRun(ctx, cands, today)
		out.DryRun = dry
		out.Candidates = len(cands)
		slog.Info("winback_email_job: disabled — dry run only", "eligible", dry, "candidates", len(cands))
		if err := s.steps.CloseDryRunDay(ctx, vnToday); err != nil {
			return out, err
		}
		return out, nil
	}

	emailReady := s.mailer != nil && s.mailer.Configured()
	if !emailReady {
		slog.Info("winback_email_job: no-op — ESP not configured")
		return out, nil
	}

	closed, err := s.steps.IsRunDayClosed(ctx, vnToday)
	if err != nil {
		return out, err
	}
	if closed {
		slog.Info("winback_email_job: no-op — pass already finished for VN date", "vn_date", vnToday)
		return out, nil
	}

	if err := s.checkResendCeiling(ctx, since, vnToday); err != nil {
		if errors.Is(err, ErrResendCeiling) {
			slog.Warn("winback_email_job: stopped — near shared Resend quota before send")
			_ = s.persistRunDay(vnToday, true)
			return out, nil
		}
		return out, err
	}

	sentToday, err := s.steps.CountSentOnDate(ctx, vnToday)
	if err != nil {
		return out, err
	}
	if sentToday >= int64(s.dailyCap) {
		slog.Info("winback_email_job: daily cap reached", "sent_today", sentToday, "cap", s.dailyCap)
		_ = s.persistRunDay(vnToday, false)
		return out, nil
	}

	users, err := s.steps.ListCandidates(ctx, today, 5000)
	if err != nil {
		return out, err
	}
	out.Candidates = len(users)

	users = sortCandidatesByUrgency(users, today, func(id uuid.UUID) map[int]bool {
		sent, _ := s.steps.SentSteps(ctx, id)
		return sent
	})

	closePass := false
	for i := range users {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if sentToday >= int64(s.dailyCap) {
			closePass = true
			break
		}
		u := &users[i]
		step, ok, skip := s.evaluateUser(ctx, u, today)
		if skip {
			out.EmailSkipped++
			continue
		}
		if !ok {
			out.EmailSkipped++
			continue
		}

		closed, err := s.steps.IsRunDayClosed(ctx, vnToday)
		if err != nil {
			return out, err
		}
		if closed {
			slog.Info("winback_email_job: stopped — pass closed before send", "vn_date", vnToday)
			break
		}

		if sent, err := s.deliverOne(ctx, u, step, since, vnToday); err != nil {
			if errors.Is(err, ErrResendCeiling) {
				_ = s.persistRunDay(vnToday, true)
				break
			}
			if errors.Is(err, ErrStopWinbackRun) {
				out.EmailFailed++
				_ = s.persistRunDay(vnToday, true)
				break
			}
			out.EmailFailed++
			continue
		} else if sent {
			out.EmailSent++
			sentToday++
		} else {
			out.EmailSkipped++
		}
	}
	if ctx.Err() == nil && !closePass {
		closePass = true
	}
	if closePass {
		if err := s.persistRunDay(vnToday, false); err != nil {
			slog.Error("winback_email_job: close run day failed", "vn_date", vnToday, "err", err)
		}
	}

	slog.Info("winback_email_job: end",
		"candidates", out.Candidates,
		"email_sent", out.EmailSent,
		"email_skipped", out.EmailSkipped,
		"email_failed", out.EmailFailed,
	)
	return out, nil
}

// ErrResendCeiling means the shared daily send budget is full (no provider error).
var ErrResendCeiling = errors.New("winback: shared resend ceiling")

// ErrStopWinbackRun means the evening pass must stop for today after a provider fault (claims kept).
var ErrStopWinbackRun = errors.New("winback: halt pass for vn day")

func (s *Service) evaluateUser(ctx context.Context, u *domain.User, today time.Time) (Step, bool, bool) {
	if reason := ExcludeUser(u, s.staff); reason != ExcludeNone {
		return 0, false, true
	}
	signup := streaktime.DateOf(u.CreatedAt)
	days := int(today.Sub(signup).Hours() / 24)
	returned, err := s.checks.HasCheckInAfterDay(ctx, u.ID, signup)
	if err != nil || returned {
		return 0, false, true
	}
	sent, err := s.steps.SentSteps(ctx, u.ID)
	if err != nil {
		return 0, false, true
	}
	if SequenceComplete(sent) {
		return 0, false, true
	}
	step, ok := SelectNextStep(days, sent)
	return step, ok, false
}

func (s *Service) countDryRun(ctx context.Context, users []domain.User, today time.Time) int {
	n := 0
	for i := range users {
		u := &users[i]
		if reason := ExcludeUser(u, s.staff); reason != ExcludeNone {
			continue
		}
		signup := streaktime.DateOf(u.CreatedAt)
		returned, _ := s.checks.HasCheckInAfterDay(ctx, u.ID, signup)
		if returned {
			continue
		}
		sent, _ := s.steps.SentSteps(ctx, u.ID)
		if SequenceComplete(sent) {
			continue
		}
		days := int(today.Sub(signup).Hours() / 24)
		if _, ok := SelectNextStep(days, sent); ok {
			n++
		}
	}
	return n
}

func (s *Service) persistRunDay(vnDate string, halted bool) error {
	if s == nil || s.steps == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), closeRunDayTimeout)
	defer cancel()
	return s.steps.CloseRunDay(ctx, vnDate, halted)
}

func (s *Service) checkResendCeiling(ctx context.Context, since time.Time, vnToday string) error {
	vol := &volumeAdapter{auth: s.authSends, daily: s.daily, winback: s.steps}
	total, err := email.TotalSendsSince(ctx, vol, since, vnToday)
	if err != nil {
		return err
	}
	if total >= email.ReminderSendCeiling(s.authCap) {
		return ErrResendCeiling
	}
	return nil
}

func (s *Service) deliverOne(ctx context.Context, u *domain.User, step Step, since time.Time, vnToday string) (bool, error) {
	if err := s.checkResendCeiling(ctx, since, vnToday); err != nil {
		return false, err
	}
	if s.daily != nil {
		has, err := s.daily.HasSent(ctx, u.ID, vnToday)
		if err != nil {
			return false, err
		}
		if has {
			return false, nil
		}
	}
	claimedDaily, err := s.daily.TryClaim(ctx, u.ID, vnToday)
	if err != nil {
		return false, err
	}
	if !claimedDaily {
		return false, nil
	}

	claimedStep, err := s.steps.TryClaimStep(ctx, u.ID, int(step))
	if err != nil {
		_ = s.daily.Release(ctx, u.ID, vnToday)
		return false, err
	}
	if !claimedStep {
		_ = s.daily.Release(ctx, u.ID, vnToday)
		return false, nil
	}

	raw, err := s.quickLinks.Mint(ctx, u.ID)
	if err != nil {
		_ = s.steps.ReleaseStep(ctx, u.ID, int(step))
		_ = s.daily.Release(ctx, u.ID, vnToday)
		return false, err
	}
	loginURL := s.quickLoginURL(raw)
	unsub := ""
	if s.unsub != nil {
		unsub = s.unsub.URL(u.ID)
	}
	tpl := email.BuildWinbackTemplate(email.WinbackStep(step), loginURL, unsub)

	providerID, err := s.mailer.Send(ctx, email.Message{
		To:          strings.TrimSpace(u.Email),
		Subject:     tpl.Subject,
		Text:        tpl.Text,
		HTML:        tpl.HTML,
		Unsubscribe: unsub,
	})
	if err != nil {
		if errors.Is(err, email.ErrNotConfigured) {
			_ = s.steps.ReleaseStep(ctx, u.ID, int(step))
			_ = s.daily.Release(ctx, u.ID, vnToday)
			return false, nil
		}
		class := email.Classify(err)
		if class == email.FailurePermanent {
			slog.Info("winback_email_job: invalid recipient — releasing claim",
				"user_id", u.ID.String(),
				"step", int(step),
			)
			_ = s.steps.ReleaseStep(ctx, u.ID, int(step))
			_ = s.daily.Release(ctx, u.ID, vnToday)
			return false, nil
		}
		slog.Warn("winback_email_job: ambiguous send outcome — keeping step claim, halting pass",
			"user_id", u.ID.String(),
			"step", int(step),
			"class", class,
			"err", err,
		)
		return false, ErrStopWinbackRun
	}
	if s.receipts != nil {
		kind := winbackReceiptKind(step)
		if _, claimErr := s.receipts.TryClaim(ctx, u.ID, kind); claimErr != nil {
			slog.Error("winback_email_job: receipt claim failed",
				"user_id", u.ID.String(),
				"kind", kind,
				"err", claimErr,
			)
		} else if providerID != "" {
			if setErr := s.receipts.SetResendEmailID(ctx, u.ID, kind, providerID); setErr != nil {
				slog.Error("winback_email_job: store resend email id failed",
					"user_id", u.ID.String(),
					"kind", kind,
					"err", setErr,
				)
			}
		}
	}
	slog.Info("winback_email_job: sent",
		"user_id", u.ID.String(),
		"email_hash", maskEmailHash(u.Email),
		"step", int(step),
	)
	return true, nil
}

func (s *Service) quickLoginURL(rawToken string) string {
	base := s.webOrigin
	if base == "" {
		base = "https://dadiary.vn"
	}
	u, err := url.Parse(base + "/dang-nhap-nhanh")
	if err != nil {
		return base + "/dang-nhap-nhanh?token=" + url.QueryEscape(rawToken)
	}
	q := u.Query()
	q.Set("token", rawToken)
	u.RawQuery = q.Encode()
	return u.String()
}

func (s *Service) clock() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

func winbackReceiptKind(step Step) string {
	switch step {
	case StepD1:
		return "winback_d1"
	case StepD3:
		return "winback_d3"
	case StepD7:
		return "winback_d7"
	default:
		return "winback_d" + strconv.Itoa(int(step))
	}
}

func maskEmailHash(addr string) string {
	addr = strings.TrimSpace(strings.ToLower(addr))
	sum := sha256.Sum256([]byte(addr))
	return hex.EncodeToString(sum[:8])
}

type volumeAdapter struct {
	auth    *repository.AuthEmailCodeRepository
	daily   *repository.ReminderEmailDailyRepository
	winback *repository.WinbackEmailRepository
}

func (v *volumeAdapter) CountDailyAuthSends(ctx context.Context, since time.Time) (int64, error) {
	if v == nil || v.auth == nil {
		return 0, nil
	}
	return v.auth.CountDailyAuthSends(ctx, since)
}

func (v *volumeAdapter) CountReminderEmailsOnDate(ctx context.Context, vnDate string) (int64, error) {
	if v == nil || v.daily == nil {
		return 0, nil
	}
	return v.daily.CountForDate(ctx, vnDate)
}

func (v *volumeAdapter) CountWinbackOnDate(ctx context.Context, vnDate string) (int64, error) {
	if v == nil || v.winback == nil {
		return 0, nil
	}
	return v.winback.CountSentOnDate(ctx, vnDate)
}
