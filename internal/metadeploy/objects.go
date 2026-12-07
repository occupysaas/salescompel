package metadeploy

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"strconv"
	"strings"
)

func noop(context.Context, pgx.Tx) (bool, bool, error) { return false, false, nil }
func object(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	n := c.Node
	o, err := s.Object(c.FullName)
	exists := err == nil
	if n.Child("customSettingsType") != nil || (!strings.HasSuffix(c.FullName, "__c") && !exists) {
		s.whole[c.FullName] = true
		return stored(ctx, s, c)
	}
	if o.Standard {
		return nil, &Step{noop}
	}
	in := metadata.ObjectInput{Name: c.FullName, Label: n.Value("label"), PluralLabel: n.Value("pluralLabel")}
	nameLabel := ""
	if nf := n.Child("nameField"); nf != nil {
		in.NameType = nf.Value("type")
		in.DisplayFormat = nf.Value("displayFormat")
		in.StartingNumber, _ = strconv.ParseInt(nf.Value("startingNumber"), 10, 64)
		nameLabel = nf.Value("label")
	}
	if exists {
		if in.Label == "" {
			in.Label = o.Label
		}
		if in.PluralLabel == "" {
			in.PluralLabel = o.PluralLabel
		}
		f, _ := s.Field(o.Name, "Name")
		if in.NameType != "" && string(f.Kind()) != in.NameType {
			return failure(c, "Changing the name field type is not supported by SalesCompel")
		}
	} else {
		if err := metadata.ValidateObjectInput(in); err != nil {
			return failure(c, err.Error())
		}
		// Later components (layouts, permissions) may name the standard fields.
		fields, err := metadata.NewObjectFields(in)
		if err != nil {
			return failure(c, err.Error())
		}
		s.Objects = append(s.Objects, metadata.Object{Name: c.FullName, Label: in.Label, PluralLabel: in.PluralLabel, Schema: "sc_records", Table: "pending", Fields: fields})
	}
	access := map[string]string{"ReadWrite": "Edit", "Read": "Read", "Private": "None"}[n.Value("sharingModel")]
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		changed := false
		actual := o
		if !exists {
			var err error
			actual, err = metadata.CreateObjectTx(ctx, tx, s.Tenant, in)
			if err != nil {
				return false, false, err
			}
			changed = true
		}
		if exists || nameLabel != "" {
			updated, err := metadata.UpdateObjectLabelsTx(ctx, tx, s.Tenant, c.FullName, in.Label, in.PluralLabel, nameLabel)
			if err != nil {
				return false, false, err
			}
			changed = changed || updated
		}
		if access != "" {
			tag, err := tx.Exec(ctx, `insert into sc_sharing.object_settings values($1,$2,$3) on conflict(tenant_id,object_id) do update set internal_access=excluded.internal_access where object_settings.internal_access<>excluded.internal_access`, s.Tenant, actual.ID, access)
			if err != nil {
				return false, false, err
			}
			changed = changed || tag.RowsAffected() > 0
		}
		return changed, !exists, nil
	}}
}
