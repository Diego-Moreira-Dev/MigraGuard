-- Error cases of the schema interpreter. Each case starts with "-- case:"
-- and declares:
--   -- want: LINE:COLUMN: text   an expected error (one line per error; the
--                                text must appear in the message)
--   -- postgres: rejects         PostgreSQL rejects the SQL as well
--   -- postgres: accepts         PostgreSQL accepts it: MigraGuard is
--   -- why: ...                  stricter on purpose, for the stated reason
--   -- postgres: varies          the answer depends on the PostgreSQL
--   -- why: ...                  version (supported: 14 to 18)
-- Line numbers are relative to the first SQL line of the case.

-- case: syntax error
-- postgres: rejects
-- want: 1:23: syntax error at or near ","
CREATE TABLE t (a int,, b int);

-- case: identifier truncated by PostgreSQL
-- postgres: accepts
-- why: PostgreSQL silently truncates the name, so the table would not be called what the file says
-- want: 1:14: is 64 bytes long
CREATE TABLE aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa (id int);

-- case: unsupported statement
-- postgres: accepts
-- why: views are not supported yet
-- want: 1:1: CREATE VIEW is not supported yet
CREATE VIEW v AS SELECT 1 AS one;

-- case: data statement
-- postgres: accepts
-- why: the desired schema describes structure, not data
-- want: 2:1: INSERT does not belong in the desired schema
CREATE TABLE t (a int);
INSERT INTO t VALUES (1);

-- case: schema not created
-- postgres: rejects
-- want: 1:14: schema "sales" does not exist
CREATE TABLE sales.t (a int);

-- case: schema created twice
-- postgres: rejects
-- want: 2:1: schema "sales" already exists
CREATE SCHEMA sales;
CREATE SCHEMA sales;

-- case: reserved schema name
-- postgres: rejects
-- want: 1:1: unacceptable schema name "pg_sales"
CREATE SCHEMA pg_sales;

-- case: table defined twice
-- postgres: rejects
-- want: 2:14: table public.t is already defined
CREATE TABLE t (a int);
CREATE TABLE t (b int);

-- case: table defined twice with IF NOT EXISTS
-- postgres: accepts
-- why: PostgreSQL keeps the first definition and ignores the second
-- want: 2:28: table public.t is already defined
CREATE TABLE t (a int);
CREATE TABLE IF NOT EXISTS t (b int);

-- case: table named like an index
-- postgres: rejects
-- want: 3:14: relation "t_a_idx" already exists
CREATE TABLE t (a int);
CREATE INDEX ON t (a);
CREATE TABLE t_a_idx (b int);

-- case: temporary table
-- postgres: accepts
-- why: temporary tables are session objects, not part of a schema
-- want: 1:24: temporary tables do not belong in the desired schema
CREATE TEMPORARY TABLE t (a int);

-- case: unlogged table
-- postgres: accepts
-- why: not supported yet
-- want: 1:23: UNLOGGED tables are not supported yet
CREATE UNLOGGED TABLE t (a int);

-- case: unsupported table clauses
-- postgres: accepts
-- why: not supported yet
-- want: 2:14: INHERITS is not supported in CREATE TABLE
-- want: 2:14: WITH (...) options is not supported in CREATE TABLE
CREATE TABLE parent (a int);
CREATE TABLE child (b int) INHERITS (parent) WITH (fillfactor = 70);

-- case: column defined twice
-- postgres: rejects
-- want: 1:24: column "a" specified more than once
CREATE TABLE t (a int, a text);

-- case: unsupported type
-- postgres: accepts
-- why: not supported yet
-- want: 1:19: type real is not supported
CREATE TABLE t (a real);

-- case: user-defined type
-- postgres: rejects
-- want: 1:19: type public.mood is not supported
CREATE TABLE t (a public.mood);

-- case: invalid type modifiers
-- postgres: rejects
-- want: 1:19: length for type character varying must be between 1 and 10485760
-- want: 1:33: NUMERIC precision 1001 must be between 1 and 1000
-- want: 1:50: type text does not accept modifiers
CREATE TABLE t (a varchar(0), b numeric(1001), c text(5));

-- case: timestamp precision above 6
-- postgres: accepts
-- why: PostgreSQL silently reduces the precision to 6
-- want: 1:19: timestamp precision must be between 0 and 6
CREATE TABLE t (a timestamp(7));

-- case: array of serial
-- postgres: rejects
-- want: 1:19: array of serial is not implemented
CREATE TABLE t (a serial[]);

-- case: qualified serial
-- postgres: rejects
-- want: 1:19: type pg_catalog.serial is not supported
CREATE TABLE t (a pg_catalog.serial);

-- case: collation
-- postgres: accepts
-- why: collations are not supported yet
-- want: 1:17: COLLATE is not supported in a column definition
CREATE TABLE t (a text COLLATE "C");

-- case: NULL and NOT NULL
-- postgres: rejects
-- want: 1:32: conflicting NULL/NOT NULL declarations for column "a"
CREATE TABLE t (a int NOT NULL NULL);

-- case: two defaults
-- postgres: rejects
-- want: 1:33: multiple default values specified for column "a"
CREATE TABLE t (a int DEFAULT 1 DEFAULT 2);

-- case: column reference in default
-- postgres: rejects
-- want: 1:38: cannot use column reference in DEFAULT expression
CREATE TABLE t (a int, b int DEFAULT a + 1);

-- case: serial with a default
-- postgres: rejects
-- want: 1:17: multiple default values specified for column "a"
CREATE TABLE t (a serial DEFAULT 1);

-- case: identity on a text column
-- postgres: rejects
-- want: 1:17: identity column type must be smallint, integer, or bigint
CREATE TABLE t (a text GENERATED ALWAYS AS IDENTITY);

-- case: identity with a default
-- postgres: rejects
-- want: 1:17: both default and identity specified for column "a"
CREATE TABLE t (a int DEFAULT 1 GENERATED ALWAYS AS IDENTITY);

-- case: identity sequence options
-- postgres: accepts
-- why: not supported yet
-- want: 1:23: identity sequence options
CREATE TABLE t (a int GENERATED ALWAYS AS IDENTITY (START WITH 10));

-- case: generated column using a generated column
-- postgres: rejects
-- want: 4:9: cannot use generated column "b" in column generation expression
CREATE TABLE t (
  a int,
  b int GENERATED ALWAYS AS (a * 2) STORED,
  c int GENERATED ALWAYS AS (b * 2) STORED
);

-- case: deferrable check
-- postgres: rejects
-- want: 1:37: misplaced DEFERRABLE clause
CREATE TABLE t (a int CHECK (a > 0) DEFERRABLE);

-- case: initially deferred but not deferrable
-- postgres: rejects
-- want: 1:45: constraint declared INITIALLY DEFERRED must be DEFERRABLE
CREATE TABLE t (a int UNIQUE NOT DEFERRABLE INITIALLY DEFERRED);

-- case: subquery in check
-- postgres: rejects
-- want: 1:32: cannot use subquery in a check constraint
CREATE TABLE t (a int CHECK (a IN (SELECT 1)));

-- case: unknown column in check
-- postgres: rejects
-- want: 1:31: column "b" does not exist in table public.t
CREATE TABLE t (a int, CHECK (b > 0));

-- case: other table in check
-- postgres: rejects
-- want: 1:31: reference to other.a is not allowed in a check constraint
CREATE TABLE t (a int, CHECK (other.a > 0));

-- case: NOT VALID check
-- postgres: accepts
-- why: NOT VALID is a migration strategy, not part of the desired state
-- want: 2:19: NOT VALID is not supported in a CHECK constraint
CREATE TABLE t (a int);
ALTER TABLE t ADD CHECK (a > 0) NOT VALID;

-- case: two primary keys
-- postgres: rejects
-- want: 1:42: multiple primary keys for table public.t are not allowed
CREATE TABLE t (a int PRIMARY KEY, b int PRIMARY KEY);

-- case: primary key on a missing column
-- postgres: rejects
-- want: 1:24: column "b" named in the primary key does not exist in table public.t
CREATE TABLE t (a int, PRIMARY KEY (b));

-- case: primary key on a NULL column
-- postgres: varies
-- why: PostgreSQL 18 rejects it, earlier versions silently ignore NULL
-- want: 1:28: conflicting NULL/NOT NULL declarations for column "a"
CREATE TABLE t (a int NULL PRIMARY KEY);

-- case: unique constraint repeating the primary key
-- postgres: accepts
-- why: PostgreSQL silently drops the redundant constraint
-- want: 1:35: UNIQUE (a) is redundant with primary key "t_pkey"
CREATE TABLE t (a int PRIMARY KEY UNIQUE);

-- case: constraint name used twice
-- postgres: rejects
-- want: 1:50: constraint "c" for table public.t already exists
CREATE TABLE t (a int CONSTRAINT c CHECK (a > 0) CONSTRAINT c CHECK (a < 9));

-- case: referenced table missing
-- postgres: rejects
-- want: 1:34: table public.other does not exist
CREATE TABLE t (a int REFERENCES other);

-- case: referenced table created later
-- postgres: rejects
-- want: 1:34: table public.later does not exist; a table must be created before it is referenced
CREATE TABLE t (a int REFERENCES later);
CREATE TABLE later (a int PRIMARY KEY);

-- case: referenced table without primary key
-- postgres: rejects
-- want: 2:34: there is no primary key for referenced table public.p
CREATE TABLE p (a int);
CREATE TABLE t (a int REFERENCES p);

-- case: referenced columns without unique constraint
-- postgres: rejects
-- want: 2:34: there is no unique constraint matching given keys for referenced table public.p
CREATE TABLE p (a int PRIMARY KEY, b int);
CREATE TABLE t (b int REFERENCES p (b));

-- case: referenced deferrable unique constraint
-- postgres: rejects
-- want: 2:34: cannot use a deferrable unique constraint for referenced table public.p
CREATE TABLE p (a int UNIQUE DEFERRABLE);
CREATE TABLE t (a int REFERENCES p (a));

-- case: foreign key column count
-- postgres: rejects
-- want: 2:24: number of referencing and referenced columns for foreign key disagree
CREATE TABLE p (a int, b int, PRIMARY KEY (a, b));
CREATE TABLE t (a int, FOREIGN KEY (a) REFERENCES p);

-- case: foreign key between incompatible types
-- postgres: rejects
-- want: 2:24: types text and integer are incompatible
CREATE TABLE p (a int PRIMARY KEY);
CREATE TABLE t (a text REFERENCES p);

-- case: MATCH PARTIAL
-- postgres: rejects
-- want: 2:36: MATCH PARTIAL not yet implemented
CREATE TABLE p (a int PRIMARY KEY);
CREATE TABLE t (a int REFERENCES p MATCH PARTIAL);

-- case: ALTER TABLE other than ADD CONSTRAINT
-- postgres: accepts
-- why: the desired schema describes final states; columns belong in CREATE TABLE
-- want: 2:13: only ALTER TABLE ... ADD CONSTRAINT is supported
CREATE TABLE t (a int);
ALTER TABLE t ADD COLUMN b int;

-- case: CREATE INDEX CONCURRENTLY
-- postgres: accepts
-- why: CONCURRENTLY is an execution strategy, decided by MigraGuard's plan
-- want: 2:30: CONCURRENTLY describes how to build an index
CREATE TABLE t (a int);
CREATE INDEX CONCURRENTLY ON t (a);

-- case: index on a missing column
-- postgres: rejects
-- want: 2:17: column "b" does not exist in table public.t
CREATE TABLE t (a int);
CREATE INDEX ON t (b);

-- case: unique hash index
-- postgres: rejects
-- want: 2:24: access method "hash" does not support unique indexes
CREATE TABLE t (a int);
CREATE UNIQUE INDEX ON t USING hash (a);

-- case: ordering on a gin index
-- postgres: rejects
-- want: 2:17: access method "gin" does not support ASC/DESC/NULLS FIRST/NULLS LAST options
CREATE TABLE t (a jsonb);
CREATE INDEX ON t USING gin (a DESC);

-- case: operator class
-- postgres: accepts
-- why: operator classes are not supported yet
-- want: 2:17: an operator class is not supported in an index key
CREATE TABLE t (a text);
CREATE INDEX ON t (a text_pattern_ops);

-- case: index name already used, with IF NOT EXISTS
-- postgres: accepts
-- why: PostgreSQL keeps the existing index and ignores the definition
-- want: 3:33: relation "i" already exists in schema "public"
CREATE TABLE t (a int, b int);
CREATE INDEX i ON t (a);
CREATE INDEX IF NOT EXISTS i ON t (b);

-- case: exclusion constraint
-- postgres: accepts
-- why: not supported yet
-- want: 1:24: EXCLUDE constraints are not supported
CREATE TABLE t (a int, EXCLUDE (a WITH =));

-- case: only comments
-- postgres: accepts
-- why: an empty desired schema would mean dropping everything
-- want: 0:0: the desired schema contains no statements
/* nothing here */
