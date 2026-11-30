-- Implicit names follow PostgreSQL: truncation to 63 bytes, numeric suffixes
-- on conflict, and constraint names unique across the whole schema.
CREATE TABLE this_table_name_is_long_enough_to_force_truncation_of_names (
    this_column_name_is_also_quite_long_for_the_same_purpose integer UNIQUE,
    id serial PRIMARY KEY
);

CREATE TABLE t (x_y integer CHECK (x_y > 0) CHECK (x_y < 100));
CREATE TABLE t_x (y integer CHECK (y > 0), a integer, b integer, CHECK (a < b), CHECK (a > 0 AND b > 0));

-- A relation already named like the implicit sequence moves it to _seq1.
CREATE TABLE u_id_seq (id integer);
CREATE TABLE u (id serial);

-- Unique constraint names avoid every relation and constraint name.
CREATE TABLE v (a integer, CONSTRAINT v_a_key CHECK (a > 0), UNIQUE (a));
