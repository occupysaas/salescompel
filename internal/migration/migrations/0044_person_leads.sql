-- Company is required by the tenant catalog until person accounts are enabled.
ALTER TABLE public.leads ALTER COLUMN company DROP NOT NULL, ADD COLUMN mobile_phone varchar(40);
ALTER TABLE sc_bin.leads ALTER COLUMN company DROP NOT NULL, ADD COLUMN mobile_phone varchar(40);
