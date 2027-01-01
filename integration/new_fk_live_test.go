//go:build integration

package integration

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func setupOldOwners(t *testing.T, column string) (*gorm.DB, string, string) {
	t.Helper()
	db := open(t)
	db.Config.NamingStrategy = namingWithSuffix(fmt.Sprint(time.Now().UnixNano()))
	owners := db.NamingStrategy.TableName("reproOwner")
	items := db.NamingStrategy.TableName("reproItem")
	t.Cleanup(func() {
		db.Exec("DROP TABLE IF EXISTS `" + items + "`")
		db.Exec("DROP TABLE IF EXISTS `" + owners + "`")
	})
	if err := db.Exec("CREATE TABLE `" + owners + "` (id " + column + " AUTO_INCREMENT PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	return db, owners, items
}

func report(t *testing.T, db *gorm.DB, label, owners, items string, err error) {
	t.Helper()
	t.Logf("RESULT %s: err=%v | items exists=%v | owners: %s", label, err, db.Migrator().HasTable(items), catalog(t, db, owners))
	if db.Migrator().HasTable(items) {
		t.Logf("RESULT %s: items: %s", label, catalog(t, db, items))
	}
}

func TestReproNewTable32NoTag(t *testing.T) {
	type reproOwner struct{ ID uint32 }
	type reproItem struct {
		ID      uint32
		OwnerID uint32
		Owner   reproOwner
	}
	db, owners, items := setupOldOwners(t, "INT")
	report(t, db, "uint32 no tag", owners, items, db.AutoMigrate(&reproOwner{}, &reproItem{}))
}

func TestReproNewTable16NoTag(t *testing.T) {
	type reproOwner struct{ ID uint16 }
	type reproItem struct {
		ID      uint32
		OwnerID uint16
		Owner   reproOwner
	}
	db, owners, items := setupOldOwners(t, "SMALLINT")
	report(t, db, "uint16 no tag", owners, items, db.AutoMigrate(&reproOwner{}, &reproItem{}))
}

func TestReproNewTable32Tag(t *testing.T) {
	type reproOwner struct {
		ID uint32 `gorm:"type:int;primaryKey"`
	}
	type reproItem struct {
		ID      uint32
		OwnerID uint32
		Owner   reproOwner
	}
	db, owners, items := setupOldOwners(t, "INT")
	err := db.AutoMigrate(&reproOwner{}, &reproItem{})
	report(t, db, "uint32 tag", owners, items, err)
	if err != nil {
		t.Fatal(err)
	}
	if got := catalog(t, db, items); !strings.Contains(got, "owner_id INTEGER(10)") {
		t.Errorf("items: %s", got)
	}
	if err := db.Create(&reproItem{Owner: reproOwner{ID: 7}}).Error; err != nil {
		t.Errorf("Create: %v", err)
	}
}

func TestReproNewTable16Tag(t *testing.T) {
	type reproOwner struct {
		ID uint16 `gorm:"type:int;primaryKey"`
	}
	type reproItem struct {
		ID      uint32
		OwnerID uint16
		Owner   reproOwner
	}
	db, owners, items := setupOldOwners(t, "SMALLINT")
	err := db.AutoMigrate(&reproOwner{}, &reproItem{})
	report(t, db, "uint16 tag", owners, items, err)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&reproItem{Owner: reproOwner{ID: 7}}).Error; err != nil {
		t.Errorf("Create: %v", err)
	}
}
