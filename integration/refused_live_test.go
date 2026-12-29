//go:build integration

package integration

import (
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CUBRID has no RETURNING, so the dialect refuses it. Without the refusal the
// write would succeed and the caller would get no rows back.
func TestReturningOnUpdateAndDeleteChangesNothing(t *testing.T) {
	db := open(t)
	table := queryTable(t, db)
	for name, write := range map[string]func(tx *gorm.DB, rows *[]queryRow) error{
		"update": func(tx *gorm.DB, rows *[]queryRow) error {
			return tx.Model(rows).Where("kind = ?", "a").Update("n", 99).Error
		},
		"delete": func(tx *gorm.DB, rows *[]queryRow) error {
			return tx.Where("kind = ?", "a").Delete(rows).Error
		},
	} {
		var rows []queryRow
		err := write(db.Table(table).Clauses(clause.Returning{}), &rows)
		if err == nil || !strings.Contains(err.Error(), "does not support RETURNING") {
			t.Errorf("%s: error %v, want the refusal of the dialect", name, err)
		}
		if got := values(t, db, table, "n"); got != "'10','20','30','40',NULL" {
			t.Errorf("%s: the refused statement left %s", name, got)
		}
	}
}

// CUBRID cannot rename an index. The refused call must leave the old one.
func TestRefusedRenameIndexKeepsTheIndex(t *testing.T) {
	type model struct {
		ID   int
		Note string `gorm:"size:10;index:gorm_mig_note"`
	}
	db := open(t)
	table := oldTable(t, db)
	m := db.Table(table).Session(&gorm.Session{}).Migrator()
	if err := m.CreateIndex(&model{}, "gorm_mig_note"); err != nil {
		t.Fatal(err)
	}
	err := m.RenameIndex(&model{}, "gorm_mig_note", "gorm_mig_memo")
	if err == nil || !strings.Contains(err.Error(), "cannot rename index") {
		t.Errorf("RenameIndex: error %v, want the refusal of the dialect", err)
	}
	if got := catalog(t, db, table); got != oldCatalog+"gorm_mig_note" {
		t.Errorf("RenameIndex: catalog %s, want %s", got, oldCatalog+"gorm_mig_note")
	}
}
