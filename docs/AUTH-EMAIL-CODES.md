# Email codes: passwordless login and password reset

A 6-digit code is emailed for either flow. No magic links, so it works inside
in-app browsers. Existing password register and login are unchanged.

## Configuration

| Env | Required | Meaning |
|-----|----------|---------|
| `RESEND_API_KEY` / `DADIARY_RESEND_API_KEY` | yes | Resend API key |
| `EMAIL_FROM` / `DADIARY_EMAIL_FROM` | yes | Verified sender |
| `DADIARY_AUTH_EMAIL_DAILY_CAP` | no | Most code emails in any 24 hours. Default 50 |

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

`locale` is optional: `vi` (default) or `en`. 200 for every well-formed address,
with or without an account:

```json
{"success":true,"data":{"expires_in":600,"resend_after":60},"message":"code_requested"}
```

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
sign in; call `/auth/login` next.

### Errors

| HTTP | `error.code` | When |
|------|--------------|------|
| 400 | `invalid_json` | Body is not JSON |
| 400 | `invalid_email` | Address is malformed |
| 400 | `invalid_code` | Wrong, expired, used, replaced, or no code |
| 400 | `invalid_password` | Under 8 characters after trimming, or over 72 bytes. The code is not spent |
| 429 | `code_attempts_exceeded` | Five wrong guesses. Request a new code |
| 429 | `code_cooldown` | Same address and flow within 60 seconds |
| 429 | `code_rate_limited` | Per-address or per-IP limit |
| 429 | `code_daily_limit` | The service-wide cap is used up. Password login still works |
| 503 | `email_code_unavailable` | Email is not configured |
| 503 | `database_unavailable` | Database error |

`code_cooldown`, `code_rate_limited` and `code_daily_limit` carry
`error.retry_after_seconds` and a `Retry-After` header.

## Limits

| Limit | Value |
|-------|-------|
| Code lifetime | 10 minutes |
| Wrong guesses per code | 5 |
| Resend cooldown, per address and flow | 60 seconds |
| Requests per address, both flows | 5 per hour, 10 per 24 hours |
| Requests per IP (IPv6 per /64) | 15 per hour, 40 per 24 hours |
| Code submissions per IP | 30 per 15 minutes |
| Code emails, whole service | 50 per 24 hours (env override) |

All are stored in Postgres and survive restarts.

## Behaviour

- Only active password (`local`) accounts get a code. Accounts in
  `DADIARY_ADMIN_EMAILS` or `DADIARY_SKIN_REVIEW_EMAILS` do not, and answer the
  same as an unknown address. Neither flow creates an account.
- The request answers before the account lookup, so timing does not depend on
  whether the address exists.
- One live code per address and flow; a new request replaces it.
- Codes are stored as an HMAC keyed from `DADIARY_JWT_SECRET` and are not logged.
- A password reset revokes every refresh session and rejects access tokens
  issued before it. A lobby WebSocket already open stays open until it
  disconnects, and signed media URLs stay valid until they expire.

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

Do not register an address listed in the admin or skin-review variables: it
gets no code by design.
