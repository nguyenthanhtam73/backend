# Email codes: passwordless login and password reset

A 6-digit code is emailed for either flow. No magic links, so it works inside
in-app browsers. The paths and bodies of password register and login are
unchanged.

## Configuration

| Env | Required | Meaning |
|-----|----------|---------|
| `RESEND_API_KEY` / `DADIARY_RESEND_API_KEY` | yes | Resend API key |
| `EMAIL_FROM` / `DADIARY_EMAIL_FROM` | yes | Verified sender |
| `DADIARY_AUTH_EMAIL_DAILY_CAP` | no | Most code emails in any 24 hours. Default 20 |

Without both Resend values the feature is off: `GET /api/v1/auth/methods`
reports it and the four POST routes answer 503 `email_code_unavailable`.

## API

All paths are under `/api/v1`. Bodies are JSON. Success is
`{"success":true,"data":…,"message":…}`; errors are
`{"success":false,"error":{"code":…,"message":…}}`. Messages are Vietnamese.

### `GET /auth/methods`

```json
{"success":true,"data":{"password":true,"email_code":true,"password_reset":true,"code_length":6,"code_ttl_seconds":600,"resend_cooldown_seconds":60}}
```

### `POST /auth/email-code/request` and `POST /auth/password-reset/request`

```json
{"email":"an@example.com","locale":"vi"}
```

`locale` is optional: `vi` (default) or `en`. A well-formed address within the
limits gets the same 200 with or without an account:

```json
{"success":true,"data":{"expires_in":600,"resend_after":60},"message":"code_requested"}
```

200 means the request was accepted, not that an email was sent. See
[Accepted but not sent](#accepted-but-not-sent).

### `POST /auth/email-code/login`

```json
{"email":"an@example.com","code":"048213","client":"web"}
```

`client` and the `X-DaDiary-Client` header work as on `/auth/login`. 200 is the
same as password login: `data.tokens`, `data.user`, the access cookie, message
`logged_in`.

### `POST /auth/password-reset/confirm`

```json
{"email":"an@example.com","code":"048213","new_password":"at-least-8"}
```

200 `{"data":{"password_reset":true},"message":"password_reset"}`. It does not
sign in; call `/auth/login` next. That works immediately.

### Errors

| HTTP | `error.code` | When |
|------|--------------|------|
| 400 | `invalid_json` | Body is not JSON |
| 400 | `invalid_email` | Address is malformed |
| 400 | `invalid_code` | Wrong, expired, used, replaced, or no code |
| 400 | `invalid_password` | Under 8 characters after trimming, or over 72 bytes. The code is not spent |
| 429 | `code_attempts_exceeded` | Five wrong codes for this address and flow since its last code request, within 10 minutes. Same with or without an account |
| 429 | `code_cooldown` | Same address and flow within 60 seconds |
| 429 | `code_rate_limited` | Per-IP limit. The per-address limits are silent |
| 429 | `code_daily_limit` | The daily cap for this flow is used up. Login can run out while reset still works. Password login still works |
| 503 | `email_code_unavailable` | Email is not configured |
| 503 | `database_unavailable` | Database error |

`code_cooldown`, `code_rate_limited` and `code_daily_limit` carry
`error.retry_after_seconds` and a `Retry-After` header.

## Limits

| Limit | Value |
|-------|-------|
| Code lifetime | 10 minutes |
| Wrong guesses | 5 per emailed code, and 5 per address and flow after each request |
| Resend cooldown, per address and flow | 60 seconds |
| Code emails per address, both flows | 5 per hour, 10 per 24 hours. Over this: accepted, not sent |
| Requests per IP (IPv6 per /64) | 15 per hour, 40 per 24 hours |
| Code submissions per IP | 30 per 15 minutes |

All are stored in Postgres and survive restarts.

### Daily cap on code emails

Registration is open and does not verify addresses, so no one group may use the
whole cap. All windows are rolling 24 hours; shares round down, with a floor of 1.

| Limit | Share | At the default 20 | When full |
|-------|-------|-------------------|-----------|
| All code emails | 100% | 20 | 429 `code_daily_limit` |
| Login codes | 40% (the other 60% is only for reset) | 8 | 429 `code_daily_limit` |
| Caused by one IP | 25% | 5 | accepted, not sent |
| To one account under 24 hours old | fixed | 3 | accepted, not sent |
| To all accounts under 24 hours old together | 40% | 8 | accepted, not sent |

A slot of the cap is taken when the request is accepted and given back if no send
is attempted, so an accepted request is never dropped for the total or login
limit. A failed send keeps its slot.

### Accepted but not sent

These answer the normal 200, because saying otherwise would reveal whether the
account exists or how old it is:

- no account, an inactive or non-password account, or an admin or skin reviewer;
- the per-address, per-IP or new-account limits above;
- an address Resend has already rejected as invalid on a reminder
  (`email_reminder_suppressed_at` with fewer than 3 failures). Unsubscribes and
  suppressions built from other 4xx errors do not count;
- Resend refused or failed the send.

In all of these the previous code keeps working until it expires. A real user
behind a busy carrier IP can hit the per-IP limit; password login still works for
them.

### Why the per-address limits are silent

They count only emails Resend accepted, so a request that sends nothing does not
use them up. Only real accounts are sent email, so a visible per-address 429
would show which addresses are registered. The cost is that a user over the limit
is not told.

- Load: requests for one address are bounded by the cooldown and the per-IP
  request limits. A dropped request costs a few queries and no email. A failed
  send keeps its cap slot and IP count, so a failing Resend is tried for at most
  the daily cap.
- What still leaks: the daily cap, the per-IP share and the new-account total
  count only real sends. Someone requesting codes for their own accounts could
  infer that another request sent an email, from where their own stop arriving.
  `/auth/register` already answers `email_taken`.

## Behaviour

- Only active password (`local`) accounts get a code. Accounts in
  `DADIARY_ADMIN_EMAILS` or `DADIARY_SKIN_REVIEW_EMAILS` do not. Neither flow
  creates an account.
- The request answers before the account lookup, so timing does not depend on
  whether the address exists.
- One live code per address and flow. It is replaced only when Resend accepts the
  new email, and no code is stored for an address that is sent nothing. A code
  expires 10 minutes after the request that created it.
- If the connection to Resend drops after it accepted an email, the send counts
  as failed: the code in that email does not work and the previous one does.
- Codes are stored as an HMAC keyed from `DADIARY_JWT_SECRET` and are not logged.
- A password reset revokes every refresh session and raises
  `users.password_version`. Access and refresh tokens carry that number (`pwv`)
  and are rejected once it moves, including ones issued in the same second. A
  lobby WebSocket already open stays open until it disconnects, and signed media
  URLs stay valid until they expire.

## Resend quota and rate limits

The same Resend account sends reminder email.

- A 429 rate limit is retried up to twice, waiting `Retry-After` (at least 1s,
  then 2s). A wait over 10s, or past the request's deadline, is not attempted.
  Daily and monthly quota errors are not retried. This covers reminders too.
- At most once an hour per process, a send logs `email: resend quota headers`
  with `daily_present`, `daily_used` and `monthly_used`. Resend
  [documents](https://resend.com/docs/api-reference/rate-limit) that
  `x-resend-daily-quota` is sent only to Free plan accounts.

## Logs to watch

| Message | Meaning |
|---------|---------|
| `auth email code: half of daily cap used` | Warning, at most once a day per process |
| `auth email code: daily cap reached, request refused` | A request got `code_daily_limit` |
| `auth email code: send limit reached, not sent` | `limit` is `ip`, `address`, `new_account` or `new_account_pool` |
| `auth email code: send failed` | Resend refused or failed the send |
| `auth email code: sent code could not be stored` | Database error after a send. The emailed code will not work |

## Client IP

The per-IP limits use `X-Real-IP` (`internal/middleware/clientip.go`).

- Tested on `api.dadiary.vn` on 2026-12-29 from one non-Cloudflare IPv4 source:
  forged `X-Real-IP` values, including duplicate and lower-case copies, and a
  forged `CF-Connecting-IP` all landed in the caller's own rate-limit bucket.
  Railway's edge replaced them.
- Not tested: an IPv6 source, or a source inside Cloudflare's ranges. Railway's
  [support answers](https://station.railway.com/questions/how-should-an-http-service-verify-railwa-6ba6f7aa)
  say a request from those ranges has its `CF-Connecting-IP` copied into
  `X-Real-IP`. To check, repeat the test from a Cloudflare Worker or WARP and
  see whether changing that header changes `X-RateLimit-Remaining` buckets.
- Callers on Railway's private network skip the edge and can send any value. The
  service has no TCP proxy, so only services in the same project can do this.

## Real delivery test

Run the API with a real `RESEND_API_KEY` and `EMAIL_FROM` against a scratch
database, register an account with an inbox you own, then:

```bash
API=http://localhost:8080/api/v1
curl -s $API/auth/methods
curl -s -X POST $API/auth/email-code/request -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com"}'
curl -s -X POST $API/auth/email-code/login -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","code":"<code from the email>"}'
curl -s -X POST $API/auth/password-reset/request -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","locale":"en"}'
curl -s -X POST $API/auth/password-reset/confirm -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","code":"<code from the email>","new_password":"new-password-1"}'
```

A new account gets 3 code emails in its first 24 hours, enough for the commands
above with one to spare. Do not register an address listed in the admin or
skin-review variables: it gets no code by design.
