//go:build integration

package integration

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// unsignedRow uses the default mapping: no field names a column type.
type unsignedRow struct {
	ID      int
	Enabled bool
	U8      uint8
	U16     uint16
	U32     uint32
	U64     uint64
	Active  bool `gorm:"default:true"`
}

const unsignedCatalog = "id BIGINT(19) not null, enabled SHORT(5), u8 SHORT(5), " +
	"u16 INTEGER(10), u32 BIGINT(19), u64 BIGINT(19), active SHORT(5) | "

// migrateTwice returns the schema changes sent by a first and a second AutoMigrate.
func migrateTwice(t *testing.T, db *gorm.DB, table string, model interface{}) (first, second []string) {
	t.Helper()
	for _, ddl := range []*[]string{&first, &second} {
		session := db.Session(&gorm.Session{Logger: ddlRecorder{logger.Discard, ddl}})
		if err := session.Table(table).AutoMigrate(model); err != nil {
			t.Fatalf("AutoMigrate: %v", err)
		}
	}
	return first, second
}

// CUBRID has no unsigned types and rejects TINYINT(1). Each column must hold the
// largest value of its Go type; for uint64 that is the BIGINT limit.
func TestDefaultBoolAndUnsignedColumns(t *testing.T) {
	db := open(t)
	table := fmt.Sprintf("gorm_live_unsigned_%d", time.Now().UnixNano())
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS `" + table + "`") })
	if _, again := migrateTwice(t, db, table, &unsignedRow{}); len(again) != 0 {
		t.Errorf("second AutoMigrate changed the schema: %q", again)
	}
	if got := catalog(t, db, table); got != unsignedCatalog {
		t.Errorf("catalog\n %s\nwant\n %s", got, unsignedCatalog)
	}

	for _, want := range []unsignedRow{
		{},
		{Enabled: true, U8: math.MaxUint8, U16: math.MaxUint16, U32: math.MaxUint32, U64: math.MaxInt64},
	} {
		if err := db.Table(table).Create(&want).Error; err != nil {
			t.Fatalf("Create %+v: %v", want, err)
		}
		want.Active = true // GORM replaces a zero value by the default
		var got unsignedRow
		if err := open(t).Table(table).First(&got, want.ID).Error; err != nil {
			t.Fatalf("First: %v", err)
		}
		if got != want {
			t.Errorf("read %+v, want %+v", got, want)
		}
	}

	if err := db.Table(table).Create(&unsignedRow{U64: math.MaxInt64 + 1}).Error; err == nil {
		t.Error("a uint64 above the BIGINT limit was stored without an error")
	}
}

// A table made with the earlier mapping is widened, and its rows stay as they were.
func TestAutoMigrateWidensUnsignedColumns(t *testing.T) {
	db := open(t)
	table := fmt.Sprintf("gorm_live_widen_%d", time.Now().UnixNano())
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS `" + table + "`") })
	for _, sql := range []string{
		"CREATE TABLE `" + table + "` (id BIGINT AUTO_INCREMENT PRIMARY KEY, enabled SMALLINT, " +
			"u8 TINYINT, u16 SMALLINT, u32 INT, u64 BIGINT, active SMALLINT DEFAULT 1)",
		"INSERT INTO `" + table + "` (enabled, u8, u16, u32, u64) VALUES (NULL, NULL, NULL, NULL, NULL), " +
			"(1, 255, 32767, 2147483647, 9223372036854775807)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}

	// u8 needs no change: CUBRID stores TINYINT as SMALLINT.
	first, second := migrateTwice(t, db, table, &unsignedRow{})
	if len(first) != 2 || len(second) != 0 {
		t.Errorf("schema changes %q, then %q; want u16 and u32 once", first, second)
	}
	if got := catalog(t, db, table); got != unsignedCatalog {
		t.Errorf("catalog\n %s\nwant\n %s", got, unsignedCatalog)
	}
	for column, want := range map[string]string{
		"enabled": "NULL,'1'", "u8": "NULL,'255'", "u16": "NULL,'32767'",
		"u32": "NULL,'2147483647'", "u64": "NULL,'9223372036854775807'",
	} {
		if got := values(t, db, table, column); got != want {
			t.Errorf("%s after the change: %s, want %s", column, got, want)
		}
	}
}

type unsignedOwner struct{ ID uint32 }

type unsignedItem struct {
	ID      uint32
	OwnerID uint32
	Owner   unsignedOwner
}

// A foreign key must have the type of the key it refers to. New tables get
// BIGINT on both sides. In tables made with the earlier mapping GORM leaves the
// primary key at INT, and CUBRID refuses to change the foreign key column.
func TestUnsignedForeignKeys(t *testing.T) {
	db := open(t)
	db.Config.NamingStrategy = namingWithSuffix(fmt.Sprint(time.Now().UnixNano()))
	owners := db.NamingStrategy.TableName("unsignedOwner")
	items := db.NamingStrategy.TableName("unsignedItem")
	drop := func() {
		db.Exec("DROP TABLE IF EXISTS `" + items + "`")
		db.Exec("DROP TABLE IF EXISTS `" + owners + "`")
	}
	t.Cleanup(drop)
	columns := func() string {
		return strings.Split(catalog(t, db, owners), " | ")[0] + " / " + strings.Split(catalog(t, db, items), " | ")[0]
	}

	if err := db.AutoMigrate(&unsignedOwner{}, &unsignedItem{}); err != nil {
		t.Fatalf("new tables: %v", err)
	}
	const wide = "id BIGINT(19) not null / id BIGINT(19) not null, owner_id BIGINT(19)"
	if got := columns(); got != wide {
		t.Errorf("new tables: %s, want %s", got, wide)
	}
	if err := db.Create(&unsignedItem{Owner: unsignedOwner{ID: math.MaxUint32}}).Error; err != nil {
		t.Errorf("Create in the new tables: %v", err)
	}
	drop()

	for _, sql := range []string{
		"CREATE TABLE `" + owners + "` (id INT AUTO_INCREMENT PRIMARY KEY)",
		"CREATE TABLE `" + items + "` (id INT AUTO_INCREMENT PRIMARY KEY, owner_id INT, " +
			"CONSTRAINT `fk_" + items + "_owner` FOREIGN KEY (owner_id) REFERENCES `" + owners + "` (id))",
		"INSERT INTO `" + owners + "` (id) VALUES (1)",
		"INSERT INTO `" + items + "` (id, owner_id) VALUES (1, 1)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	const narrow = "id INTEGER(10) not null / id INTEGER(10) not null, owner_id INTEGER(10)"
	if err := db.AutoMigrate(&unsignedOwner{}, &unsignedItem{}); err == nil || !strings.Contains(err.Error(), "[-1045]") {
		t.Errorf("widening a foreign key column: %v, want error -1045", err)
	}
	if got := columns(); got != narrow {
		t.Errorf("after the refusal: %s, want %s", got, narrow)
	}

	ddl := migrateWithEarlierType(t, db)
	if got := columns(); len(ddl) != 0 || got != narrow {
		t.Errorf("with type:int: %s, schema changes %q; want no change", got, ddl)
	}
}

// migrateWithEarlierType migrates the same two tables, with the earlier type
// named on the primary keys, and returns the schema changes. GORM takes the
// table names from the names of the types, so they are declared again here.
func migrateWithEarlierType(t *testing.T, db *gorm.DB) (ddl []string) {
	t.Helper()
	type unsignedOwner struct {
		ID uint32 `gorm:"type:int;primaryKey"`
	}
	type unsignedItem struct {
		ID      uint32 `gorm:"type:int;primaryKey"`
		OwnerID uint32
		Owner   unsignedOwner
	}
	session := db.Session(&gorm.Session{Logger: ddlRecorder{logger.Discard, &ddl}})
	if err := session.AutoMigrate(&unsignedOwner{}, &unsignedItem{}); err != nil {
		t.Fatalf("AutoMigrate with type:int: %v", err)
	}
	return ddl
}
