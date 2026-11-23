-- Ask the BoE questions + Help FAQs, and one-vote-per-user upvotes.

-- Ask the BoE questions and Help FAQs share one table, split by kind.
CREATE TABLE questions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind        TEXT        NOT NULL CHECK (kind IN ('askboe','help')),
    question    TEXT        NOT NULL,
    answer      TEXT        NOT NULL DEFAULT '',
    answered_by TEXT        NOT NULL DEFAULT '',
    answered_at TIMESTAMPTZ,
    author_id   UUID REFERENCES users(id),
    upvotes     INTEGER     NOT NULL DEFAULT 0 CHECK (upvotes >= 0), -- denormalised counter
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);
CREATE INDEX questions_kind_idx ON questions (kind, created_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE question_upvotes (
    question_id UUID        NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
    user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (question_id, user_id) -- one vote per user, enforced by the DB
);
