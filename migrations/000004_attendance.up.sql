-- Attendance slots and check-ins.

CREATE TABLE attendance_slots (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title      TEXT        NOT NULL,
    subtitle   TEXT        NOT NULL DEFAULT '',
    sort_order INTEGER     NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);

CREATE TABLE attendance_records (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    slot_id       UUID        NOT NULL REFERENCES attendance_slots(id),
    checked_in_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    distance_m    DOUBLE PRECISION,
    UNIQUE (user_id, slot_id) -- double check-in is impossible even under a race
);
