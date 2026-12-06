-- 008: 浏览器会话（第一方 Web 登录）。明文会话凭证只出现在 Set-Cookie，库内只存 sha256。
ALTER TABLE auth_users ADD COLUMN IF NOT EXISTS password_hash bytea;

CREATE TABLE IF NOT EXISTS auth_sessions (
  token_hash bytea PRIMARY KEY,
  user_id text NOT NULL REFERENCES auth_users(user_id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS auth_sessions_expiry_idx ON auth_sessions (expires_at);

-- ledger_app 是只读语义层角色，不能读会话表或口令哈希。
REVOKE ALL ON auth_sessions FROM ledger_app;
