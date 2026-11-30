-- Schema shaped like the Knex application of the specification: camelCase
-- (quoted) identifiers, explicit uppercase constraint names, defaults.
CREATE SCHEMA IF NOT EXISTS general;
CREATE SCHEMA IF NOT EXISTS "user";

CREATE TABLE general.site (
    "siteId" serial CONSTRAINT "SITE_ID_PKEY" PRIMARY KEY,
    "siteName" varchar(100) NOT NULL
);

CREATE TABLE "user".department (
    "departmentId" serial CONSTRAINT "DEPARTMENT_ID_PKEY" PRIMARY KEY,
    "departmentName" varchar(50) NOT NULL,
    "siteId" integer NOT NULL REFERENCES general.site ("siteId"),
    "isActive" boolean NOT NULL DEFAULT true,
    "countryCode" char(2) NOT NULL DEFAULT 'BR',
    settings json NOT NULL DEFAULT '{}'::json,
    "createdAt" timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);
