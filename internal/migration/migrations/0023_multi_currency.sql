-- Plan 54. Multi-currency storage (docs/compat/plan-54-multi-currency.md).
-- Every tenant gets the columns; the catalog shows CurrencyIsoCode,
-- User.DefaultCurrencyIsoCode and CurrencyType only once the tenant's
-- multi_currency flag is on (internal/metadata/currency.go). The flag can't
-- be turned off (D54-01).
ALTER TABLE sc_catalog.settings ADD COLUMN multi_currency boolean NOT NULL DEFAULT false;

CREATE TABLE sc_setup.currency_types(
 id varchar(18) NOT NULL,
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 iso_code varchar(3) NOT NULL CHECK(iso_code ~ '^[A-Z]{3}$'),
 conversion_rate numeric(18,6) NOT NULL CHECK(conversion_rate>0),
 decimal_places integer NOT NULL CHECK(decimal_places BETWEEN 0 AND 6),
 is_active boolean NOT NULL DEFAULT false,
 is_corporate boolean NOT NULL DEFAULT false,
 created_by varchar(18),
 created_at timestamptz NOT NULL DEFAULT now(),
 modified_by varchar(18),
 modified_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,id),
 UNIQUE(tenant_id,iso_code),
 CHECK(NOT is_corporate OR (is_active AND conversion_rate=1))
);
CREATE UNIQUE INDEX currency_types_corporate ON sc_setup.currency_types(tenant_id) WHERE is_corporate;
ALTER TABLE sc_setup.currency_types OWNER TO salescompel_owner;
ALTER TABLE sc_setup.currency_types ENABLE ROW LEVEL SECURITY;
ALTER TABLE sc_setup.currency_types FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sc_setup.currency_types USING(tenant_id=nullif(current_setting('salescompel.tenant_id',true),'')) WITH CHECK(tenant_id=nullif(current_setting('salescompel.tenant_id',true),''));
-- Setup tables share one runtime grant shape; the API refuses CurrencyType deletes.
GRANT SELECT,INSERT,UPDATE,DELETE ON sc_setup.currency_types TO salescompel_records;

ALTER TABLE sc_setup.users ADD COLUMN default_currency_iso_code varchar(3);

-- The record currency, on every table with a currency field and on every
-- custom object table (new custom tables get it from auditColumnsSQL in
-- internal/metadata/bin_ddl.go), and on each one's bin twin.
DO $$
DECLARE r record;
BEGIN
 FOR r IN SELECT 'public' AS s,t FROM unnest(ARRAY['accounts','leads','opportunities','opportunity_history','pricebook_entries',
   'opportunity_line_items','campaigns','quotes','quote_line_items']) AS t
  UNION ALL SELECT 'sc_records',c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='sc_records' AND c.relkind='r'
  ORDER BY 1,2 LOOP
  EXECUTE format('ALTER TABLE %I.%I ADD COLUMN currency_iso_code varchar(3)',r.s,r.t);
  EXECUTE format('ALTER TABLE sc_bin.%I ADD COLUMN currency_iso_code varchar(3)',r.t);
 END LOOP;
END $$;

-- One price book entry per price book, product and currency (D54-14).
DO $$
DECLARE c text;
BEGIN
 SELECT conname INTO c FROM pg_constraint WHERE conrelid='public.pricebook_entries'::regclass AND contype='u';
 EXECUTE format('ALTER TABLE public.pricebook_entries DROP CONSTRAINT %I',c);
END $$;
CREATE UNIQUE INDEX pricebook_entries_currency ON public.pricebook_entries(tenant_id,pricebook2_id,product2_id,coalesce(currency_iso_code,''));
