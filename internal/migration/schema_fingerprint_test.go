package migration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// userSchemas limits a catalog query on pg_namespace n to the schemas that
// migrations own.
const userSchemas = "n.nspname NOT LIKE 'pg\\_%' AND n.nspname<>'information_schema'"

// acl renders an access list as sorted grants, so that the order in which
// they were given does not matter. A NULL list (the built-in default) and an
// empty one (nobody, not even the owner) stay apart.
func acl(column string) string {
	return "CASE WHEN " + column + " IS NULL THEN 'default' ELSE coalesce((SELECT string_agg(g,',' ORDER BY g) FROM (SELECT CASE WHEN x.grantee=0 THEN 'PUBLIC' ELSE x.grantee::regrole::text END||':'||x.privilege_type||CASE WHEN x.is_grantable THEN '*' ELSE '' END g FROM aclexplode(" + column + ") x) s),'none') END"
}

// fingerprintQueries each return one line of text per database object. The
// position of a column is left out: one that an upgrade adds sits at the end
// (Decision 14 of Plan 48).
var fingerprintQueries = []string{
	"SELECT concat_ws(' ','schema',n.nspname,n.nspowner::regrole," + acl("n.nspacl") + ") FROM pg_namespace n WHERE " + userSchemas,
	`SELECT concat_ws(' ','relation',c.oid::regclass,c.relkind,'persistence',c.relpersistence,'owner',c.relowner::regrole,'rls',c.relrowsecurity,'force',c.relforcerowsecurity,coalesce(c.reloptions::text,'-'),` + acl("c.relacl") + `)
	 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE c.relkind IN('r','p','v','m','S','f') AND ` + userSchemas,
	`SELECT concat_ws(' ','column',c.oid::regclass||'.'||a.attname,format_type(a.atttypid,a.atttypmod),'notnull',a.attnotnull,'collation',coalesce(a.attcollation::regcollation::text,'-'),
	 'identity',a.attidentity,'generated',a.attgenerated,'default',coalesce(pg_get_expr(d.adbin,d.adrelid),'-'),` + acl("a.attacl") + `)
	 FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
	 WHERE c.relkind IN('r','p','v','m','f') AND a.attnum>0 AND NOT a.attisdropped AND ` + userSchemas,
	`SELECT concat_ws(' ','constraint',coalesce(nullif(k.conrelid,0)::regclass::text,k.contypid::regtype::text),k.conname,pg_get_constraintdef(k.oid),'validated',k.convalidated)
	 FROM pg_constraint k JOIN pg_namespace n ON n.oid=k.connamespace WHERE ` + userSchemas,
	`SELECT concat_ws(' ','index',pg_get_indexdef(i.indexrelid),'valid',i.indisvalid,'ready',i.indisready,'replica',i.indisreplident,'cluster',i.indisclustered)
	 FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE ` + userSchemas,
	`SELECT concat_ws(' ','policy',p.polrelid::regclass,p.polname,p.polcmd,'permissive',p.polpermissive,
	 (SELECT string_agg(CASE WHEN r=0 THEN 'PUBLIC' ELSE r::regrole::text END,',' ORDER BY r::regrole::text) FROM unnest(p.polroles) r),
	 'using',coalesce(pg_get_expr(p.polqual,p.polrelid),'-'),'check',coalesce(pg_get_expr(p.polwithcheck,p.polrelid),'-'))
	 FROM pg_policy p JOIN pg_class c ON c.oid=p.polrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE ` + userSchemas,
	`SELECT concat_ws(' ','function',f.oid::regprocedure,f.proowner::regrole,` + acl("f.proacl") + `,CASE WHEN f.prokind IN('f','p') THEN pg_get_functiondef(f.oid) ELSE f.prokind::text END)
	 FROM pg_proc f JOIN pg_namespace n ON n.oid=f.pronamespace WHERE ` + userSchemas,
	`SELECT concat_ws(' ','trigger',pg_get_triggerdef(t.oid),'enabled',t.tgenabled)
	 FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE NOT t.tgisinternal AND ` + userSchemas,
	`SELECT concat_ws(' ','view',c.oid::regclass,pg_get_viewdef(c.oid)) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE c.relkind IN('v','m') AND ` + userSchemas,
	`SELECT concat_ws(' ','sequence',q.seqrelid::regclass,q.seqtypid::regtype,q.seqstart,q.seqincrement,q.seqmin,q.seqmax,q.seqcache,q.seqcycle)
	 FROM pg_sequence q JOIN pg_class c ON c.oid=q.seqrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE ` + userSchemas,
	`SELECT concat_ws(' ','type',y.oid::regtype,y.typtype,coalesce((SELECT string_agg(l.enumlabel,',' ORDER BY l.enumsortorder) FROM pg_enum l WHERE l.enumtypid=y.oid),'-'),
	 CASE WHEN y.typtype='d' THEN concat_ws(' ',format_type(y.typbasetype,y.typtypmod),y.typnotnull,y.typdefault) ELSE '-' END)
	 FROM pg_type y JOIN pg_namespace n ON n.oid=y.typnamespace WHERE y.typtype IN('e','d','r') AND ` + userSchemas,
	"SELECT concat_ws(' ','default privileges',coalesce(n.nspname,'-'),d.defaclrole::regrole,d.defaclobjtype," + acl("d.defaclacl") + ") FROM pg_default_acl d LEFT JOIN pg_namespace n ON n.oid=d.defaclnamespace",
	"SELECT concat_ws(' ','extension',extname,extversion) FROM pg_extension",
	"SELECT 'migration '||(to_jsonb(m)-'applied_at')::text FROM sc_control.schema_migrations m",
}

// schemaFingerprint describes the objects that fingerprintQueries name in the
// migrated schemas as sorted text, one entry per object. Kinds that no
// migration creates are left out: composite types, collations, operators,
// rewrite rules, extended statistics, comments, storage and database settings.
func schemaFingerprint(ctx context.Context, t *testing.T, p *pgxpool.Pool) []string {
	t.Helper()
	var out []string
	for _, q := range fingerprintQueries {
		rows, e := p.Query(ctx, q)
		if e != nil {
			t.Fatal(e)
		}
		for rows.Next() {
			var line string
			if e = rows.Scan(&line); e != nil {
				t.Fatal(e)
			}
			out = append(out, line)
		}
		if e = rows.Err(); e != nil {
			t.Fatalf("%v\n%s", e, q)
		}
	}
	slices.Sort(out)
	return out
}

// fingerprintDiff lists what only one side has: "-" only want, "+" only got.
func fingerprintDiff(want, got []string) []string {
	var out []string
	for _, side := range []struct {
		sign        string
		these, that []string
	}{{"- ", want, got}, {"+ ", got, want}} {
		for _, line := range side.these {
			if _, found := slices.BinarySearch(side.that, line); !found {
				out = append(out, side.sign+strings.Join(strings.Fields(line), " "))
			}
		}
	}
	return out
}
