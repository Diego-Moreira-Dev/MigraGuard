CREATE SCHEMA IF NOT EXISTS general;

CREATE TABLE general.site (
    "siteId" serial CONSTRAINT "SITE_ID_PKEY" PRIMARY KEY,
    "siteName" varchar(100) NOT NULL,
    "isActive" boolean NOT NULL DEFAULT true
);
