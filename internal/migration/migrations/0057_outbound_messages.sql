-- Plan 98: outbound messages (docs/compat/plan-98-outbound-messages.md).
-- A message's definition stays in sc_setup.workflow_actions. This row holds
-- what a deploy doesn't bring: the id a receiver sees as ActionId, and the
-- switch (D98-04, D98-05).
CREATE TABLE sc_flow.outbound_messages (
 tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='04k'),
 sobject_type text NOT NULL,
 name text NOT NULL,
 -- No default: every writer says whether the message may call its endpoint.
 sending boolean NOT NULL,
 -- The last check's result. NULL until something has checked the message.
 runs boolean,
 -- No call starts before this, because the endpoint didn't answer (D98-07).
 rest_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (tenant_id,id)
);
-- The key of workflow_actions_name (0037), so that both tables agree on which
-- names are the same.
CREATE UNIQUE INDEX outbound_messages_name ON sc_flow.outbound_messages(tenant_id,lower(sobject_type),lower(name));

-- One queued notification. It names a record and never holds its values
-- (D98-02). The id is the notification's Id, the same on every attempt. A
-- delivered row is deleted.
CREATE TABLE sc_flow.outbound_deliveries (
 tenant_id text NOT NULL,
 id varchar(18) NOT NULL CHECK(length(id)=18 AND left(id,3)='04l'),
 message_id varchar(18) NOT NULL,
 record_id varchar(18) NOT NULL,
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','sending','failed')),
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts>=0),
 due_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL,
 lease_owner text,
 lease_until timestamptz,
 -- A closed set, so that no answer, URL or field value can get in (D98-11).
 last_error text CHECK(last_error IN ('address','timeout','transport','size','status','ack','user','message','interrupted')),
 last_status integer CHECK(last_status BETWEEN 100 AND 999),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (tenant_id,id),
 -- A save that queues holds FOR KEY SHARE on the message until it ends, so a
 -- claim locks the message FOR NO KEY UPDATE (D98-06).
 FOREIGN KEY (tenant_id,message_id) REFERENCES sc_flow.outbound_messages(tenant_id,id) ON DELETE CASCADE,
 -- Only a delivery that is being sent has a lease, and it has a whole one.
 CONSTRAINT outbound_deliveries_lease CHECK(
  (state='sending')=(lease_owner IS NOT NULL) AND (state='sending')=(lease_until IS NOT NULL))
);
-- The claim takes one message's oldest due deliveries; the cascade uses the
-- same prefix.
CREATE INDEX outbound_deliveries_claim ON sc_flow.outbound_deliveries(tenant_id,message_id,state,due_at,id);
-- Every round looks for leases that ran out: at most a batch per worker, so it
-- mustn't read the rows that wait.
CREATE INDEX outbound_deliveries_leased ON sc_flow.outbound_deliveries(tenant_id,lease_until) WHERE state='sending';
CREATE INDEX outbound_deliveries_expiry ON sc_flow.outbound_deliveries(tenant_id,expires_at) WHERE state<>'failed';
-- The two lists of Setup. The failed one also serves the deletion after 7 days.
CREATE INDEX outbound_deliveries_waiting ON sc_flow.outbound_deliveries(tenant_id,created_at,id) WHERE state<>'failed';
CREATE INDEX outbound_deliveries_failed ON sc_flow.outbound_deliveries(tenant_id,updated_at,id) WHERE state='failed';

DO $$
DECLARE r text;
BEGIN
 FOREACH r IN ARRAY ARRAY['outbound_messages','outbound_deliveries'] LOOP
  EXECUTE format('ALTER TABLE sc_flow.%I OWNER TO salescompel_owner',r);
  EXECUTE format('ALTER TABLE sc_flow.%I ENABLE ROW LEVEL SECURITY',r);
  EXECUTE format('ALTER TABLE sc_flow.%I FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY tenant_isolation ON sc_flow.%I USING(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),'''')) WITH CHECK(tenant_id=nullif(current_setting(''salescompel.tenant_id'',true),''''))',r);
  EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON sc_flow.%I TO salescompel_records',r);
 END LOOP;
END $$;

-- Messages stored before this plan start with the switch off, so an upgrade
-- calls no endpoint by itself. runs stays NULL, because the check is Go code.
CREATE FUNCTION sc_setup.outbound_seed_id(p_prefix text) RETURNS varchar
 LANGUAGE sql VOLATILE SET search_path = pg_catalog AS $f$
 SELECT (p_prefix||b||sc_setup.id_checksum(p_prefix||b))::varchar FROM (SELECT string_agg(substr('0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ',(floor(random()*62))::int+1,1),'') AS b FROM generate_series(1,12)) g
$f$;
DO $$
DECLARE tid text;
BEGIN
 FOR tid IN SELECT id FROM public.tenants LOOP
  PERFORM set_config('salescompel.tenant_id',tid,true);
  INSERT INTO sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending)
   SELECT tid,sc_setup.outbound_seed_id('04k'),sobject_type,name,false
   FROM sc_setup.workflow_actions WHERE tenant_id=tid AND kind='OutboundMessage';
 END LOOP;
 PERFORM set_config('salescompel.tenant_id','',true);
END $$;
DROP FUNCTION sc_setup.outbound_seed_id(text);

-- An import queues a deploy whose new messages start with the switch off
-- (D98-04). The default holds a job that was queued before the upgrade, or by
-- an older server, because it doesn't say where it came from. The table-level
-- grants of 0019 cover the column.
ALTER TABLE sc_setup.metadata_jobs ADD COLUMN hold_outbound boolean NOT NULL DEFAULT true;
