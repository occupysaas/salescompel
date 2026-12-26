package platform

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"regexp"
	"strings"
)

// Require the exact application privilege matrix, including direct grants in
// addition to inherited group privileges. No record connection may read secrets.
func runtimeTablesSafe(ctx context.Context, p *pgxpool.Pool, group string) (bool, error) {
	rows, e := p.Query(ctx, `SELECT n.nspname,c.relname,c.relrowsecurity,c.relforcerowsecurity,
 (SELECT count(*)=1 AND bool_and(polname='tenant_isolation' AND polcmd='*' AND polpermissive AND polroles=ARRAY[0::oid] AND pg_get_expr(polqual,polrelid)=$1 AND pg_get_expr(polwithcheck,polrelid)=$1) FROM pg_policy WHERE polrelid=c.oid),
 ARRAY(SELECT a.attname::text FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped AND has_column_privilege(current_user,c.oid,a.attnum,'UPDATE') ORDER BY a.attnum),
 ARRAY(SELECT a.attname::text FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped AND has_column_privilege(current_user,c.oid,a.attnum,'SELECT') ORDER BY a.attnum),
 ARRAY[has_any_column_privilege(current_user,c.oid,'SELECT'),has_any_column_privilege(current_user,c.oid,'INSERT'),has_any_column_privilege(current_user,c.oid,'UPDATE'),has_any_column_privilege(current_user,c.oid,'REFERENCES')],
 ARRAY[has_table_privilege(current_user,c.oid,'SELECT'),has_table_privilege(current_user,c.oid,'INSERT'),has_table_privilege(current_user,c.oid,'UPDATE'),has_table_privilege(current_user,c.oid,'DELETE'),has_table_privilege(current_user,c.oid,'TRUNCATE'),has_table_privilege(current_user,c.oid,'REFERENCES'),has_table_privilege(current_user,c.oid,'TRIGGER'),has_table_privilege(current_user,c.oid,'MAINTAIN')],
 c.relkind='v' AND coalesce('security_invoker=true'=ANY(c.reloptions),false)
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname IN ('public','sc_catalog','sc_records','sc_query','sc_control','sc_setup','sc_sharing','sc_search','sc_ui','sc_bin','sc_bulk','sc_load','sc_files','sc_flow') AND c.relkind IN ('r','p','v','m')`, "(tenant_id = NULLIF(current_setting('salescompel.tenant_id'::text, true), ''::text))")
	if e != nil {
		return false, e
	}
	defer rows.Close()
	recordTables := map[string]bool{"accounts": true, "contacts": true, "opportunities": true, "opportunity_contact_roles": true, "leads": true,
		"tasks": true, "events": true, "notes": true, "email_messages": true, "email_message_relations": true,
		"quotes": true, "quote_line_items": true,
		"campaigns": true, "campaign_members": true, "campaign_member_statuses": true,
		"products": true, "pricebooks": true, "pricebook_entries": true, "opportunity_line_items": true,
		"attachments": true, "content_documents": true, "content_versions": true, "content_document_links": true}
	catalog := map[string]bool{"objects": true, "fields": true, "revisions": true, "artifacts": true, "settings": true, "auto_numbers": true, "validation_rules": true, "flow_definitions": true, "flow_versions": true}
	identityRead := map[string]bool{"principals": true, "oauth_apps": true, "oauth_app_jwt_users": true, "auth_providers": true}
	identityWrite := map[string]bool{"oauth_requests": true, "oauth_codes": true, "oauth_refresh_tokens": true, "oauth_access_tokens": true, "oauth_jwt_ids": true}
	setupTables := map[string]bool{"users": true, "profiles": true, "permission_sets": true, "object_permissions": true, "field_permissions": true, "permission_set_assignments": true, "revisions": true,
		"layouts": true, "layout_assignments": true, "opportunity_stages": true, "lead_statuses": true, "user_roles": true, "groups": true, "group_members": true,
		"api_usage": true, "bin_purged": true, "currency_types": true, "email_usage": true, "assignment_rules": true, "assignment_rule_entries": true, "email_folders": true, "email_templates": true,
		"territory2_models": true, "territory2_types": true, "territory2": true, "user_territory2_associations": true, "object_territory2_associations": true,
		"object_territory2_assignment_rules": true, "object_territory2_assignment_rule_items": true, "rule_territory2_associations": true,
		"workflow_rules": true, "workflow_time_triggers": true, "workflow_action_refs": true, "workflow_actions": true}
	// Metadata writes run in the owner worker. The runtime can enqueue jobs.
	metadataRead := map[string]bool{"metadata_jobs": true, "metadata_components": true, "metadata_remainders": false, "record_types": true, "record_type_visibilities": true, "rollup_jobs": true}
	sharingTables := map[string]bool{"object_settings": true, "shares": true, "owner_rules": true, "user_groups": true, "user_principals": true}
	// Plan 81: forecast types, quotas and manager adjustments.
	setupTables["forecasting_types"], setupTables["forecasting_quotas"], setupTables["forecasting_adjustments"] = true, true, true
	// Plan 75: approval definitions (written by deploys) and requests (written by the runtime).
	setupTables["approval_processes"], setupTables["process_instance_rows"], setupTables["process_instance_step_rows"], setupTables["process_instance_workitem_rows"] = true, true, true, true
	// Plan 104: credentials and their parts; their secrets are credential_secrets below.
	setupTables["external_credentials"], setupTables["external_credential_parameters"], setupTables["external_credential_principals"], setupTables["external_credential_principal_access"], setupTables["named_credentials"], setupTables["named_credential_headers"] = true, true, true, true, true, true
	// Plan 105: External Service registrations and their operations.
	setupTables["external_service_registrations"], setupTables["external_service_operations"] = true, true
	for rows.Next() {
		var schema, table string
		var rls, force, closed, invoker bool
		var got, columns []bool
		var writable, readable []string
		if e = rows.Scan(&schema, &table, &rls, &force, &closed, &writable, &readable, &columns, &got, &invoker); e != nil {
			return false, e
		}
		want := make([]bool, 8)
		custom := regexp.MustCompile(`^o_[a-f0-9]{32}$`).MatchString(table)
		// Bin twins (Plan 30) take the record tables' rules, history included.
		bin := schema == "sc_bin" && (recordTables[table] || table == "opportunity_history" || custom)
		// Bulk API, file-body and flow tables (Plans 32, 45, 71) take the record tables' rules too.
		record := (schema == "public" && recordTables[table]) || (schema == "sc_records" && custom) || bin || schema == "sc_bulk" || schema == "sc_files" || schema == "sc_flow"
		// The old-ID lookup below is the only runtime access to load state.
		loadState := schema == "sc_load"
		history := schema == "public" && table == "opportunity_history"
		meta := schema == "sc_catalog" && catalog[table]
		locator := schema == "sc_query" && table == "locators"
		searchUI := schema == "sc_search" && (table == "field_terms" || table == "backfill") || schema == "sc_ui" && (table == "list_views" || table == "recent_views" || table == "recent_list_views" || table == "reports" || table == "dashboards" || table == "dashboard_reports" || table == "report_objects")
		readMetadata, metadataTable := metadataRead[table]
		metadataTable = metadataTable && schema == "sc_setup"
		setup := (schema == "sc_setup" && setupTables[table]) || (schema == "sc_sharing" && sharingTables[table])
		// Plan 104: sealed credential secrets, for the identity login only.
		secrets := schema == "sc_setup" && table == "credential_secrets"
		if (record || loadState || history || meta || locator || setup || metadataTable || searchUI || secrets) && (!rls || !force || !closed) {
			return false, nil
		}
		if schema == "sc_control" && table == "schema_migrations" {
			want[0] = true
		}
		// Organization is a view over the settings; it must run as the
		// caller so the settings table's RLS applies.
		// The Plan 34 share views likewise run as the caller.
		organization := schema == "sc_setup" && (table == "organization" || table == "account_shares" || table == "contact_shares" || table == "opportunity_shares")
		// Plan 81: periods and the calculated forecast items, as views.
		organization = organization || schema == "sc_setup" && (table == "periods" || table == "forecasting_items")
		// Plan 75: the approval objects SOQL reads are views as well.
		organization = organization || schema == "sc_setup" && (table == "process_definitions" || table == "process_instances" || table == "process_instance_steps" || table == "process_instance_workitems" || table == "process_instance_history")
		if organization && !invoker {
			return false, nil
		}
		want[0] = want[0] || organization && group == "salescompel_records"
		if group == "salescompel_records" {
			if metadataTable {
				want[0], want[1] = readMetadata, table == "metadata_jobs"
			} else if schema == "sc_setup" && (table == "layouts" || table == "layout_assignments" || table == "opportunity_stages" || table == "lead_statuses" ||
				table == "assignment_rules" || table == "assignment_rule_entries" || table == "email_folders" || table == "email_templates" || table == "approval_processes" || (setupTables[table] && strings.HasPrefix(table, "workflow_"))) {
				// Assignment rules (Plan 76) and email templates (Plan 79) and approval processes (Plan 75) change only in the owner's metadata
				// transactions; the runtime reads them.
				want[0] = true
			} else if schema == "sc_setup" && table == "currency_types" {
				// Currencies are never deleted (Plan 54): no DELETE grant.
				want[0], want[1], want[2] = true, true, true
			} else if history {
				want[0], want[1] = true, true
			} else if record || setup || searchUI {
				for i := 0; i < 4; i++ {
					want[i] = true
				}
			} else if meta {
				want[0] = true
				// Auto-number counters advance inside record transactions.
				want[2] = table == "auto_numbers"
			} else if locator {
				// Locators are append-only from the runtime: SELECT, INSERT, DELETE.
				want[0], want[1], want[3] = true, true, true
			}
		} else if secrets {
			// The identity login reads and writes credential secrets; the
			// records login gets nothing on them.
			for i := 0; i < 4; i++ {
				want[i] = true
			}
		} else if schema == "public" {
			if identityRead[table] {
				want[0] = true
			}
			if identityWrite[table] {
				for i := 0; i < 4; i++ {
					want[i] = true
				}
			}
			if table == "users" {
				want[0] = true
				want[2] = true
			}
		}
		appLockColumn := group == "salescompel_identity" && schema == "public" && table == "oauth_apps"
		if appLockColumn && (len(writable) != 1 || writable[0] != "name") {
			return false, nil
		}
		// Token and login checks read exactly these User columns, nothing secret.
		identityUser := group == "salescompel_identity" && schema == "sc_setup" && table == "users"
		if identityUser && strings.Join(readable, ",") != "id,tenant_id,is_active,profile_id,federation_identifier" {
			return false, nil
		}
		tenantID := group == "salescompel_records" && schema == "public" && table == "tenants"
		if tenantID && strings.Join(readable, ",") != "id,rehearsal" {
			return false, nil
		}
		idMap := group == "salescompel_records" && loadState && table == "id_map"
		if idMap && strings.Join(readable, ",") != "tenant_id,source_id,target_id,loaded_at" {
			return false, nil
		}
		for i, wantIndex := range []int{0, 1, 2, 5} {
			if !want[wantIndex] && columns[i] && !(appLockColumn && wantIndex == 2) && !((identityUser || tenantID || idMap) && wantIndex == 0) {
				return false, nil
			}
		}
		for i := range want {
			if got[i] != want[i] {
				return false, nil
			}
		}
	}
	if e = rows.Err(); e != nil {
		return false, e
	}
	return runtimeFunctionsSafe(ctx, p, group)
}

// The records login may execute exactly the two identity functions, which
// must run as the owner with a pinned search_path. Identity executes none.
func runtimeFunctionsSafe(ctx context.Context, p *pgxpool.Pool, group string) (bool, error) {
	rows, e := p.Query(ctx, `SELECT n.nspname||'.'||p.proname||'('||pg_get_function_identity_arguments(p.oid)||')',p.prosecdef,coalesce(p.proconfig,'{}'),pg_get_userbyid(p.proowner)
 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
 WHERE n.nspname IN ('public','sc_catalog','sc_records','sc_query','sc_control','sc_setup','sc_sharing','sc_flow') AND has_function_privilege(current_user,p.oid,'EXECUTE')`)
	if e != nil {
		return false, e
	}
	defer rows.Close()
	want := map[string]bool{}
	if group == "salescompel_records" {
		want["sc_setup.create_identity(p_id character varying, p_tenant text, p_username text)"] = true
		want["sc_setup.rename_identity(p_id character varying, p_tenant text, p_username text)"] = true
	}
	seen := 0
	for rows.Next() {
		var signature, owner string
		var definer bool
		var config []string
		if e = rows.Scan(&signature, &definer, &config, &owner); e != nil {
			return false, e
		}
		if !want[signature] || !definer || owner != "salescompel_owner" || len(config) != 1 || config[0] != "search_path=pg_catalog, public" {
			return false, nil
		}
		seen++
	}
	return seen == len(want), rows.Err()
}
