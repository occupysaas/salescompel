package metadata

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"strings"
)

func Load(ctx context.Context, tx pgx.Tx, tenant string) (Snapshot, error) {
	out := Snapshot{Tenant: tenant, Objects: []Object{}}
	if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(739102)"); e != nil {
		return out, e
	}
	return LoadSnapshot(ctx, tx, tenant)
}

// LoadSnapshot reads the catalog in a caller-owned repeatable-read transaction.
func LoadSnapshot(ctx context.Context, tx pgx.Tx, tenant string) (Snapshot, error) {
	out := Snapshot{Tenant: tenant, Objects: []Object{}}
	if e := tx.QueryRow(ctx, "SELECT r.revision,s.currency_iso_code,s.multi_currency,s.person_accounts FROM sc_catalog.revisions r JOIN sc_catalog.settings s ON s.tenant_id=r.tenant_id WHERE r.tenant_id=$1", tenant).Scan(&out.Revision, &out.Currency, &out.MultiCurrency, &out.PersonAccounts); e != nil {
		return out, e
	}
	rows, e := tx.Query(ctx, `SELECT o.id,o.api_name,o.label,o.plural_label,o.standard,o.physical_schema,o.physical_table,o.prefix,o.searchable,
 EXISTS(SELECT FROM sc_catalog.validation_rules v WHERE v.tenant_id=o.tenant_id AND v.object=o.api_name AND v.active),
 EXISTS(SELECT FROM sc_setup.workflow_rules w WHERE w.tenant_id=o.tenant_id AND lower(w.sobject_type)=lower(o.api_name)
   AND (w.active OR EXISTS(SELECT FROM sc_setup.workflow_time_triggers t WHERE t.tenant_id=w.tenant_id AND t.rule_id=w.id))),
 COALESCE((SELECT jsonb_agg(f.definition ORDER BY f.ordinal,f.api_name) FROM sc_catalog.fields f WHERE f.tenant_id=o.tenant_id AND f.object_id=o.id),'[]'::jsonb) FROM sc_catalog.objects o WHERE o.tenant_id=$1 ORDER BY o.api_name`, tenant)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		o := Object{Tenant: tenant, Createable: true, Updateable: true, Deletable: true, Queryable: true}
		var data []byte
		if e = rows.Scan(&o.ID, &o.Name, &o.Label, &o.PluralLabel, &o.Standard, &o.Schema, &o.Table, &o.Prefix, &o.Searchable, &o.HasActiveValidationRules, &o.HasWorkflow, &data); e != nil {
			return out, e
		}
		var raws []json.RawMessage
		if e = json.Unmarshal(data, &raws); e != nil {
			return out, e
		}
		for _, raw := range raws {
			f, e := DecodeDefinition(raw)
			if e != nil {
				return out, e
			}
			o.Fields = append(o.Fields, f)
		}
		if flags, ok := setupFlags[strings.ToLower(o.Name)]; ok && o.Standard && o.Schema == SetupSchema {
			o.Createable, o.Updateable, o.Deletable = flags.Createable, flags.Updateable, flags.Deletable
		}
		if o.Standard && o.Schema == "public" && o.Name == "OpportunityHistory" {
			o.Createable, o.Updateable, o.Deletable = false, false, false
		}
		if out.PersonAccounts && o.Name == "Lead" {
			for j := range o.Fields {
				if o.Fields[j].Name == "Company" {
					o.Fields[j].Nillable = true
				}
			}
		}
		fileObjectFlags(&o)
		recordObjectFlags(&o)
		if o.Table == "" {
			continue // registered without storage: not served
		}
		// Physical field mappings are separate from public describe JSON.
		out.Objects = append(out.Objects, o)
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	rows.Close()
	resolvePolymorphic(out.Objects)
	if e = loadColumns(ctx, tx, &out); e != nil {
		return out, e
	}
	if e = loadCurrencies(ctx, tx, &out); e != nil {
		return out, e
	}
	loadPersonAccounts(&out)
	stored, e := tx.Query(ctx, "SELECT o.api_name,a.api_name,a.kind,a.source FROM sc_catalog.artifacts a JOIN sc_catalog.objects o ON o.tenant_id=a.tenant_id AND o.id=a.object_id WHERE a.tenant_id=$1 ORDER BY o.api_name,a.api_name", tenant)
	if e != nil {
		return out, e
	}
	defer stored.Close()
	out.Stored = []StoredField{}
	for stored.Next() {
		var sf StoredField
		var source []byte
		if e = stored.Scan(&sf.Object, &sf.Name, &sf.Kind, &source); e != nil {
			return out, e
		}
		var head struct{ Label string }
		json.Unmarshal(source, &head)
		sf.Label = head.Label
		if sf.Kind == string(fieldtype.Formula) {
			sf.Definition = source
		}
		out.Stored = append(out.Stored, sf)
	}
	addRecentViews(&out)
	if e = stored.Err(); e != nil {
		return out, e
	}
	if LiveFormulas != nil {
		LiveFormulas(&out)
	}
	indexRollups(&out)
	addFlowViews(&out)
	if e = loadExternalServices(ctx, tx, &out, models); e != nil {
		return out, e
	}
	if e = loadOutboundMessages(ctx, tx, &out); e != nil {
		return out, e
	}
	return out, nil
}

// loadColumns gives each field its ID and physical column. It reads them in
// one query: every request loads the catalog, and a tenant has many objects.
func loadColumns(ctx context.Context, tx pgx.Tx, out *Snapshot) error {
	rows, e := tx.Query(ctx, "SELECT object_id,api_name,id,physical_column FROM sc_catalog.fields WHERE tenant_id=$1", out.Tenant)
	if e != nil {
		return e
	}
	defer rows.Close()
	type key struct{ object, name string }
	type stored struct{ id, column string }
	columns := map[key]stored{}
	for rows.Next() {
		var k key
		var v stored
		if e = rows.Scan(&k.object, &k.name, &v.id, &v.column); e != nil {
			return e
		}
		columns[k] = v
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for i := range out.Objects {
		o := &out.Objects[i]
		for j := range o.Fields {
			if v, ok := columns[key{o.ID, o.Fields[j].Name}]; ok {
				o.Fields[j].ID, o.Fields[j].Column = v.id, v.column
			}
		}
	}
	return nil
}
