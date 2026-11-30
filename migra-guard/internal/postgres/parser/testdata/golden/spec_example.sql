-- The two files of the specification's example, in one source.
CREATE SCHEMA IF NOT EXISTS general;

CREATE TABLE general.site (
    site_id SERIAL PRIMARY KEY,
    site_name VARCHAR(100) NOT NULL
);

CREATE SCHEMA IF NOT EXISTS "user";

CREATE TABLE "user".department (
    department_id SERIAL PRIMARY KEY,
    department_name VARCHAR(50) NOT NULL,
    site_id INTEGER NOT NULL REFERENCES general.site(site_id)
);
