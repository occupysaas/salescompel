-- Plan 78. Existing table grants cover the new columns. Catalog fields
-- are added separately when a tenant enables person accounts.
ALTER TABLE sc_catalog.settings ADD COLUMN person_accounts boolean NOT NULL DEFAULT false;
ALTER TABLE sc_setup.record_types ADD COLUMN is_person_type boolean NOT NULL DEFAULT false;

ALTER TABLE public.contacts ADD COLUMN is_person_account boolean NOT NULL DEFAULT false;
ALTER TABLE sc_bin.contacts ADD COLUMN is_person_account boolean NOT NULL DEFAULT false;

ALTER TABLE public.accounts
 ADD COLUMN is_person_account boolean NOT NULL DEFAULT false,
 ADD COLUMN person_contact_id varchar(18),
 ADD COLUMN first_name varchar(255),
 ADD COLUMN last_name varchar(255),
 ADD COLUMN salutation varchar(255),
 ADD COLUMN person_email varchar(80),
 ADD COLUMN person_mobile_phone varchar(40),
 ADD COLUMN person_home_phone varchar(40),
 ADD COLUMN person_other_phone varchar(40),
 ADD COLUMN person_birthdate date,
 ADD COLUMN person_title varchar(128),
 ADD COLUMN person_department varchar(80),
 ADD COLUMN person_lead_source varchar(255),
 ADD COLUMN person_has_opted_out_of_email boolean,
 ADD COLUMN person_do_not_call boolean,
 ADD COLUMN person_mailing_street varchar(255),
 ADD COLUMN person_mailing_city varchar(40),
 ADD COLUMN person_mailing_state varchar(80),
 ADD COLUMN person_mailing_postal_code varchar(20),
 ADD COLUMN person_mailing_country varchar(80);

ALTER TABLE sc_bin.accounts
 ADD COLUMN is_person_account boolean NOT NULL DEFAULT false,
 ADD COLUMN person_contact_id varchar(18),
 ADD COLUMN first_name varchar(255),
 ADD COLUMN last_name varchar(255),
 ADD COLUMN salutation varchar(255),
 ADD COLUMN person_email varchar(80),
 ADD COLUMN person_mobile_phone varchar(40),
 ADD COLUMN person_home_phone varchar(40),
 ADD COLUMN person_other_phone varchar(40),
 ADD COLUMN person_birthdate date,
 ADD COLUMN person_title varchar(128),
 ADD COLUMN person_department varchar(80),
 ADD COLUMN person_lead_source varchar(255),
 ADD COLUMN person_has_opted_out_of_email boolean,
 ADD COLUMN person_do_not_call boolean,
 ADD COLUMN person_mailing_street varchar(255),
 ADD COLUMN person_mailing_city varchar(40),
 ADD COLUMN person_mailing_state varchar(80),
 ADD COLUMN person_mailing_postal_code varchar(20),
 ADD COLUMN person_mailing_country varchar(80);

ALTER TABLE public.accounts ADD CONSTRAINT ck_accounts_person
 CHECK (is_person_account = (person_contact_id IS NOT NULL));
CREATE UNIQUE INDEX ux_accounts_person_contact ON public.accounts(tenant_id,person_contact_id)
 WHERE person_contact_id IS NOT NULL;

-- Company is required by the tenant catalog until person accounts are enabled.
ALTER TABLE public.leads ALTER COLUMN company DROP NOT NULL;
ALTER TABLE sc_bin.leads ALTER COLUMN company DROP NOT NULL;
