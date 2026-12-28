// Package pgcheck implements read-only PostgreSQL deployment checks.
package pgcheck

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"
)

type TableGrants map[string][]string

// Check binds every (relation, operation) pair separately in one statement.
// A comma-delimited PostgreSQL privilege argument would accept ANY of the
// listed privileges. Require every result to be true, including on NULLs.
func (grants TableGrants) Check(ctx context.Context, db *gorm.DB) error {
	var pairs []string
	var args []any
	for table, operations := range grants {
		if len(operations) == 0 {
			return errors.New("empty table grant")
		}
		for _, op := range operations {
			switch op {
			case "SELECT", "INSERT", "UPDATE", "DELETE":
			default:
				return errors.New("invalid table operation")
			}
			pairs = append(pairs, "(?,?)")
			args = append(args, table, op)
		}
	}
	if len(pairs) == 0 {
		return errors.New("no table grants declared")
	}
	var allowed bool
	query := `SELECT bool_and(has_table_privilege(current_user, CAST(required.relation AS regclass), required.operation) IS TRUE)
 FROM (VALUES ` + strings.Join(pairs, ",") + `) AS required(relation, operation)`
	if err := db.WithContext(ctx).Raw(query, args...).Scan(&allowed).Error; err != nil {
		return err
	}
	if !allowed {
		return errors.New("runtime permission unavailable")
	}
	return nil
}
