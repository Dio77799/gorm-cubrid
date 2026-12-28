//go:build integration

package integration

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

// catalog reads columns and secondary indexes from CUBRID itself, so a migrator method
// is not checked with another migrator method.
func catalog(t *testing.T, db *gorm.DB, table string) string {
	t.Helper()
	var columns, indexes []string
	if err := db.Raw("SELECT attr_name || ' ' || data_type || '(' || CAST(prec AS VARCHAR) || ')' || "+
		"CASE is_nullable WHEN 'NO' THEN ' not null' ELSE '' END "+
		"FROM db_attribute WHERE class_name = ? ORDER BY def_order", table).Scan(&columns).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw("SELECT index_name || CASE is_unique WHEN 'YES' THEN ' unique' ELSE '' END "+
		"FROM db_index WHERE class_name = ? AND is_primary_key = 'NO' ORDER BY index_name", table).Scan(&indexes).Error; err != nil {
		t.Fatal(err)
	}
	return strings.Join(columns, ", ") + " | " + strings.Join(indexes, ", ")
}

// oldTable creates the first version of a table with plain SQL and stores a
// NULL, an empty string and a value as long as the column.
func oldTable(t *testing.T, db *gorm.DB) string {
	t.Helper()
	table := fmt.Sprintf("gorm_mig_%d", time.Now().UnixNano())
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS `" + table + "`") })
	for _, sql := range []string{
		"CREATE TABLE `" + table + "` (id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(10), note VARCHAR(10))",
		"INSERT INTO `" + table + "` (name, note) VALUES (NULL, 'same'), ('', 'same'), ('0123456789', 'x')",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	return table
}

// State of oldTable: columns, then secondary indexes, then the name column.
const oldCatalog = "id BIGINT(19) not null, name STRING(10), note STRING(10) | "

// values returns one column of every row by id; NULL and an empty string stay different.
func values(t *testing.T, db *gorm.DB, table, column string) string {
	t.Helper()
	var found []sql.NullString
	if err := db.Table(table).Order("id").Pluck(column, &found).Error; err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(found))
	for i, v := range found {
		out[i] = "NULL"
		if v.Valid {
			out[i] = "'" + v.String + "'"
		}
	}
	return strings.Join(out, ",")
}

const oldNames = "NULL,'','0123456789'"

// Every step changes only the named object, and the rows stay as they were.
func TestMigratorOperationsChangeTheCatalog(t *testing.T) {
	type model struct {
		ID    int
		Name  string `gorm:"size:20"`
		Note  string `gorm:"size:10;index:gorm_mig_note"`
		Added int
	}
	db := open(t)
	table := oldTable(t, db)
	renamed := table + "_new"
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS `" + renamed + "`") })
	m := db.Table(table).Session(&gorm.Session{}).Migrator()

	const id = "id BIGINT(19) not null, "
	for _, step := range []struct {
		name string
		run  func() error
		want string
	}{
		{"AlterColumn", func() error { return m.AlterColumn(&model{}, "Name") },
			id + "name STRING(20), note STRING(10) | "},
		{"AddColumn", func() error { return m.AddColumn(&model{}, "Added") },
			id + "name STRING(20), note STRING(10), added BIGINT(19) | "},
		{"CreateIndex", func() error { return m.CreateIndex(&model{}, "gorm_mig_note") },
			id + "name STRING(20), note STRING(10), added BIGINT(19) | gorm_mig_note"},
		{"RenameColumn", func() error { return m.RenameColumn(&model{}, "note", "memo") },
			id + "name STRING(20), memo STRING(10), added BIGINT(19) | gorm_mig_note"},
		{"DropIndex", func() error { return m.DropIndex(&model{}, "gorm_mig_note") },
			id + "name STRING(20), memo STRING(10), added BIGINT(19) | "},
		{"DropColumn", func() error { return m.DropColumn(&model{}, "added") },
			id + "name STRING(20), memo STRING(10) | "},
	} {
		if err := step.run(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got := catalog(t, db, table); got != step.want {
			t.Fatalf("%s: catalog\n %s\nwant\n %s", step.name, got, step.want)
		}
	}
	if err := m.RenameTable(table, renamed); err != nil {
		t.Fatalf("RenameTable: %v", err)
	}
	if got := catalog(t, db, table); got != " | " {
		t.Errorf("the old name still has %s", got)
	}
	if got := values(t, db, renamed, "name"); got != oldNames {
		t.Errorf("rows after all steps: %s, want %s", got, oldNames)
	}
}

// CUBRID 11.0, 11.2 and 11.4 refuse a change that the stored rows do not fit.
// Neither the column nor a row may differ afterwards. This test fails on 10.2:
// there the server cuts the long value and turns NULL into an empty string.
func TestRefusedChangeKeepsColumnAndRows(t *testing.T) {
	type shorter struct {
		ID   int
		Name string `gorm:"size:5"`
	}
	type notNull struct {
		ID   int
		Name string `gorm:"size:10;not null"`
	}
	type uniqueNote struct {
		ID   int
		Note string `gorm:"size:10;uniqueIndex:gorm_mig_unique"`
	}
	db := open(t)
	table := oldTable(t, db)
	for name, run := range map[string]func(*gorm.DB) error{
		"shorter column":       func(tx *gorm.DB) error { return tx.AutoMigrate(&shorter{}) },
		"NOT NULL with a NULL": func(tx *gorm.DB) error { return tx.Migrator().AlterColumn(&notNull{}, "Name") },
		"unique with repeats":  func(tx *gorm.DB) error { return tx.AutoMigrate(&uniqueNote{}) },
	} {
		if err := run(db.Table(table)); err == nil {
			t.Errorf("%s: no error", name)
		}
		if got := catalog(t, db, table); got != oldCatalog {
			t.Errorf("%s: catalog %s, want %s", name, got, oldCatalog)
		}
		if got := values(t, db, table, "name"); got != oldNames {
			t.Errorf("%s: rows %s, want %s", name, got, oldNames)
		}
	}
}

// AutoMigrate adds a column and then fails. Alone it keeps the new column;
// inside a transaction the rollback removes it.
func TestFailedAutoMigrateAloneAndInTransaction(t *testing.T) {
	type next struct {
		ID    int
		Extra int
		Name  string `gorm:"size:5"`
	}
	db := open(t)

	table := oldTable(t, db)
	err := db.Transaction(func(tx *gorm.DB) error { return tx.Table(table).AutoMigrate(&next{}) })
	if err == nil {
		t.Fatal("transaction: no error")
	}
	if got := catalog(t, db, table); got != oldCatalog {
		t.Errorf("transaction: catalog %s, want %s", got, oldCatalog)
	}

	if err := db.Table(table).AutoMigrate(&next{}); err == nil {
		t.Fatal("alone: no error")
	}
	want := strings.Replace(oldCatalog, " | ", ", extra BIGINT(19) | ", 1)
	if got := catalog(t, db, table); got != want {
		t.Errorf("alone: catalog %s, want %s", got, want)
	}
}

// ALTER TABLE, DROP INDEX and DROP TABLE belong to the
// transaction. A second connection checks what the rollback left.
func TestSchemaChangesRollBack(t *testing.T) {
	type model struct {
		ID    int
		Name  string `gorm:"size:10"`
		Note  string `gorm:"size:10;index:gorm_mig_note"`
		Added int
	}
	db := open(t)
	table := oldTable(t, db)
	if err := db.Table(table).Migrator().CreateIndex(&model{}, "gorm_mig_note"); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop")
	for name, change := range map[string]func(gorm.Migrator) error{
		"ALTER TABLE": func(m gorm.Migrator) error { return m.AddColumn(&model{}, "Added") },
		"DROP INDEX":  func(m gorm.Migrator) error { return m.DropIndex(&model{}, "gorm_mig_note") },
		"DROP TABLE":  func(m gorm.Migrator) error { return m.DropTable(table) },
	} {
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := change(tx.Table(table).Migrator()); err != nil {
				return err
			}
			if got := catalog(t, tx, table); got == oldCatalog+"gorm_mig_note" {
				t.Errorf("%s changed nothing", name)
			}
			return stop
		})
		if !errors.Is(err, stop) {
			t.Fatalf("%s: %v", name, err)
		}
		other := open(t)
		if got := catalog(t, other, table); got != oldCatalog+"gorm_mig_note" {
			t.Errorf("%s after rollback: catalog %s", name, got)
		}
		if got := values(t, other, table, "name"); got != oldNames {
			t.Errorf("%s after rollback: rows %s, want %s", name, got, oldNames)
		}
	}
}
