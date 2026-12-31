-- The key that the client gave to the request that created the goal: sending it
-- again creates nothing.
ALTER TABLE goals ADD COLUMN request_id uuid;

CREATE UNIQUE INDEX goals_by_request ON goals (owner_id, request_id) WHERE request_id IS NOT NULL;
