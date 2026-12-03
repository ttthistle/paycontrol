CREATE TABLE users (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    reminders_enabled boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE TABLE clients (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    contacts text NOT NULL DEFAULT '' CHECK (char_length(contacts) <= 500),
    archived_at timestamptz,
    UNIQUE (user_id, id)
);

CREATE TABLE obligations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id),
    client_id bigint NOT NULL,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 160),
    amount_minor bigint NOT NULL CHECK (amount_minor BETWEEN 1 AND 1000000000000),
    due_date date NOT NULL,
    currency text NOT NULL DEFAULT 'RUB' CHECK (currency = 'RUB'),
    archived_at timestamptz,
    FOREIGN KEY (user_id, client_id) REFERENCES clients(user_id, id)
);
CREATE INDEX obligations_user_due_idx ON obligations (user_id, due_date, id);

CREATE TABLE payments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    obligation_id bigint NOT NULL REFERENCES obligations(id),
    amount_minor bigint NOT NULL CHECK (amount_minor BETWEEN 1 AND 1000000000000),
    paid_at timestamptz NOT NULL DEFAULT now(),
    idempotency_key text,
    UNIQUE (obligation_id, idempotency_key)
);
CREATE INDEX payments_obligation_idx ON payments (obligation_id, id);

CREATE TABLE reminders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    obligation_id bigint NOT NULL REFERENCES obligations(id),
    due_date date NOT NULL,
    type text NOT NULL CHECK (type IN ('before_due', 'overdue')),
    scheduled_at timestamptz NOT NULL,
    next_attempt_at timestamptz NOT NULL,
    status text NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'sending', 'sent', 'failed', 'uncertain', 'skipped')),
    delivery_mode text CHECK (delivery_mode IN ('log', 'smtp')),
    attempts integer NOT NULL DEFAULT 0,
    claimed_at timestamptz,
    sent_at timestamptz,
    UNIQUE (obligation_id, due_date, type)
);
CREATE INDEX reminders_pending_idx ON reminders (next_attempt_at, id) WHERE status = 'pending';
