//go:build integration

package integration

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type upserted struct {
	ID   int    `gorm:"primaryKey;autoIncrement"`
	Code string `gorm:"size:32;unique"`
	Name string `gorm:"size:64"`
}

// DoNothing, a batch with differing values, UpdateAll and Save() must write the
// expected rows, and a duplicate must not leave a made-up ID behind.
func TestUpsert(t *testing.T) {
	db := open(t)
	table := fmt.Sprintf("gorm_upsert_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&upserted{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE `" + table + "`") })
	tb := func() *gorm.DB { return db.Table(table) }
	check := func(step, want string) {
		t.Helper()
		var rows []upserted
		if err := tb().Order("code").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, r := range rows {
			got += r.Code + "=" + r.Name + ";"
		}
		if got != want {
			t.Fatalf("%s: rows %q, want %q", step, got, want)
		}
	}
	first := upserted{Code: "a", Name: "one"}
	if err := tb().Create(&first).Error; err != nil {
		t.Fatal(err)
	}

	duplicate := upserted{Code: "a", Name: "two"}
	tx := tb().Clauses(clause.OnConflict{DoNothing: true}).Create(&duplicate)
	if tx.Error != nil || tx.RowsAffected != 0 || duplicate.ID != 0 {
		t.Fatalf("DoNothing: error %v, rows %d, id %d", tx.Error, tx.RowsAffected, duplicate.ID)
	}
	check("DoNothing", "a=one;")

	batch := []upserted{{Code: "a", Name: "three"}, {Code: "b", Name: "bee"}}
	err := tb().Clauses(clause.OnConflict{DoUpdates: clause.AssignmentColumns([]string{"name"})}).Create(&batch).Error
	if err != nil {
		t.Fatalf("DoUpdates: %v", err)
	}
	if batch[0].ID != 0 || batch[1].ID == 0 {
		t.Fatalf("DoUpdates ids = %d, %d; want none for the duplicate and one for the new row", batch[0].ID, batch[1].ID)
	}
	check("DoUpdates", "a=three;b=bee;")

	all := []upserted{{ID: batch[1].ID, Code: "b", Name: "all"}, {Code: "c", Name: "sea"}}
	if err := tb().Clauses(clause.OnConflict{UpdateAll: true}).Create(&all).Error; err != nil {
		t.Fatalf("UpdateAll: %v", err)
	}
	check("UpdateAll", "a=three;b=all;c=sea;")

	first.Name = "saved"
	if err := tb().Save(&first).Error; err != nil {
		t.Fatalf("Save: %v", err)
	}
	check("Save", "a=saved;b=all;c=sea;")
}

type upsertRequired struct {
	ID   int     `gorm:"primaryKey;autoIncrement"`
	Name *string `gorm:"size:32;not null"`
}

// The second of three rows fails. RowsAffected counts the row before it only,
// and GORM's default transaction undoes that row.
func TestUpsertRowsAffectedAfterFailure(t *testing.T) {
	db := open(t)
	table := fmt.Sprintf("gorm_upsert_required_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&upsertRequired{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE `" + table + "`") })
	name := "a"
	tx := db.Table(table).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&[]upsertRequired{{Name: &name}, {Name: nil}, {Name: &name}})
	if tx.Error == nil || tx.RowsAffected != 1 {
		t.Errorf("error %v, RowsAffected %d; want an error and 1", tx.Error, tx.RowsAffected)
	}
	var count int64
	if err := db.Table(table).Count(&count).Error; err != nil || count != 0 {
		t.Errorf("%d rows, error %v; want none", count, err)
	}
}

type vOwner struct {
	ID   int    `gorm:"primaryKey;autoIncrement"`
	Name string `gorm:"size:32"`
	Pets []vPet
}

type vPet struct {
	ID       int `gorm:"primaryKey;autoIncrement"`
	VOwnerID int
	Name     string `gorm:"size:32"`
}

// Saving several parents with their children upserts rows whose foreign keys
// differ.
func TestAssociationSaveOfSeveralParents(t *testing.T) {
	db := open(t)
	// DropTable drops its arguments from last to first, and CUBRID refuses to
	// drop a parent that a child still references: name the parent first.
	drop := func() {
		if err := db.Migrator().DropTable(&vOwner{}, &vPet{}); err != nil {
			t.Errorf("drop: %v", err)
		}
	}
	drop()
	if err := db.AutoMigrate(&vOwner{}, &vPet{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(drop)
	owners := []vOwner{
		{Name: "first", Pets: []vPet{{Name: "a"}, {Name: "b"}}},
		{Name: "second", Pets: []vPet{{Name: "c"}}},
	}
	if err := db.Create(&owners).Error; err != nil {
		t.Fatalf("Create: %v", err)
	}
	var ids []int
	if err := db.Model(&vOwner{}).Order("name").Pluck("id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(ids) != fmt.Sprint([]int{owners[0].ID, owners[1].ID}) {
		t.Fatalf("owner ids in the table %v, in the structs %d and %d", ids, owners[0].ID, owners[1].ID)
	}
	owners[0].Pets[0].Name = "renamed"
	if err := db.Session(&gorm.Session{FullSaveAssociations: true}).Save(&owners).Error; err != nil {
		t.Fatalf("Save: %v", err)
	}
	var got []string
	if err := db.Raw("SELECT CAST(v_owner_id AS VARCHAR) || ':' || name FROM v_pets ORDER BY id").Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	a, b := owners[0].ID, owners[1].ID
	if want := fmt.Sprintf("[%d:renamed %d:b %d:c]", a, a, b); fmt.Sprint(got) != want {
		t.Fatalf("pets = %v, want %s", got, want)
	}
}

type stamped struct {
	ID        int `gorm:"primaryKey;autoIncrement"`
	Name      string
	UpdatedAt time.Time
}

// Every row of a saved slice gets a fresh UpdatedAt, not only the first.
func TestSaveSliceUpdatesEveryTimestamp(t *testing.T) {
	db := open(t)
	table := fmt.Sprintf("gorm_stamp_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&stamped{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE `" + table + "`") })
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []stamped{{ID: 1, Name: "a", UpdatedAt: old}, {ID: 2, Name: "b", UpdatedAt: old}}
	if err := db.Table(table).Save(&rows).Error; err != nil {
		t.Fatalf("Save: %v", err)
	}
	for _, row := range rows {
		if row.UpdatedAt.Year() == old.Year() {
			t.Errorf("row %d keeps the stale UpdatedAt", row.ID)
		}
	}
}
