CREATE SCHEMA IF NOT EXISTS "user";

CREATE TABLE "user".department (
    "departmentId" serial CONSTRAINT "DEPARTMENT_ID_PKEY" PRIMARY KEY,
    "departmentName" varchar(50) NOT NULL,
    "siteId" integer NOT NULL REFERENCES general.site ("siteId")
);

CREATE TABLE "user"."user" (
    "userId" serial CONSTRAINT "USER_ID_PKEY" PRIMARY KEY,
    "userName" varchar(30) NOT NULL UNIQUE,
    email varchar(255),
    "countryCode" char(2) NOT NULL DEFAULT 'BR',
    preferences jsonb NOT NULL DEFAULT '{}'::jsonb,
    "departmentId" integer NOT NULL REFERENCES "user".department ("departmentId"),
    "createdAt" timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ON "user"."user" ("departmentId");
