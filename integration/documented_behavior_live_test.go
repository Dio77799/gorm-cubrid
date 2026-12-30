//go:build integration

package integration

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
)

// CUBRID runs DDL inside the transaction, unlike MySQL, which commits before
// each DDL statement: rolling back removes the new table and the earlier row.
func TestAutoMigrateRollsBackWithTransaction(t *testing.T) {
	db := open(t)
	existing := newTable(t, db)
	created := fmt.Sprintf("gorm_live_ddl_%d", time.Now().UnixNano())
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS `" + created + "`") })

	stop := errors.New("stop")
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Table(existing).Create(&liveUser{Name: "before DDL"}).Error; err != nil {
			return err
		}
		if err := tx.Table(created).AutoMigrate(&liveUser{}); err != nil {
			return err
		}
		if !tx.Migrator().HasTable(created) {
			t.Error("table is missing inside its own transaction")
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("Transaction: %v", err)
	}
	// Not HasTable: it also returns false when the lookup fails.
	var tables int64
	lookup := db.Raw("SELECT count(*) FROM db_class WHERE class_name = ?", created).Scan(&tables)
	if lookup.Error != nil || tables != 0 {
		t.Errorf("tables left after the rollback: %d, %v; want 0", tables, lookup.Error)
	}
	var rows int64
	if err := db.Table(existing).Count(&rows).Error; err != nil || rows != 0 {
		t.Errorf("rows written before the DDL: %d, %v; want 0", rows, err)
	}
}

var errKeep = errors.New("keep this row")

type hookRow struct {
	ID    int
	Name  string `gorm:"size:16"`
	Found bool   `gorm:"-"`
}

func (r *hookRow) BeforeCreate(*gorm.DB) error { r.Name += "+create"; return nil }
func (r *hookRow) AfterFind(*gorm.DB) error    { r.Found = true; return nil }
func (r *hookRow) BeforeUpdate(tx *gorm.DB) error {
	// The column name, not "Name": GORM would keep both keys of the update and
	// assign the column twice, which CUBRID refuses.
	tx.Statement.SetColumn("name", "hooked")
	return nil
}
func (r *hookRow) AfterDelete(*gorm.DB) error { return errKeep }

// Hooks change what is stored, and an error from a hook undoes the statement.
func TestHooks(t *testing.T) {
	db := open(t)
	table := fmt.Sprintf("gorm_live_hooks_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&hookRow{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE `" + table + "`") })
	check := func(step, want string) {
		t.Helper()
		var got hookRow
		if err := db.Table(table).First(&got).Error; err != nil || got.Name != want || !got.Found {
			t.Fatalf("%s: read %+v, error %v, want name %q and Found", step, got, err, want)
		}
	}

	row := hookRow{Name: "a"}
	if err := db.Table(table).Create(&row).Error; err != nil {
		t.Fatalf("Create: %v", err)
	}
	check("BeforeCreate", "a+create")
	if err := db.Table(table).Model(&row).Update("name", "b").Error; err != nil {
		t.Fatalf("Update: %v", err)
	}
	check("BeforeUpdate", "hooked")
	if err := db.Table(table).Delete(&row).Error; !errors.Is(err, errKeep) {
		t.Fatalf("Delete: error %v, want %v", err, errKeep)
	}
	check("AfterDelete", "hooked")
}

// Column types named in a tag: those for JSON and bytes that the README recommends, and
// those that bool and unsigned fields needed before their default mapping worked.
func TestDocumentedColumnTypes(t *testing.T) {
	type row struct {
		ID      int
		Enabled bool   `gorm:"type:smallint"`
		Port    uint16 `gorm:"type:integer"`
		Counter uint32 `gorm:"type:bigint"`
		Payload string `gorm:"type:json"`
		Thumb   []byte `gorm:"type:bit varying(8000)"`
	}
	db := open(t)
	table := fmt.Sprintf("gorm_live_types_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&row{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE `" + table + "`") })

	want := row{Enabled: true, Port: 65535, Counter: 4294967295, Payload: `{"a":1}`, Thumb: []byte{0, 1, 255}}
	if err := db.Table(table).Create(&want).Error; err != nil {
		t.Fatalf("Create: %v", err)
	}
	var got row
	if err := db.Table(table).First(&got, want.ID).Error; err != nil {
		t.Fatalf("First: %v", err)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("read %+v, want %+v", got, want)
	}
	var a int
	if err := db.Table(table).Select("JSON_EXTRACT(payload, '$.a')").Scan(&a).Error; err != nil || a != 1 {
		t.Errorf("JSON_EXTRACT = %d, %v; want 1", a, err)
	}
}
