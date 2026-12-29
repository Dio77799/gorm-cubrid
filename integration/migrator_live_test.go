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

// A foreign key and a unique constraint are added to and dropped from a table
// with rows. Only the named constraint changes, and it works while it is there.
func TestConstraintsAreAddedAndDropped(t *testing.T) {
	type Team struct{ ID int }
	type Member struct {
		ID     int
		TeamID *int
		Team   *Team
		Code   *string `gorm:"size:10;unique"`
		Note   string  `gorm:"size:10;unique"`
	}
	db := openTranslating(t)
	db.Config.NamingStrategy = namingWithSuffix(fmt.Sprint(time.Now().UnixNano()))
	teams, members := db.NamingStrategy.TableName("Team"), db.NamingStrategy.TableName("Member")
	createTables(t, db, []string{teams, members},
		"CREATE TABLE `"+teams+"` (id BIGINT PRIMARY KEY)",
		"CREATE TABLE `"+members+"` (id BIGINT PRIMARY KEY, team_id BIGINT, code VARCHAR(10), note VARCHAR(10))")
	for _, sql := range []string{
		"INSERT INTO `" + teams + "` VALUES (1)",
		"INSERT INTO `" + members + "` VALUES (1, 1, '0123456789', 'same'), (2, NULL, NULL, 'same'), (3, 1, '', 'x')",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	const columns = "id BIGINT(19) not null, team_id BIGINT(19), code STRING(10), note STRING(10) | "
	foreign, unique := "fk_"+members+"_team", "uni_"+members+"_code"
	none, one := 99, 1
	undo := errors.New("undo, so that the next step sees the same rows")
	for _, step := range []struct {
		name string
		run  func(gorm.Migrator) error
		want string
		// Whether the server now refuses an unknown team and a repeated code.
		foreign, unique bool
	}{
		{"CreateConstraint, foreign key", func(m gorm.Migrator) error { return m.CreateConstraint(&Member{}, "Team") },
			columns + foreign, true, false},
		{"CreateConstraint, unique", func(m gorm.Migrator) error { return m.CreateConstraint(&Member{}, "Code") },
			columns + foreign + ", " + unique + " unique", true, true},
		{"DropConstraint, foreign key", func(m gorm.Migrator) error { return m.DropConstraint(&Member{}, "Team") },
			columns + unique + " unique", false, true},
		{"DropConstraint, unique", func(m gorm.Migrator) error { return m.DropConstraint(&Member{}, unique) },
			columns, false, false},
	} {
		if err := step.run(db.Migrator()); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got := catalog(t, db, members); got != step.want {
			t.Fatalf("%s: catalog\n %s\nwant\n %s", step.name, got, step.want)
		}
		if got := db.Migrator().HasConstraint(&Member{}, foreign); got != step.foreign {
			t.Errorf("%s: HasConstraint(%s) = %v", step.name, foreign, got)
		}
		if got := db.Migrator().HasConstraint(&Member{}, unique); got != step.unique {
			t.Errorf("%s: HasConstraint(%s) = %v", step.name, unique, got)
		}
		insert := func(member Member) error {
			return db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Omit("Team").Create(&member).Error; err != nil {
					return err
				}
				return undo
			})
		}
		code := "0123456789"
		wantForeign, wantUnique := undo, undo
		if step.foreign {
			wantForeign = gorm.ErrForeignKeyViolated
		}
		if step.unique {
			wantUnique = gorm.ErrDuplicatedKey
		}
		if err := insert(Member{ID: 4, TeamID: &none}); !errors.Is(err, wantForeign) {
			t.Errorf("%s: insert for an unknown team: %v, want %v", step.name, err, wantForeign)
		}
		if err := insert(Member{ID: 4, TeamID: &one, Code: &code}); !errors.Is(err, wantUnique) {
			t.Errorf("%s: insert of a repeated code: %v, want %v", step.name, err, wantUnique)
		}
	}

	// The stored notes repeat, so this constraint cannot be added.
	if err := db.Migrator().CreateConstraint(&Member{}, "Note"); !errors.Is(err, gorm.ErrDuplicatedKey) {
		t.Errorf("unique constraint on repeated values: %v, want gorm.ErrDuplicatedKey", err)
	}
	if got := catalog(t, db, members); got != columns {
		t.Errorf("after the refused constraint: catalog %s, want %s", got, columns)
	}
	if got := values(t, db, members, "code"); got != "'0123456789',NULL,''" {
		t.Errorf("rows after all steps: %s", got)
	}
}

// A view shows the rows of its query, is not a table for the migrator, is only
// replaced on request, and leaves its table alone when it is dropped.
func TestViewsAreCreatedReplacedAndDropped(t *testing.T) {
	db := open(t)
	table := queryTable(t, db)
	view := table + "_view"
	t.Cleanup(func() {
		if err := db.Exec("DROP VIEW IF EXISTS `" + view + "`").Error; err != nil {
			t.Errorf("drop %s: %v", view, err)
		}
	})
	check := func(step, want string) {
		t.Helper()
		var class []string
		if err := db.Raw("SELECT class_type FROM db_class WHERE class_name = ?", view).Scan(&class).Error; err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(class) != "[VCLASS]" {
			t.Fatalf("%s: the catalog has %v under the name of the view, want [VCLASS]", step, class)
		}
		var ids []int
		if err := db.Raw("SELECT id FROM `" + view + "` ORDER BY id").Scan(&ids).Error; err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(ids); got != want {
			t.Fatalf("%s: rows %s, want %s", step, got, want)
		}
	}
	large := gorm.ViewOption{Query: db.Table(table).Where("n > ?", 20)}
	kindA := gorm.ViewOption{Query: db.Table(table).Where("kind = ?", "a")}

	if err := db.Migrator().CreateView(view, large); err != nil {
		t.Fatalf("CreateView: %v", err)
	}
	check("CreateView", "[3 4]")
	if db.Migrator().HasTable(view) {
		t.Error("HasTable reports the view as a table")
	}
	if err := db.Migrator().CreateView(view, kindA); err == nil {
		t.Error("CreateView of an existing view without Replace: no error")
	}
	check("refused CreateView", "[3 4]")
	kindA.Replace = true
	if err := db.Migrator().CreateView(view, kindA); err != nil {
		t.Fatalf("CreateView with Replace: %v", err)
	}
	check("CreateView with Replace", "[1 2]")

	if err := db.Migrator().DropView(view); err != nil {
		t.Fatalf("DropView: %v", err)
	}
	var left int64
	if err := db.Raw("SELECT count(*) FROM db_class WHERE class_name = ?", view).Scan(&left).Error; err != nil || left != 0 {
		t.Errorf("after DropView: %d entries in the catalog, error %v, want 0", left, err)
	}
	if got := values(t, db, table, "n"); got != "'10','20','30','40',NULL" {
		t.Errorf("rows of the table after DropView: %s", got)
	}
}
