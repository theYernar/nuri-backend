-- +goose Up
-- +goose StatementBegin
CREATE TABLE reaction_notifications (
    moment_id   UUID NOT NULL REFERENCES moments(id) ON DELETE CASCADE,
    reactor_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    emoji       TEXT NOT NULL,
    notified_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (moment_id, reactor_id, emoji)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS reaction_notifications;
-- +goose StatementEnd
