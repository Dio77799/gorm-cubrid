//go:build integration

package integration

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

type limitedWrite struct {
	ID   int    `gorm:"primaryKey;autoIncrement"`
	Kind string `gorm:"size:16"`
	Name string `gorm:"size:16"`
}

// Limit and Order must decide how many and which rows an UPDATE or DELETE
// changes, and an ordered DELETE with a limit must change none.
func TestLimitedUpdateAndDelete(t *testing.T) {
	db := open(t)
	table := fmt.Sprintf("gorm_limited_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&limitedWrite{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE `" + table + "`") })
	tb := func() *gorm.DB { return db.Table(table) }
	rows := []limitedWrite{{Kind: "k", Name: "a"}, {Kind: "k", Name: "b"}, {Kind: "k", Name: "c"}}
	if err := tb().Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	check := func(step, want string) {
		t.Helper()
		var names []string
		if err := tb().Order("id").Pluck("name", &names).Error; err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(names); got != want {
			t.Fatalf("%s: rows %s, want %s", step, got, want)
		}
	}

	tx := tb().Where("kind = ?", "k").Order("id DESC").Limit(1).Update("name", "z")
	if tx.Error != nil || tx.RowsAffected != 1 {
		t.Fatalf("Update: error %v, rows %d", tx.Error, tx.RowsAffected)
	}
	check("Update", "[a b z]")

	if err := tb().Where("kind = ?", "k").Order("id").Limit(1).Delete(&limitedWrite{}).Error; err == nil {
		t.Error("ordered Delete with a limit returned no error")
	}
	check("refused Delete", "[a b z]")

	tx = tb().Where("kind = ? AND name <> ?", "k", "z").Limit(1).Delete(&limitedWrite{})
	if tx.Error != nil || tx.RowsAffected != 1 {
		t.Fatalf("Delete: error %v, rows %d", tx.Error, tx.RowsAffected)
	}
	var left int64
	if err := tb().Count(&left).Error; err != nil || left != 2 {
		t.Fatalf("after Delete: %d rows left, error %v, want 2", left, err)
	}
}

// A soft delete is an UPDATE, so both the order and the limit apply to it.
func TestLimitedSoftDelete(t *testing.T) {
	type softRow struct {
		ID        int
		DeletedAt gorm.DeletedAt
	}
	db := open(t)
	table := fmt.Sprintf("gorm_limited_soft_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&softRow{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE `" + table + "`") })
	if err := db.Table(table).Create(&[]softRow{{ID: 1}, {ID: 2}, {ID: 3}}).Error; err != nil {
		t.Fatal(err)
	}
	tx := db.Table(table).Where("id > ?", 0).Order("id DESC").Limit(2).Delete(&softRow{})
	if tx.Error != nil || tx.RowsAffected != 2 {
		t.Fatalf("Delete: error %v, rows %d", tx.Error, tx.RowsAffected)
	}
	var left []softRow
	if err := db.Table(table).Find(&left).Error; err != nil || len(left) != 1 || left[0].ID != 1 {
		t.Fatalf("rows left %+v, error %v, want only ID 1", left, err)
	}
}

// tenantKey only adds a condition to a delete, so the delete stays a DELETE.
type tenantKey int

func (tenantKey) DeleteClauses(f *schema.Field) []clause.Interface {
	return []clause.Interface{clause.Where{Exprs: []clause.Expression{
		clause.Eq{Column: clause.Column{Name: f.DBName}, Value: 7}}}}
}

type tenantRow struct {
	ID       int
	TenantID tenantKey
}

// The hook removes another row, so the test can see whether it ran.
func (*tenantRow) BeforeDelete(tx *gorm.DB) error {
	return tx.Session(&gorm.Session{NewDB: true}).Exec("DELETE FROM `" + tx.Statement.Table + "` WHERE id = 1").Error
}

// A model whose delete clauses only add a condition is still deleted with
// DELETE, so an order with a limit must be refused before its hook runs.
func TestLimitedDeleteWithAddedCondition(t *testing.T) {
	db := open(t).Session(&gorm.Session{SkipDefaultTransaction: true})
	table := fmt.Sprintf("gorm_limited_tenant_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&tenantRow{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE `" + table + "`") })
	if err := db.Table(table).Create(&[]tenantRow{{1, 7}, {2, 7}, {3, 7}, {4, 8}}).Error; err != nil {
		t.Fatal(err)
	}
	check := func(step, want string) {
		t.Helper()
		var ids []int
		if err := db.Table(table).Order("id").Pluck("id", &ids).Error; err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(ids); got != want {
			t.Fatalf("%s: rows %s, want %s", step, got, want)
		}
	}

	if err := db.Table(table).Where("id > ?", 0).Order("id DESC").Limit(1).Delete(&tenantRow{}).Error; err == nil {
		t.Error("ordered Delete with a limit returned no error")
	}
	check("refused Delete", "[1 2 3 4]")

	tx := db.Table(table).Where("id > ?", 2).Limit(5).Delete(&tenantRow{})
	if tx.Error != nil || tx.RowsAffected != 1 {
		t.Fatalf("Delete: error %v, rows %d", tx.Error, tx.RowsAffected)
	}
	check("Delete", "[2 4]")
}

// archivedFlag marks a row as archived, and deletes it for good when the given
// model is archived already.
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

type archivedRow struct {
	ID       int
	Archived archivedFlag `gorm:"type:int"`
}

// The value of the model decides here between UPDATE and DELETE. The DELETE
// must fail on the server instead of removing a row that the order did not ask for.
func TestLimitedDeleteDecidedByTheModel(t *testing.T) {
	db := open(t)
	table := fmt.Sprintf("gorm_limited_archive_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&archivedRow{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE `" + table + "`") })
	if err := db.Table(table).Create(&[]archivedRow{{ID: 1}, {ID: 2}, {ID: 3}}).Error; err != nil {
		t.Fatal(err)
	}
	last := func() *gorm.DB { return db.Table(table).Where("id > ?", 0).Order("id DESC").Limit(1) }

	if err := last().Delete(&archivedRow{Archived: true}).Error; err == nil {
		t.Error("ordered Delete with a limit returned no error")
	}
	var rows int64
	if err := db.Table(table).Count(&rows).Error; err != nil || rows != 3 {
		t.Fatalf("after the refused Delete: %d rows, error %v; want 3", rows, err)
	}

	if err := last().Delete(&archivedRow{}).Error; err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	var archived []int
	if err := db.Table(table).Where("archived = 1").Pluck("id", &archived).Error; err != nil {
		t.Fatal(err)
	}
	if len(archived) != 1 || archived[0] != 3 {
		t.Fatalf("archived rows %v, want [3]", archived)
	}
}
