CREATE TABLE budgets (
    owner_id    uuid   NOT NULL,
    month       date   NOT NULL,
    category    text   NOT NULL,
    limit_cents bigint NOT NULL CHECK (limit_cents > 0),
    PRIMARY KEY (owner_id, month, category)
);
