package metadata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
)

// Currency is one of a multi-currency tenant's CurrencyType rows. Rate is
// the exact decimal text of ConversionRate: units of this currency per one
// unit of the corporate currency (D54-06).
type Currency struct {
	Code      string
	Rate      string
	Decimals  int
	Active    bool
	Corporate bool
}

// CurrencyTypeObject is the CurrencyType setup object (D54-05). It is in the
// catalog only while the tenant has multi-currency on.
const CurrencyTypeObject = "CurrencyType"

// CurrencyField is the record currency field (D54-03).
const CurrencyField = "CurrencyIsoCode"

// currencyColumn holds the record currency on every table that has one.
const currencyColumn = "currency_iso_code"

// currencyTables are the seeded tables with a currency field and a
// currency_iso_code column (0023_multi_currency.sql). Custom object tables
// all have the column.
var currencyTables = []string{"accounts", "leads", "opportunities", "opportunity_history", "pricebook_entries",
	"opportunity_line_items", "campaigns", "quotes", "quote_line_items"}

// readOnlyCurrency names the objects whose currency always comes from a
// parent and can't be written (D54-13): line items follow their opportunity
// or quote, and history rows follow their opportunity.
var readOnlyCurrency = []string{"OpportunityLineItem", "QuoteLineItem", "Quote", "OpportunityHistory"}

// Corporate returns the corporate currency, or false in a single-currency
// tenant.
func (s Snapshot) Corporate() (Currency, bool) {
	for _, c := range s.Currencies {
		if c.Corporate {
			return c, true
		}
	}
	return Currency{}, false
}

// CurrencyByCode returns the tenant currency with code.
func (s Snapshot) CurrencyByCode(code string) (Currency, bool) {
	for _, c := range s.Currencies {
		if c.Code == code {
			return c, true
		}
	}
	return Currency{}, false
}

// HasCurrency reports whether o carries CurrencyIsoCode in this snapshot.
func HasCurrency(o Object) bool {
	return slices.ContainsFunc(o.Fields, func(f Field) bool { return f.Name == CurrencyField && f.Column == currencyColumn })
}

// loadCurrencies reads the tenant's currencies and, when multi-currency is
// on, adds CurrencyIsoCode, User.DefaultCurrencyIsoCode and CurrencyType to
// the snapshot. The catalog tables never hold them, so new and upgraded
// tenants stay identical and turning the feature on changes no definitions.
func loadCurrencies(ctx context.Context, tx pgx.Tx, s *Snapshot) error {
	if !s.MultiCurrency {
		return nil
	}
	rows, e := tx.Query(ctx, "SELECT iso_code,conversion_rate::text,decimal_places,is_active,is_corporate FROM sc_setup.currency_types WHERE tenant_id=$1 ORDER BY iso_code", s.Tenant)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var c Currency
		if e = rows.Scan(&c.Code, &c.Rate, &c.Decimals, &c.Active, &c.Corporate); e != nil {
			return e
		}
		c.Rate = trimRate(c.Rate)
		s.Currencies = append(s.Currencies, c)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	applyCurrencies(s)
	return nil
}

// trimRate drops trailing zeros from a numeric(18,6) rate: 1.500000 → 1.5.
func trimRate(r string) string {
	if strings.Contains(r, ".") {
		r = strings.TrimRight(strings.TrimRight(r, "0"), ".")
	}
	return r
}

func applyCurrencies(s *Snapshot) {
	values := make([]PicklistValue, len(s.Currencies))
	for i, c := range s.Currencies {
		values[i] = PicklistValue{Active: c.Active, Label: c.Code, Value: c.Code}
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		switch {
		case o.Name == "User" && o.Schema == SetupSchema:
			f := setupField("DefaultCurrencyIsoCode", "User Currency", "default_currency_iso_code", fieldtype.Picklist, 3, true, true)
			f.PicklistValues, f.RestrictedPicklist = values, true
			o.Fields = append(o.Fields, withID(Complete(f), o.ID))
		case o.Schema == "sc_records" || (o.Schema == "public" && slices.Contains(currencyTables, o.Table)):
			edit := !slices.Contains(readOnlyCurrency, o.Name)
			f := setupField(CurrencyField, "Currency ISO Code", currencyColumn, fieldtype.Picklist, 3, false, edit)
			f.PicklistValues, f.RestrictedPicklist = values, true
			f = Complete(f)
			f.DefaultedOnCreate = true
			o.Fields = append(o.Fields, withID(f, o.ID))
		}
	}
	ct := currencyTypeDefinition()
	ct.Tenant, ct.ID = s.Tenant, syntheticID("object", s.Tenant, CurrencyTypeObject)
	for j := range ct.Fields {
		ct.Fields[j] = withID(ct.Fields[j], ct.ID)
	}
	at := len(s.Objects)
	for i, o := range s.Objects {
		if strings.ToLower(o.Name) > strings.ToLower(CurrencyTypeObject) {
			at = i
			break
		}
	}
	s.Objects = slices.Insert(s.Objects, at, ct)
}

// withID gives a synthetic field a stable ID derived from its object.
func withID(f Field, object string) Field {
	f.ID = syntheticID("field", object, f.Name)
	return f
}

func syntheticID(parts ...string) string {
	sum := sha256.Sum256([]byte("currency:" + strings.Join(parts, ":")))
	return hex.EncodeToString(sum[:16])
}

// currencyTypeDefinition is CurrencyType (S1): IsoCode is set on create
// only; the object can't be deleted.
func currencyTypeDefinition() Object {
	iso := setupField("IsoCode", "Currency ISO Code", "iso_code", fieldtype.Picklist, 3, false, true)
	iso.Updateable, iso.PicklistValues, iso.RestrictedPicklist, iso.NameField = false, picklist(ISOCodes()...), true, true
	rate := setupField("ConversionRate", "Conversion Rate", "conversion_rate", fieldtype.Number, 0, false, true)
	rate.Precision, rate.Scale = 18, 6
	places := setupField("DecimalPlaces", "Decimal Places", "decimal_places", fieldtype.Number, 0, false, true)
	places.Type, places.Precision, places.Digits = "int", 1, 1
	o := Object{Name: CurrencyTypeObject, Label: "Currency Type", PluralLabel: "Currency Types", Schema: SetupSchema, Table: "currency_types", Prefix: "01L",
		Standard: true, Createable: true, Updateable: true, Queryable: true, Fields: []Field{
			{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}, iso, rate, places,
			setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, true),
			setupField("IsCorporate", "Corporate Currency", "is_corporate", fieldtype.Checkbox, 0, false, true),
			setupLookup("CreatedById", "Created By ID", "created_by", "User", "CreatedBy", "", "Restrict", true, false, false),
			setupField("CreatedDate", "Created Date", "created_at", fieldtype.DateTime, 0, false, false),
			setupLookup("LastModifiedById", "Last Modified By ID", "modified_by", "User", "LastModifiedBy", "", "Restrict", true, false, false),
			setupField("LastModifiedDate", "Last Modified Date", "modified_at", fieldtype.DateTime, 0, false, false),
			setupField("SystemModstamp", "System Modstamp", "modified_at", fieldtype.DateTime, 0, false, false),
		}}
	for i := range o.Fields {
		o.Fields[i] = Complete(o.Fields[i])
	}
	return o
}
