package reconcile

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

func mappingOnly(obj string) bool {
	switch obj {
	case "User", "Organization", "Profile", "PermissionSet", "UserRole", "Group", "RecordType":
		return true
	}
	return false
}

func (c *objectCheck) users(ctx context.Context, tx pgx.Tx, m Mapper, r inputRow) error {
	if c.obj.Name == "User" && fieldCell(c.header, r.cells, "Id") == "" {
		return c.add(ctx, c.obj.Name, Difference{Row: r.n, Code: CodeUserUnmapped, Fields: []string{"Id"}}, false)
	}
	for i, h := range c.header {
		user := c.obj.Name == "User" && strings.EqualFold(h, "Id")
		owner := strings.EqualFold(h, "OwnerId") || strings.EqualFold(h, "CreatedById") || strings.EqualFold(h, "LastModifiedById")
		if !owner && !user {
			continue
		}
		id := strings.TrimSpace(rowCell(r.cells, i))
		if owner && !strings.HasPrefix(id, "005") {
			continue
		}
		_, obj, _, ok, err := m.Map(ctx, tx, id)
		if err != nil {
			return err
		}
		if !ok || obj != "User" {
			if err = c.add(ctx, c.obj.Name, Difference{Row: r.n, SourceID: sourceKey(fieldCell(c.header, r.cells, "Id")), Code: CodeUserUnmapped, Fields: []string{h}}, false); err != nil {
				return err
			}
		}
	}
	return nil
}
