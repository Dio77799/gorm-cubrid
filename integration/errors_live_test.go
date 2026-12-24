//go:build integration

package integration

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	cubrid "github.com/cubrid-lab/gorm-cubrid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// openTranslating is open with gorm.Config.TranslateError turned on.
func openTranslating(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("CUBRID_DSN")
	if dsn == "" {
		t.Fatal("CUBRID_DSN is not set")
	}
	db, err := gorm.Open(cubrid.Open(dsn), &gorm.Config{
		Logger:         logger.Default.LogMode(logger.Silent),
		TranslateError: true,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// createTables runs each CREATE TABLE statement and drops the tables in
// reverse order afterwards, so a child table goes before its parent.
func createTables(t *testing.T, db *gorm.DB, names []string, ddl ...string) {
	t.Helper()
	for i, stmt := range ddl {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("create %s: %v", names[i], err)
		}
		name := names[i]
		t.Cleanup(func() {
			if err := db.Exec("DROP TABLE `" + name + "`").Error; err != nil {
				t.Errorf("drop %s: %v", name, err)
			}
		})
	}
}

type liveAccount struct {
	ID    int `gorm:"primaryKey"`
	Email string
}

func TestUniqueViolationIsDuplicatedKey(t *testing.T) {
	db := openTranslating(t)
	table := fmt.Sprintf("gorm_live_uniq_%d", time.Now().UnixNano())
	createTables(t, db, []string{table},
		"CREATE TABLE `"+table+"` (id INT PRIMARY KEY, email VARCHAR(64) UNIQUE)")

	if err := db.Table(table).Create(&liveAccount{ID: 1, Email: "a@example.com"}).Error; err != nil {
		t.Fatalf("first insert: %v", err)
	}
	cases := []struct {
		name string
		row  liveAccount
	}{
		{"same unique column", liveAccount{ID: 2, Email: "a@example.com"}},
		{"same primary key", liveAccount{ID: 1, Email: "b@example.com"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := db.Table(table).Create(&tc.row).Error
			if !errors.Is(err, gorm.ErrDuplicatedKey) {
				t.Fatalf("Create = %v, want gorm.ErrDuplicatedKey", err)
			}
			t.Logf("Create: %v", err)
		})
	}

	// The same insert with TranslateError off keeps the driver error as is.
	err := open(t).Table(table).Create(&liveAccount{ID: 3, Email: "a@example.com"}).Error
	if err == nil || errors.Is(err, gorm.ErrDuplicatedKey) {
		t.Fatalf("TranslateError off: Create = %v, want the untranslated driver error", err)
	}
}

type liveParent struct {
	ID int `gorm:"primaryKey"`
}

type liveChild struct {
	ID       int `gorm:"primaryKey"`
	ParentID int
}

func TestForeignKeyViolationIsForeignKeyViolated(t *testing.T) {
	db := openTranslating(t)
	stamp := time.Now().UnixNano()
	parent := fmt.Sprintf("gorm_live_parent_%d", stamp)
	child := fmt.Sprintf("gorm_live_child_%d", stamp)
	createTables(t, db, []string{parent, child},
		"CREATE TABLE `"+parent+"` (id INT PRIMARY KEY)",
		"CREATE TABLE `"+child+"` (id INT PRIMARY KEY, parent_id INT, "+
			"FOREIGN KEY (parent_id) REFERENCES `"+parent+"` (id))")

	if err := db.Table(parent).Create(&liveParent{ID: 1}).Error; err != nil {
		t.Fatalf("insert parent: %v", err)
	}
	if err := db.Table(child).Create(&liveChild{ID: 1, ParentID: 1}).Error; err != nil {
		t.Fatalf("insert child: %v", err)
	}

	t.Run("child without a parent row", func(t *testing.T) {
		err := db.Table(child).Create(&liveChild{ID: 2, ParentID: 99}).Error
		if !errors.Is(err, gorm.ErrForeignKeyViolated) {
			t.Fatalf("Create = %v, want gorm.ErrForeignKeyViolated", err)
		}
		t.Logf("Create: %v", err)
	})
	t.Run("delete a parent that has a child", func(t *testing.T) {
		err := db.Table(parent).Delete(&liveParent{}, 1).Error
		if !errors.Is(err, gorm.ErrForeignKeyViolated) {
			t.Fatalf("Delete = %v, want gorm.ErrForeignKeyViolated", err)
		}
		t.Logf("Delete: %v", err)
	})
}
