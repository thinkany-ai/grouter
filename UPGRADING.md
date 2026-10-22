# Upgrading

## 2026-10-12 — Admin token API

- New opt-in `/api/admin` endpoints create users, manage their API keys and credit
  their USD wallets. Configure `admin.token` or `GROUTER_ADMIN_TOKEN` and restart.
  The existing administrator password is not an API token. See
  [management API examples](docs/admin-api.md).
- `wallet_transactions` gains nullable `credit_request_key varchar(64)` with a
  unique index. Existing rows remain NULL. The existing startup AutoMigrate
  creates this additive column/index; no balances or historical rows change.
  Review/apply the following on production before deploying if migrations are
  managed separately:

  ```sql
  ALTER TABLE wallet_transactions ADD COLUMN IF NOT EXISTS credit_request_key varchar(64);
  CREATE UNIQUE INDEX IF NOT EXISTS idx_wallet_transactions_credit_request_key
    ON wallet_transactions (credit_request_key);
  ```

- Admin token credits require `Idempotency-Key`; session-based dashboard credits
  keep their existing request shape. All credits now reject non-positive amounts
  and signed-integer balance overflow. Duplicate imported API keys are rejected
  across users even when encryption at rest is enabled.
