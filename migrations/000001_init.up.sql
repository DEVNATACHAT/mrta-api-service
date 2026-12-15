-- MRTA Data Portal Operational Schema (PostgreSQL 16)
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE IF NOT EXISTS users (
  id UUID PRIMARY KEY,
  username TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '',
  department TEXT,
  org_code TEXT NOT NULL DEFAULT '',
  roles TEXT[] NOT NULL DEFAULT '{}',
  status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
  last_login_at TIMESTAMPTZ,
  synced_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS access_requests (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  requester_id UUID NOT NULL REFERENCES users(id),
  dataset_id TEXT NOT NULL,
  dataset_title TEXT NOT NULL DEFAULT '',
  classification TEXT NOT NULL DEFAULT 'internal',
  access_level TEXT NOT NULL CHECK (access_level IN ('preview', 'download')),
  purpose TEXT NOT NULL CHECK (length(purpose) BETWEEN 10 AND 1000),
  requested_duration_days INT NOT NULL DEFAULT 90 CHECK (requested_duration_days BETWEEN 1 AND 365),
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled', 'expired')),
  reviewer_id UUID REFERENCES users(id),
  review_comment TEXT,
  grant_id UUID,
  idempotency_key TEXT UNIQUE,
  reviewed_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS ix_access_requests_dataset_status ON access_requests (dataset_id, status);
CREATE INDEX IF NOT EXISTS ix_access_requests_requester ON access_requests (requester_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS ux_access_requests_pending ON access_requests (requester_id, dataset_id) WHERE status = 'pending';

CREATE TABLE IF NOT EXISTS access_grants (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id),
  dataset_id TEXT NOT NULL,
  dataset_title TEXT NOT NULL DEFAULT '',
  access_level TEXT NOT NULL CHECK (access_level IN ('preview', 'download')),
  request_id UUID REFERENCES access_requests(id),
  granted_by UUID NOT NULL REFERENCES users(id),
  granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ NOT NULL,
  revoked_at TIMESTAMPTZ,
  revoked_by UUID REFERENCES users(id)
);

CREATE INDEX IF NOT EXISTS ix_access_grants_active ON access_grants (user_id, dataset_id) WHERE revoked_at IS NULL;
CREATE INDEX IF NOT EXISTS ix_access_grants_user ON access_grants (user_id, granted_at DESC);

CREATE TABLE IF NOT EXISTS notifications (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id),
  type TEXT NOT NULL,
  title_th TEXT NOT NULL,
  title_en TEXT NOT NULL DEFAULT '',
  body_th TEXT NOT NULL DEFAULT '',
  body_en TEXT NOT NULL DEFAULT '',
  link TEXT,
  resource_type TEXT,
  resource_id TEXT,
  read_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS ix_notifications_user_unread ON notifications (user_id, created_at DESC) WHERE read_at IS NULL;
CREATE INDEX IF NOT EXISTS ix_notifications_user_created ON notifications (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS ai_sessions (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id),
  title TEXT NOT NULL DEFAULT 'แชตใหม่',
  model TEXT NOT NULL DEFAULT 'gpt-oss:20b',
  expires_at TIMESTAMPTZ NOT NULL,
  deleted_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_message_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS ix_ai_sessions_user ON ai_sessions (user_id, created_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS ai_messages (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  session_id UUID NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
  content TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'completed' CHECK (status IN ('completed', 'cancelled', 'error')),
  model TEXT,
  sources JSONB NOT NULL DEFAULT '[]'::jsonb,
  prompt_tokens INT,
  completion_tokens INT,
  latency_ms INT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS ix_ai_messages_session ON ai_messages (session_id, created_at ASC);

CREATE TABLE IF NOT EXISTS ai_usage (
  user_id UUID NOT NULL REFERENCES users(id),
  day DATE NOT NULL,
  questions INT NOT NULL DEFAULT 0,
  prompt_tokens BIGINT NOT NULL DEFAULT 0,
  completion_tokens BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, day)
);

-- Append-only audit trail (application DB role should only have INSERT + SELECT)
CREATE TABLE IF NOT EXISTS audit_logs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  occurred_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  actor_id UUID,
  actor_username TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL,
  resource_type TEXT NOT NULL,
  resource_id TEXT,
  result TEXT NOT NULL CHECK (result IN ('success', 'denied', 'error')),
  ip TEXT NOT NULL DEFAULT '',
  request_id TEXT NOT NULL DEFAULT '',
  details JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS ix_audit_time ON audit_logs (occurred_at DESC);
CREATE INDEX IF NOT EXISTS ix_audit_actor ON audit_logs (actor_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS ix_audit_resource ON audit_logs (resource_type, resource_id);

CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value JSONB NOT NULL,
  updated_by TEXT NOT NULL DEFAULT 'system',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO settings (key, value, updated_by) VALUES
  ('chatRetentionDays', '90'::jsonb, 'system'),
  ('aiDailyTokenQuota', '50000'::jsonb, 'system'),
  ('previewRowLimit', '100'::jsonb, 'system'),
  ('guestTokenTtlSeconds', '300'::jsonb, 'system'),
  ('maintenanceMode', 'false'::jsonb, 'system')
ON CONFLICT (key) DO NOTHING;
