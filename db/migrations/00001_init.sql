-- +goose Up
-- +goose StatementBegin
CREATE TYPE platform AS ENUM ('ios', 'android');
CREATE TYPE moment_type AS ENUM ('photo', 'drawing', 'note');

CREATE TABLE pairs (
    id           UUID PRIMARY KEY,
    user_a_id    UUID NOT NULL,
    user_b_id    UUID NOT NULL,
    started_on   DATE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (user_a_id < user_b_id)
);

CREATE TABLE users (
    id            UUID PRIMARY KEY,
    name          TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 30),
    avatar_key    TEXT,
    token_hash    BYTEA NOT NULL UNIQUE,
    invite_code   TEXT UNIQUE,
    pair_id       UUID REFERENCES pairs(id) ON DELETE SET NULL,
    platform      platform NOT NULL,
    push_token    TEXT,
    timezone      TEXT NOT NULL DEFAULT 'UTC',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_users_pair_id ON users(pair_id) WHERE pair_id IS NOT NULL;
CREATE INDEX idx_users_inactive_unpaired ON users(last_seen_at) WHERE pair_id IS NULL;

CREATE TABLE pair_requests (
    id            UUID PRIMARY KEY,
    requester_id  UUID NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    owner_id      UUID NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    code          TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at    TIMESTAMPTZ NOT NULL,
    CHECK (requester_id <> owner_id)
);

CREATE INDEX idx_pair_requests_expires_at ON pair_requests(expires_at);

CREATE TABLE moments (
    id          UUID PRIMARY KEY,
    pair_id     UUID NOT NULL REFERENCES pairs(id) ON DELETE CASCADE,
    sender_id   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type        moment_type NOT NULL,
    source      TEXT CHECK (source IS NULL OR source IN ('gallery', 'camera')),
    image_key   TEXT,
    thumb_key   TEXT,
    width       INT,
    height      INT,
    text        TEXT CHECK (text IS NULL OR char_length(text) <= 150),
    bg_color    TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (pair_id, sender_id)
);

CREATE TABLE reactions (
    moment_id   UUID PRIMARY KEY REFERENCES moments(id) ON DELETE CASCADE,
    reactor_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    emoji       TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE moods (
    user_id     UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    emoji       TEXT NOT NULL,
    text        TEXT CHECK (text IS NULL OR char_length(text) <= 40),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS moods;
DROP TABLE IF EXISTS reactions;
DROP TABLE IF EXISTS moments;
DROP TABLE IF EXISTS pair_requests;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS pairs;
DROP TYPE IF EXISTS moment_type;
DROP TYPE IF EXISTS platform;
-- +goose StatementEnd
