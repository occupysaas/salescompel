CREATE SCHEMA sc_formula;
CREATE TYPE sc_formula.num AS (v numeric, e boolean);
CREATE TYPE sc_formula.txt AS (v text, e boolean);
CREATE TYPE sc_formula.bool AS (v boolean, e boolean);
CREATE TYPE sc_formula.date AS (v date, e boolean);
CREATE TYPE sc_formula.ts AS (v timestamptz, e boolean);
GRANT USAGE ON SCHEMA sc_formula TO salescompel_records;
