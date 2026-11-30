-- Valid for PostgreSQL, but worth a warning.
CREATE TABLE parent (id bigint PRIMARY KEY);

CREATE TABLE child (
    id integer PRIMARY KEY,
    parent_id integer NOT NULL REFERENCES parent ON DELETE SET NULL,
    tags text[10],
    code text
);

CREATE INDEX ON child (code);
CREATE INDEX child_code_again ON child (code);
CREATE UNIQUE INDEX ON child (id);
