-- Indexes for queries that read a tenant's whole table.

-- Deleting an account, contact or opportunity clears these on converted leads.
CREATE INDEX leads_converted_account ON public.leads(tenant_id,converted_account_id) WHERE converted_account_id IS NOT NULL;
CREATE INDEX leads_converted_contact ON public.leads(tenant_id,converted_contact_id) WHERE converted_contact_id IS NOT NULL;
CREATE INDEX leads_converted_opportunity ON public.leads(tenant_id,converted_opportunity_id) WHERE converted_opportunity_id IS NOT NULL;

-- A scheduler worker renews and finishes the items it leased.
CREATE INDEX scheduled_items_lease_owner ON sc_flow.scheduled_items(tenant_id,lease_owner) WHERE lease_owner IS NOT NULL;

-- The metadata worker polls for the oldest pending job.
CREATE INDEX metadata_jobs_active ON sc_setup.metadata_jobs(tenant_id,status,created_at,id) WHERE status IN ('Pending','InProgress');

-- Bulk usage counts recent query jobs, and the job list pages by date.
CREATE INDEX jobs_kind_created ON sc_bulk.jobs(tenant_id,kind,created_date,id);

-- Every new query locator deletes the expired ones.
CREATE INDEX locators_expiry ON sc_query.locators(tenant_id,expires_at);
