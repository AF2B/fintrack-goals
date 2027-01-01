-- Every key starts with the owner: no query can reach the data of someone else.
CREATE TABLE goals (
    owner_id      uuid   NOT NULL,
    id            uuid   NOT NULL DEFAULT uuidv7(),
    name          text   NOT NULL CHECK (name <> ''),
    kind          text   NOT NULL CHECK (kind IN ('reserva', 'compra', 'divida', 'investimento')),
    target_cents  bigint NOT NULL CHECK (target_cents > 0),
    saved_cents   bigint NOT NULL CHECK (saved_cents >= 0),
    monthly_cents bigint NOT NULL CHECK (monthly_cents >= 0),
    deadline      date,
    created_on    date   NOT NULL,
    PRIMARY KEY (owner_id, id)
);

-- The caller chooses the ID of a contribution, so that a repeated request
-- never counts twice.
CREATE TABLE contributions (
    owner_id     uuid   NOT NULL,
    goal_id      uuid   NOT NULL,
    id           uuid   NOT NULL,
    amount_cents bigint NOT NULL CHECK (amount_cents > 0),
    made_on      date   NOT NULL,
    PRIMARY KEY (owner_id, goal_id, id),
    FOREIGN KEY (owner_id, goal_id) REFERENCES goals (owner_id, id) ON DELETE CASCADE
);
