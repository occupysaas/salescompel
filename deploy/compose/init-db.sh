#!/bin/sh
# Creates the SalesCompel roles in the Compose quickstart's database. The
# postgres image runs this once, when its data volume is first created.
# The setup follows docs/compat/plan-27-dynamic-schema.md, "Operator setup
# and upgrade". Passwords come from the environment and reach psql as
# variables, never spliced into SQL text.
set -eu
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
  -v db="$POSTGRES_DB" \
  -v operator_password="$SALESCOMPEL_OPERATOR_PASSWORD" \
  -v records_password="$SALESCOMPEL_RECORDS_PASSWORD" \
  -v identity_password="$SALESCOMPEL_IDENTITY_PASSWORD" <<'SQL'
-- Migration 1 refuses byte-order collations (issue #43); say so here first.
DO $$ BEGIN
  IF EXISTS (SELECT FROM pg_database WHERE datname = current_database()
             AND (datcollate IN ('C', 'POSIX', 'C.UTF-8', 'C.utf8') OR datlocprovider = 'b')) THEN
    RAISE EXCEPTION 'SalesCompel needs a linguistic collation such as en_US.utf8, not byte order';
  END IF;
END $$;
CREATE ROLE salescompel_owner NOLOGIN;
CREATE ROLE salescompel_records NOLOGIN;
CREATE ROLE salescompel_identity NOLOGIN;
CREATE ROLE salescompel_operator LOGIN PASSWORD :'operator_password';
GRANT salescompel_owner TO salescompel_operator;
CREATE ROLE salescompel_records_login LOGIN PASSWORD :'records_password';
GRANT salescompel_records TO salescompel_records_login;
CREATE ROLE salescompel_identity_login LOGIN PASSWORD :'identity_password';
GRANT salescompel_identity TO salescompel_identity_login;
GRANT CREATE ON DATABASE :"db" TO salescompel_owner;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE, CREATE ON SCHEMA public TO salescompel_owner;
GRANT USAGE ON SCHEMA public TO salescompel_records, salescompel_identity;
SQL
