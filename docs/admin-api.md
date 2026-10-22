# gRouter management API

The server-to-server API lives at `/api/admin`. It accepts two credentials:

- **A "User management" API key (recommended).** An administrator creates it in
  the console under API Keys → Key type → User management. Give each integration
  (for example a ShipAny site) its own key, so it can be named, disabled or
  deleted without a restart. The key works only while its owner is an active
  administrator. It cannot call models or the account API, and it cannot be
  created through this API.
- **The static `admin.token`.** Configure it in `env.toml` under `[admin]`, or set
  `GROUTER_ADMIN_TOKEN` (takes precedence, including an empty value). Generate it
  with `openssl rand -hex 32`; changing it needs a restart. Empty/unset disables
  only this token, not user-management keys.

`admin.key` remains the initial dashboard password; dashboard sessions and
model or account-management API keys are not management credentials.

Every request requires `Authorization: Bearer <key or token>`. Either has full
access to the operations below. Use it only from trusted backend code over HTTPS.
The existing dashboard `/api/users` and `/api/apikeys` routes remain session based.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/admin/users` | List users; optional exact `?username=` lookup |
| POST | `/api/admin/users` | Create a regular user and wallet |
| GET | `/api/admin/users/:id/apikeys` | List the user's keys |
| POST | `/api/admin/users/:id/apikeys` | Generate or import a key for this user |
| PUT | `/api/admin/users/:id/apikeys/:key_id` | Edit name, status, spending cap or expiry |
| DELETE | `/api/admin/users/:id/apikeys/:key_id` | Revoke/delete a key |
| POST | `/api/admin/users/:id/credit` | Credit the user's USD wallet |
| GET | `/api/admin/users/:id/wallet` | Read wallet and transaction history |
| GET | `/api/admin/users/:id` | Read one user, including its group |
| PATCH | `/api/admin/users/:id` | Change `user_group_id` and/or `status` (1 enabled, 0 disabled) |
| GET | `/api/admin/users/:id/logs` | The user's call logs, newest first (`limit` ≤ 200, `offset`) |
| GET | `/api/admin/users/:id/logs/:log_id` | One of the user's calls |
| GET | `/api/admin/users/:id/usage` | Charged usage per model over the last `days` (default 30, max 366) |
| GET | `/api/admin/users/:id/models` | Routes the user may call, with prices after their group multiplier |

Successful create/read/update responses use `{"data": ...}`. Delete returns 204.
Errors use `{"error":"..."}` with 400 (validation), 401 (authentication),
404 (missing user/key), 409 (duplicate username/key or conflicting credit retry),
or 500 (internal failure). Keys cannot be edited/deleted via another user's path.

## Create a user

```sh
curl "$GROUTER_URL/api/admin/users" \
  -H "Authorization: Bearer $GROUTER_ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"username":"customer_123","password":"a-long-random-password"}'
```

Usernames are 2–64 letters/numbers/dots/underscores/hyphens, starting with a
letter or number, normalized to lowercase. Passwords are 6–72 characters
(subject to bcrypt's 72-byte limit). Optional `user_group_id` assigns an existing
group. New users are never administrators: `"is_admin": true` is rejected with 403, because only an administrator in the console can create or promote another. Use the returned `data.id` below.
A repeated username returns 409; it does not reset the existing account.

## Set an API key

```sh
curl "$GROUTER_URL/api/admin/users/$USER_ID/apikeys" \
  -H "Authorization: Bearer $GROUTER_ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"production","limit_micro_usd":10000000}'
```

The server generates `data.key`. To import a caller-generated key, supply `key`:
`sk-` (or legacy `sk_`) followed by 32–128 letters, digits, underscores or hyphens. Generate it with
cryptographically secure randomness. Existing keys cannot be assigned twice,
even to different users or with encryption enabled. Creating keys is not
idempotent: inspect the list after an uncertain response before creating again.
Keys use the existing encryption-at-rest configuration and relay authentication.

`limit_micro_usd` is a lifetime spending cap (0 = unlimited), not a wallet top-up.
`expired_at` optionally sets a future RFC 3339 timestamp. PUT accepts optional
`name`, `status` (0 disabled / 1 enabled), `limit_micro_usd`, `expired_at` or
`clear_expiration: true`. A key's value and owner are immutable; create a new key
and revoke the previous one to rotate it.

## Credit a wallet

```sh
curl "$GROUTER_URL/api/admin/users/$USER_ID/credit" \
  -H "Authorization: Bearer $GROUTER_ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: payment-order-123' \
  -d '{"amount_micro_usd":10000000,"note":"payment-order-123"}'
```

Amounts are positive integer micro-USD: **1 USD = 1,000,000 micro-USD**. This
example adds $10. This operation grants wallet balance; it does not collect money
from a payment provider. `note` is optional, at most 255 characters.

`Idempotency-Key` is required, 1–128 characters with no surrounding whitespace.
Use a stable payment/order ID, and reuse it on retries. Keys are scoped to the
user and retained in the wallet ledger. The same key, amount and trimmed note
credits once, including concurrent requests. Reusing it with a different amount
or note returns 409. Balance and ledger commit together; overflow is rejected.
Retries return the current wallet balance, which can include later transactions.

## Manage a user

```sh
# Move a customer to another group, or disable them
curl -X PATCH "$GROUTER_URL/api/admin/users/$USER_ID" \
  -H "Authorization: Bearer $GROUTER_ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"user_group_id":2}'
curl -X PATCH "$GROUTER_URL/api/admin/users/$USER_ID" \
  -H "Authorization: Bearer $GROUTER_ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"status":0}'
```

Every user belongs to a group, so `user_group_id` cannot be null. Disabling a
user ends their sign-in sessions and their API keys stop authenticating at once;
re-enabling restores both. Omitted fields are left unchanged.

## Usage, logs and the model catalog

```sh
curl "$GROUTER_URL/api/admin/users/$USER_ID/usage?days=30" -H "Authorization: Bearer $GROUTER_ADMIN_TOKEN"
curl "$GROUTER_URL/api/admin/users/$USER_ID/logs?limit=50" -H "Authorization: Bearer $GROUTER_ADMIN_TOKEN"
curl "$GROUTER_URL/api/admin/users/$USER_ID/models" -H "Authorization: Bearer $GROUTER_ADMIN_TOKEN"
```

`usage` totals requests, successes, tokens and `charged_micro_usd` — what the
user paid, after their group multiplier — overall and per model. `models`
answers exactly as the user's own catalog would: only routes their group
allows, priced for them.

Call logs are the operator's full records and include provider names,
upstream models and provider cost. Show customers only the fields they should
see (model, tokens, duration, `charged_micro_usd`, `request_id`).

## Verification

```sh
go test ./api -run TestAdminTokenAuthentication
GROUTER_TEST_DATABASE_URL='host=127.0.0.1 port=5432 user=postgres dbname=grouter_test sslmode=disable' \
  go test -race ./api -run TestAdmin -count=1
```

The integration test creates and drops its own schema in the supplied test
database. It covers user/key management, encrypted duplicate-key rejection,
validation, wallet rollback, concurrent retries and concurrent distinct credits.
