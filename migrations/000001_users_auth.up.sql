-- Accounts, per-user settings and hashed refresh tokens.

CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT        NOT NULL,
    email         TEXT        NOT NULL,
    password_hash TEXT        NOT NULL,
    role          TEXT        NOT NULL DEFAULT 'attendee' CHECK (role IN ('attendee','admin')),
    job_title     TEXT        NOT NULL DEFAULT '',
    company       TEXT        NOT NULL DEFAULT '',
    avatar_url    TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);
-- A soft-deleted user must not block re-registering the same email.
CREATE UNIQUE INDEX users_email_uidx ON users (lower(email)) WHERE deleted_at IS NULL;

CREATE TABLE user_settings (
    user_id            UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    push_notifications BOOLEAN     NOT NULL DEFAULT true,
    dark_mode          BOOLEAN     NOT NULL DEFAULT false,
    rundown_reminder   BOOLEAN     NOT NULL DEFAULT true,
    language           TEXT        NOT NULL DEFAULT 'Indonesia',
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE refresh_tokens (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT        NOT NULL UNIQUE, -- sha256 of the token, never the token itself
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX refresh_tokens_user_idx ON refresh_tokens (user_id);
