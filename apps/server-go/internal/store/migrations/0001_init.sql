-- Schema đầu tiên của server-go.
-- Nếu DB đang chứa bảng users cũ của server/ (khoá chính là uid thẻ) thì đổi tên
-- thành legacy_users và chuyển dữ liệu sang bảng mới, không xoá gì.
DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'uid'
  ) THEN
    ALTER TABLE users RENAME TO legacy_users;
  END IF;
END $$;

CREATE TABLE users (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  full_name     TEXT NOT NULL,
  email         TEXT NOT NULL,
  phone         TEXT NOT NULL DEFAULT '',
  role          TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'user')),
  password_hash TEXT NOT NULL DEFAULT '',
  active        BOOLEAN NOT NULL DEFAULT TRUE,
  face_enrolled BOOLEAN NOT NULL DEFAULT FALSE,
  face_samples  INT NOT NULL DEFAULT 0,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX users_email_key ON users (lower(email));

CREATE TABLE cards (
  uid         TEXT PRIMARY KEY,
  user_id     UUID REFERENCES users (id) ON DELETE SET NULL,
  status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'disabled')),
  device_id   TEXT NOT NULL DEFAULT '',
  scanned_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  assigned_at TIMESTAMPTZ,
  CONSTRAINT cards_assigned_check CHECK (status = 'pending' OR user_id IS NOT NULL)
);
CREATE INDEX cards_user_id_idx ON cards (user_id);

CREATE TABLE access_logs (
  id         BIGSERIAL PRIMARY KEY,
  device_id  TEXT NOT NULL DEFAULT '',
  card_uid   TEXT NOT NULL DEFAULT '',
  user_id    UUID REFERENCES users (id) ON DELETE SET NULL,
  method     TEXT NOT NULL CHECK (method IN ('card', 'face', 'otp', 'offline')),
  result     TEXT NOT NULL CHECK (result IN ('granted', 'denied')),
  reason     TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX access_logs_created_at_idx ON access_logs (created_at DESC);
CREATE INDEX access_logs_user_idx ON access_logs (user_id, created_at DESC);

CREATE TABLE sessions (
  token_hash     TEXT PRIMARY KEY,
  user_id        UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  expires_at     TIMESTAMPTZ NOT NULL,
  elevated_until TIMESTAMPTZ
);
CREATE INDEX sessions_user_idx ON sessions (user_id);

-- Dữ liệu cũ: thẻ có email -> tạo user (chưa có mật khẩu) + thẻ active; thẻ không email -> pending.
DO $$
BEGIN
  IF to_regclass('legacy_users') IS NOT NULL THEN
    INSERT INTO users (full_name, email)
    SELECT DISTINCT ON (lower(email)) split_part(email, '@', 1), email
    FROM legacy_users
    WHERE email <> ''
    ORDER BY lower(email)
    ON CONFLICT DO NOTHING;

    INSERT INTO cards (uid, user_id, status, scanned_at, assigned_at)
    SELECT l.uid, u.id,
           CASE WHEN u.id IS NULL THEN 'pending' ELSE 'active' END,
           l.created_at,
           CASE WHEN u.id IS NULL THEN NULL ELSE l.updated_at END
    FROM legacy_users l
    LEFT JOIN users u ON l.email <> '' AND lower(u.email) = lower(l.email)
    ON CONFLICT DO NOTHING;
  END IF;
END $$;
