-- Event content. All tables use soft delete (deleted_at).

CREATE TABLE news (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tag          TEXT        NOT NULL,
    title        TEXT        NOT NULL,
    body         TEXT        NOT NULL DEFAULT '',
    published_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at   TIMESTAMPTZ
);
CREATE INDEX news_published_idx ON news (published_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE rundown_days (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    label      TEXT        NOT NULL,
    day_date   DATE        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);

CREATE TABLE rundown_sessions (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    day_id     UUID        NOT NULL REFERENCES rundown_days(id),
    starts_at  TEXT        NOT NULL, -- "09.00", matches what the app shows
    title      TEXT        NOT NULL,
    location   TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);
CREATE INDEX rundown_sessions_day_idx ON rundown_sessions (day_id, starts_at) WHERE deleted_at IS NULL;

CREATE TABLE gallery_items (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    day        TEXT        NOT NULL,
    image_url  TEXT        NOT NULL,
    caption    TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);

CREATE TABLE feedback_forms (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title       TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    url         TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);

CREATE TABLE content_files (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT        NOT NULL,
    meta       TEXT        NOT NULL DEFAULT '',
    file_url   TEXT        NOT NULL,
    size_kb    INTEGER     NOT NULL DEFAULT 0 CHECK (size_kb >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);

CREATE TABLE selfie_frames (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT        NOT NULL,
    sort_order INTEGER     NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);
