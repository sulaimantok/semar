-- OIDC external identity bindings (ADR-0009). Maps (issuer, subject) to a
-- dedicated SEMAR user without auto-linking existing local usernames.

-- +goose Up
CREATE TABLE oidc_identities (
    issuer       text NOT NULL,
    subject      text NOT NULL,
    user_id      uuid NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    email        text NOT NULL DEFAULT '',
    display_name text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (issuer, subject)
);

-- +goose Down
DROP TABLE oidc_identities;
