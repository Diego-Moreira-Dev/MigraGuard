CREATE TABLE event (
    id bigint PRIMARY KEY,
    kind text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    deleted_at timestamptz
);

CREATE INDEX ON event (kind);
CREATE INDEX ON event (kind);
CREATE INDEX event_created_desc ON event (created_at DESC);
CREATE INDEX ON event (created_at ASC NULLS FIRST, id DESC NULLS LAST);
CREATE UNIQUE INDEX ON event (lower(kind), (payload ->> 'source')) WHERE deleted_at IS NULL;
CREATE INDEX ON event USING gin (payload);
CREATE INDEX ON event USING brin (created_at);
CREATE INDEX IF NOT EXISTS event_kind_hash ON event USING hash (kind);
