package cubrid

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

type limitedRow struct {
	ID   int
	Name string
}

type limitedChild struct {
	ID              int
	LimitedParentID int
}

type limitedParent struct {
	ID       int
	Name     string
	Children []limitedChild
}

type limitedSoftParent struct {
	ID        int
	DeletedAt gorm.DeletedAt
	Children  []limitedChild `gorm:"foreignKey:LimitedParentID"`
}

type limitedSoftRow struct {
	ID        int
	Name      string
	DeletedAt gorm.DeletedAt
}

// tenantID only adds a condition to a delete, so the delete stays a DELETE.
type tenantID int

func (tenantID) DeleteClauses(f *schema.Field) []clause.Interface {
	return []clause.Interface{clause.Where{Exprs: []clause.Expression{
		clause.Eq{Column: clause.Column{Name: f.DBName}, Value: 7}}}}
}

// scopedID adds its condition through GORM's StatementModifier interface, which
// gorm.DeletedAt uses to replace the statement.
type scopedID int

func (scopedID) DeleteClauses(*schema.Field) []clause.Interface {
	return []clause.Interface{scopeClause{}}
}

type scopeClause struct{ clause.Where }

func (scopeClause) Name() string { return "" }
func (scopeClause) ModifyStatement(stmt *gorm.Statement) {
	stmt.AddClause(clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "scope_id = 7"}}})
}

// archivedFlag marks a row as archived, and deletes it for good when the given
// model is archived already. mark builds the UPDATE, with a comment in front.
type archivedFlag bool

func (archivedFlag) DeleteClauses(*schema.Field) []clause.Interface {
	return []clause.Interface{archiveClause{}}
}

type archiveClause struct{ clause.Where }

func (archiveClause) Name() string { return "" }
func (archiveClause) ModifyStatement(stmt *gorm.Statement) {
	if stmt.SQL.Len() == 0 && !stmt.ReflectValue.FieldByName("Archived").Bool() {
		stmt.WriteString("/* archive */ ")
		stmt.AddClauseIfNotExists(clause.Update{})
		stmt.AddClause(clause.Set{{Column: clause.Column{Name: "archived"}, Value: 1}})
		stmt.Build("UPDATE", "SET", "WHERE", "ORDER BY", "LIMIT")
	}
}

type limitedArchivedRow struct {
	ID       int
	Archived archivedFlag
}

type limitedTenantRow struct {
	ID       int
	TenantID tenantID
}

type limitedScopedRow struct {
	ID      int
	ScopeID scopedID
}

type limitedTenantSoftRow struct {
	ID        int
	TenantID  tenantID
	DeletedAt gorm.DeletedAt
}

// limitedHookRow has a hook that writes before the delete itself.
type limitedHookRow struct{ ID int }

func (*limitedHookRow) BeforeDelete(tx *gorm.DB) error {
	return tx.Exec("DELETE FROM dependents").Error
}

// limitedLateRow has a hook that limits the delete that called it.
type limitedLateRow struct{ ID int }

func (*limitedLateRow) BeforeDelete(tx *gorm.DB) error {
	tx.Statement.AddClause(clause.OrderBy{Columns: []clause.OrderByColumn{{Column: clause.PrimaryColumn}}})
	one := 1
	tx.Statement.AddClause(clause.Limit{Limit: &one})
	return nil
}

// A dropped LIMIT turns "change one row" into "change every matching row".
func TestLimitAndOrderOnUpdateAndDelete(t *testing.T) {
	db, err := gorm.Open(New(Config{Conn: lockPool{}, SkipPing: true}),
		&gorm.Config{DryRun: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	where := func() *gorm.DB { return db.Where("name = ?", "a") }

	for name, tc := range map[string]struct {
		tx   *gorm.DB
		want string
	}{
		"update limit": {where().Model(&limitedRow{}).Limit(2).Update("name", "b"),
			"UPDATE `limited_rows` SET `name`=? WHERE name = ? LIMIT ?"},
		"update order and limit": {where().Model(&limitedRow{}).Order("id").Limit(2).Update("name", "b"),
			"UPDATE `limited_rows` SET `name`=? WHERE name = ? ORDER BY id LIMIT ?"},
		"update without limit": {where().Model(&limitedRow{}).Update("name", "b"),
			"UPDATE `limited_rows` SET `name`=? WHERE name = ?"},
		"delete limit": {where().Limit(2).Delete(&limitedRow{}),
			"DELETE FROM `limited_rows` WHERE name = ? LIMIT ?"},
		"delete order and canceled limit": {where().Order("id").Limit(1).Limit(-1).Delete(&limitedRow{}),
			"DELETE FROM `limited_rows` WHERE name = ?"},
		"delete order without limit": {where().Order("id").Delete(&limitedRow{}),
			"DELETE FROM `limited_rows` WHERE name = ?"},
		"delete limit, added condition": {where().Limit(2).Delete(&limitedScopedRow{}),
			"DELETE FROM `limited_scoped_rows` WHERE name = ? AND scope_id = 7 LIMIT ?"},
		"soft delete with a comment, order and limit": {where().Order("id").Limit(2).Delete(&limitedArchivedRow{}),
			"/* archive */ UPDATE `limited_archived_rows` SET `archived`=? WHERE name = ? ORDER BY id LIMIT ?"},
		// The server refuses this one: it has no DELETE ... ORDER BY.
		"real delete that was taken for a soft delete": {where().Order("id").Limit(2).Delete(&limitedArchivedRow{Archived: true}),
			"DELETE FROM `limited_archived_rows` WHERE name = ? ORDER BY id LIMIT ?"},
	} {
		if tc.tx.Error != nil {
			t.Errorf("%s: %v", name, tc.tx.Error)
		}
		if got := strings.TrimSpace(tc.tx.Statement.SQL.String()); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
		vars := tc.tx.Statement.Vars
		if strings.HasSuffix(tc.want, "LIMIT ?") && vars[len(vars)-1] != 2 {
			t.Errorf("%s: bound values %v, want the limit 2 last", name, vars)
		}
	}

	for name, model := range map[string]interface{}{
		"soft delete":                  &limitedSoftRow{},
		"soft delete, added condition": &limitedTenantSoftRow{},
	} {
		soft := where().Order("id").Limit(2).Delete(model)
		if got, vars := soft.Statement.SQL.String(), soft.Statement.Vars; soft.Error != nil ||
			!strings.HasPrefix(got, "UPDATE ") || !strings.HasSuffix(got, "ORDER BY id LIMIT ?") || vars[len(vars)-1] != 2 {
			t.Errorf("%s: got %q, bound values %v, error %v", name, got, vars, soft.Error)
		}
	}

	// The check must not write to the model that the caller passed.
	refused := limitedSoftParent{ID: 1}
	if err := db.Select("Children").Order("id").Limit(1).Delete(&refused).Error; err == nil || refused.DeletedAt.Valid {
		t.Errorf("refused soft delete: error %v, model %+v", err, refused)
	}
}

type countingPool struct {
	lockPool
	sent []string
}

func (p *countingPool) ExecContext(_ context.Context, query string, _ ...interface{}) (sql.Result, error) {
	p.sent = append(p.sent, query)
	return driverResult{}, nil
}

type driverResult struct{}

func (driverResult) LastInsertId() (int64, error) { return 0, nil }
func (driverResult) RowsAffected() (int64, error) { return 1, nil }

// A limited delete that cannot be honored must send nothing at all, not even
// the deletes of its associations or of a hook, whoever builds the LIMIT clause.
func TestRefusedLimitedDeleteSendsNothing(t *testing.T) {
	plain := func(c clause.Clause, builder clause.Builder) { c.Build(builder) }
	for builder, builders := range map[string]map[string]clause.ClauseBuilder{
		"default builder":  nil,
		"caller's builder": {"LIMIT": plain},
	} {
		pool := &countingPool{}
		db, err := gorm.Open(New(Config{Conn: pool, SkipPing: true}), &gorm.Config{
			SkipDefaultTransaction: true, ClauseBuilders: builders, Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		for name, tx := range map[string]*gorm.DB{
			"order":                    db.Order("id").Limit(1).Delete(&limitedRow{ID: 1}),
			"order, soft row unscoped": db.Unscoped().Order("id").Limit(1).Delete(&limitedSoftRow{ID: 1}),
			"order and association":    db.Select("Children").Order("id").Limit(1).Delete(&limitedParent{ID: 1}),
			"association":              db.Select("Children").Limit(1).Delete(&[]limitedParent{{ID: 1}, {ID: 2}}),
			"all associations":         db.Select(clause.Associations).Limit(1).Delete(&[]limitedParent{{ID: 1}, {ID: 2}}),
			"association, soft parent": db.Select("Children").Limit(1).Delete(&[]limitedSoftParent{{ID: 1}, {ID: 2}}),
			"offset":                   db.Offset(1).Delete(&limitedRow{ID: 1}),
			"offset and limit":         db.Limit(1).Offset(1).Delete(&limitedRow{ID: 1}),
			"offset and association":   db.Select("Children").Offset(1).Delete(&[]limitedParent{{ID: 1}, {ID: 2}}),
			"order, added condition":   db.Order("id").Limit(1).Delete(&limitedTenantRow{ID: 1}),
			"order, added modifier":    db.Order("id").Limit(1).Delete(&limitedScopedRow{ID: 1}),
			"order, hook that writes":  db.Order("id").Limit(1).Delete(&limitedHookRow{ID: 1}),
			"order added by a hook":    db.Delete(&limitedLateRow{ID: 1}),
			"offset, soft row":         db.Offset(1).Delete(&limitedSoftRow{ID: 1}),
			"offset, soft parent":      db.Select("Children").Offset(1).Delete(&[]limitedSoftParent{{ID: 1}, {ID: 2}}),
		} {
			if tx.Error == nil || !strings.HasPrefix(tx.Error.Error(), "cubrid: ") {
				t.Errorf("%s, %s: expected an error, got %v", builder, name, tx.Error)
			}
		}
		if len(pool.sent) != 0 {
			t.Errorf("%s: refused deletes sent %q", builder, pool.sent)
		}
		if err := db.Select("Children").Delete(&limitedParent{ID: 1}).Error; err != nil || len(pool.sent) != 2 {
			t.Errorf("%s: delete with an association and no limit: error %v, sent %q", builder, err, pool.sent)
		}
	}
}
