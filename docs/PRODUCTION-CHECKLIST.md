# DaDiary Production Go-Live Checklist

Use this before taking real money on SePay. Sandbox deploy steps live in
[`SEPAY_DEPLOY_CHECKLIST.md`](./SEPAY_DEPLOY_CHECKLIST.md).

## 0. Gate — personal / HKD KYC first

**Do not start this checklist** while SePay only offers Doanh nghiệp / Hộ kinh
doanh and your account is Cá nhân (coming soon). Stay on sandbox until then.
Flip helper (rejects sandbox keys): `backend/scripts/flip-sepay-production.ps1`.

## 1. SePay production keys + IPN

- [ ] SePay dashboard switched to **production** merchant
- [ ] `DADIARY_SEPAY_ENV=production`
- [ ] `DADIARY_SEPAY_MERCHANT_ID` = live merchant id (not `SP-TEST-…`)
- [ ] `DADIARY_SEPAY_SECRET_KEY` = live secret (not sandbox `spsk_test_…`)
- [ ] IPN URL (SECRET_KEY auth):
  ```
  POST https://<your-api-host>/api/v1/payment/sepay/webhook
  ```
- [ ] IPN secret matches `DADIARY_SEPAY_SECRET_KEY` exactly
- [ ] SePay “test send” / probe returns **401** without secret, **200** with valid paid payload
- [ ] Callback URLs point at production web:
  - `DADIARY_PUBLIC_WEB_URL=https://dadiary.vn`
  - success / error / cancel under `/payment/*` (locale prefixes OK)

## 2. Env production (no sandbox secrets)

- [ ] `DADIARY_ENV=production` (or equivalent host env)
- [ ] Strong `DADIARY_JWT_SECRET` (rotate if it was ever shared / committed). Production refuses to start if it is the config.yaml placeholder `change-me-in-production-use-long-random-string`, another known placeholder, or shorter than 32 bytes.
- [ ] `DADIARY_MEDIA_SIGNING_KEY` is set on the API host (`openssl rand -base64 48`). Required when `DADIARY_ENV=production`: at least 32 bytes, and it must not equal `DADIARY_JWT_SECRET`. Dev-only fallback to the JWT secret does not run in production. Default photo URL TTL `DADIARY_MEDIA_URL_TTL=1h`.
- [ ] `DADIARY_ADMIN_EMAILS` set to real full-admin emails only
- [ ] `DADIARY_SKIN_REVIEW_EMAILS` set for skin-review-only operators (optional)
- [ ] `DADIARY_E2E_SECRET` **empty / unset** on production (no force-plan helpers)
- [ ] OpenAI / Anthropic / VAPID / Turnstile keys are production values
- [ ] Confirm Railway (or host) env has **no** leftover sandbox SePay defaults
- [ ] Restart API after env changes

## 3. HTTPS + domain

- [ ] API served only over HTTPS (Railway / reverse proxy terminates TLS)
- [ ] Web app on production domain (`https://dadiary.vn`) with valid cert
- [ ] `NEXT_PUBLIC_API_URL` points at the production API host
- [ ] CORS / allowed origins reviewed for production traffic
- [ ] Health check: `GET /api/v1/health` → ok

## 4. Rate limit + security headers

- [ ] AI / expensive routes still behind JWT + per-user rate limiters
  (`internal/middleware/ratelimit.go`)
- [ ] Edge / reverse proxy rate limits enabled for public routes
  (especially `POST /payment/sepay/webhook` and `/auth/*`)
- [ ] Security headers at edge or app (recommended):
  - `Strict-Transport-Security`
  - `X-Content-Type-Options: nosniff`
  - `X-Frame-Options: DENY` (or CSP `frame-ancestors`)
  - `Referrer-Policy: strict-origin-when-cross-origin`
- [ ] Panic recovery + request IDs enabled (`middleware.RegisterDefault`)
- [ ] Webhook auth: invalid `X-Secret-Key` must not mutate plans (expect 401 + alert)

## 5. Backup DB

- [ ] Automated Postgres backups enabled (Railway backup / pg_dump cron / managed PITR)
- [ ] Restore drill documented (who runs it, RPO/RTO)
- [ ] Confirm tables exist: `payment_orders`, `subscriptions`, `plan_change_logs`,
      `payment_ops_events` (migration `009` or AutoMigrate)
- [ ] Snapshot taken immediately before first live checkout

## 6. Monitoring alerts enabled

- [ ] `DADIARY_ALERT_WEBHOOK_URL` (Slack) and/or Telegram bot+chat configured
- [ ] Alert sink received a test event (restart + intentional bad IPN secret →
      `SePay webhook: signature_invalid`)
- [ ] Fail-rate monitor active (fail rate > 10% / hour or webhook errors > 5 / hour)
- [ ] `PlanExpiryJob` wired with same alerter (job fail or downgrade > 20 users)
- [ ] After deploy, confirm billing reconcile closed leftover `subscriptions.status='active'`
      rows with `period_ends_at` in the past (see [`BILLING-RECONCILE.md`](./BILLING-RECONCILE.md))
- [ ] After deploy, leftover `payment_orders.status='pending'` older than 72h should
      move to `expired` (boot + daily job; see [`RETENTION-AND-PENDING-ORDERS.md`](./RETENTION-AND-PENDING-ORDERS.md))
- [ ] Frontend can poll `GET /api/v1/me/check-in-reminder` for D0/D1 in-app nudges
- [ ] Email sign-in and password-reset codes use the same `RESEND_API_KEY` +
      `EMAIL_FROM`; check `GET /api/v1/auth/methods` after deploy (see
      [`AUTH-EMAIL-CODES.md`](./AUTH-EMAIL-CODES.md))
- [ ] Optional re-engagement: `RESEND_API_KEY` + `EMAIL_FROM` on Railway backend
      (also `DADIARY_PUBLIC_API_URL` for unsubscribe links). Missing ESP is a
      logged no-op — do not invent keys. VAPID already enables evening + D0/D1
      typed push (`d0_reminder` / `d1_reminder`; receipts prevent a second
      `daily_reminder` the same VN day).
- [ ] Admin metrics reachable (admin JWT):
  ```
  GET /api/v1/admin/metrics/payment
  GET /api/v1/admin/funnel-stats
  ```
  Expect payment: `today_payments`, `success_rate`, `total_revenue`, `failed_count`,
  `webhook_errors_last_24h`, `active_premium_count`, `upcoming_expiries`
  Expect funnel: `signed_up_1d` / `signed_up_7d`, `skin_check_users_*`,
  `d0_checkin_users`, `d1_checkin_users` + `d1_eligible_users`, `paid_orders_7d`,
  `paywall_views_1d` / `paywall_views_7d` / `paywall_views` (never `null`;
  see [`FUNNEL-STATS.md`](./FUNNEL-STATS.md))

## 7. Smoke test production

Run with a **small real payment** (or SePay production test path if offered):

- [ ] Logged-in user → Pricing → checkout → SePay → return `/payment/success`
- [ ] `GET /me` shows paid `plan_tier` + expiry
- [ ] `payment_orders.status = paid` for the invoice
- [ ] IPN log line `payment: fulfill success` present
- [ ] Cancel flow: `POST /subscription/cancel` → access until period end
- [ ] Admin metrics reflects the paid order / revenue
- [ ] Bad IPN secret produces Error log + ops alert (no plan change)
- [ ] Frontend EN/VI success & error pages load on production domain

## Sign-off

| Role | Name | Date | Notes |
|------|------|------|-------|
| Backend | | | |
| Product / Ops | | | |

When all boxes above are checked, the stack is ready for live Premium checkout.
