//go:build integration

// Package integration runs the dialector against a real CUBRID server named by
// CUBRID_DSN. Nothing here skips: a missing or unreachable server is a failure.
package integration

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/cubrid-lab/cubrid-go"
	cubrid "github.com/cubrid-lab/gorm-cubrid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// open returns a handle with its own connection pool.
func open(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("CUBRID_DSN")
	if dsn == "" {
		t.Fatal("CUBRID_DSN is not set")
	}
	db, err := gorm.Open(cubrid.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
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

type liveUser struct {
	ID   int    `gorm:"primaryKey;autoIncrement"`
	Name string `gorm:"size:64"`
	Age  int
}

// newTable migrates liveUser into a table only this run owns and drops it
// afterwards.
func newTable(t *testing.T, db *gorm.DB) string {
	t.Helper()
	table := fmt.Sprintf("gorm_live_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&liveUser{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Exec("DROP TABLE `" + table + "`").Error; err != nil {
			t.Errorf("drop %s: %v", table, err)
		}
	})
	return table
}

func TestQueryReachesServer(t *testing.T) {
	var got int
	if err := open(t).Raw("SELECT 1+1").Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got != 2 {
		t.Fatalf("SELECT 1+1 = %d", got)
	}
}

// The columns are read from CUBRID's own catalog, not through the Migrator.
func TestAutoMigrateCreatesColumns(t *testing.T) {
	db := open(t)
	table := newTable(t, db)
	var columns []string
	err := db.Raw("SELECT attr_name || ' ' || data_type || "+
		"CASE WHEN data_type = 'STRING' THEN '(' || CAST(prec AS VARCHAR) || ')' ELSE '' END "+
		"FROM db_attribute WHERE class_name = ? ORDER BY def_order", table).Scan(&columns).Error
	if err != nil {
		t.Fatal(err)
	}
	if want := "[id BIGINT name STRING(64) age BIGINT]"; fmt.Sprint(columns) != want {
		t.Fatalf("columns = %v, want %s", columns, want)
	}
}

func TestCreateReadUpdateDelete(t *testing.T) {
	db := open(t)
	table := newTable(t, db)
	user := liveUser{Name: "kim", Age: 30}
	if err := db.Table(table).Create(&user).Error; err != nil {
		t.Fatalf("Create: %v", err)
	}
	if user.ID == 0 {
		t.Fatal("Create did not set the generated ID")
	}
	if err := db.Table(table).Where("id = ?", user.ID).Update("age", 31).Error; err != nil {
		t.Fatalf("Update: %v", err)
	}
	var got liveUser
	if err := db.Table(table).First(&got, user.ID).Error; err != nil {
		t.Fatalf("First: %v", err)
	}
	if got.Name != "kim" || got.Age != 31 {
		t.Fatalf("got %+v", got)
	}
	if err := db.Table(table).Delete(&liveUser{}, user.ID).Error; err != nil {
		t.Fatalf("Delete: %v", err)
	}
	err := db.Table(table).First(&liveUser{}, user.ID).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("after Delete: %v", err)
	}
}

// A second connection pool checks what the transaction really left behind.
func TestTransactionCommitAndRollback(t *testing.T) {
	db := open(t)
	table := newTable(t, db)
	rollback := errors.New("roll back")
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Table(table).Create(&liveUser{Name: "gone"}).Error; err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("Transaction: %v", err)
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		return tx.Table(table).Create(&liveUser{Name: "kept"}).Error
	})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	var names []string
	if err := open(t).Table(table).Pluck("name", &names).Error; err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(names) != "[kept]" {
		t.Fatalf("committed rows = %v, want [kept]", names)
	}
}

// A failed statement undoes only itself. The application decides what happens to
// the other rows of the transaction: a commit keeps them, a rollback does not.
func TestErrorInTheMiddleOfATransaction(t *testing.T) {
	for name, want := range map[string]string{"commit": "[before after]", "rollback": "[]"} {
		t.Run(name, func(t *testing.T) {
			db := openTranslating(t)
			table := newTable(t, db)
			var failed error
			err := db.Transaction(func(tx *gorm.DB) error {
				first := liveUser{Name: "before"}
				if err := tx.Table(table).Create(&first).Error; err != nil {
					return err
				}
				// The second row of this statement repeats a primary key.
				failed = tx.Table(table).Create(&[]liveUser{
					{ID: first.ID + 1000, Name: "new"}, {ID: first.ID, Name: "repeated"},
				}).Error
				if name == "rollback" {
					return failed
				}
				return tx.Table(table).Create(&liveUser{Name: "after"}).Error
			})
			if !errors.Is(failed, gorm.ErrDuplicatedKey) {
				t.Fatalf("repeated primary key: error %v, want gorm.ErrDuplicatedKey", failed)
			}
			if name == "commit" && err != nil {
				t.Fatalf("commit: %v", err)
			}
			if name == "rollback" && !errors.Is(err, failed) {
				t.Fatalf("Transaction = %v, want the error of the statement", err)
			}
			var names []string
			if err := open(t).Table(table).Order("id").Pluck("name", &names).Error; err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprint(names); got != want {
				t.Fatalf("stored rows = %s, want %s", got, want)
			}
		})
	}
}
