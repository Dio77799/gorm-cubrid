//go:build integration

package integration

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type queryRow struct {
	ID   int    `gorm:"primaryKey;autoIncrement"`
	Kind string `gorm:"size:16"`
	N    *int
}

// queryTable holds rows 1 to 5: kinds a a b b b, and n = 10 20 30 40 NULL.
func queryTable(t *testing.T, db *gorm.DB) string {
	t.Helper()
	table := fmt.Sprintf("gorm_query_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&queryRow{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS `" + table + "`") })
	n := []int{10, 20, 30, 40}
	rows := []queryRow{{Kind: "a", N: &n[0]}, {Kind: "a", N: &n[1]}, {Kind: "b", N: &n[2]}, {Kind: "b", N: &n[3]}, {Kind: "b"}}
	if err := db.Table(table).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	// Every generated ID must be the one the server stored for that row.
	for i, r := range rows {
		var got queryRow
		if err := db.Table(table).First(&got, r.ID).Error; err != nil || got.Kind != r.Kind ||
			(r.N == nil) != (got.N == nil) || r.N != nil && *got.N != *r.N {
			t.Fatalf("row %d: stored %+v, created %+v, error %v", i, got, r, err)
		}
	}
	return table
}

// Each clause must select the right rows, not only produce accepted SQL.
func TestQueryClausesSelectTheRightRows(t *testing.T) {
	db := open(t)
	table := queryTable(t, db)
	q := func() *gorm.DB { return db.Table(table) }
	for name, tc := range map[string]struct {
		tx   *gorm.DB
		want string
	}{
		"struct":               {q().Where(&queryRow{Kind: "a"}), "[1 2]"},
		"map":                  {q().Where(map[string]interface{}{"kind": "a", "n": 20}), "[2]"},
		"BETWEEN":              {q().Where("n BETWEEN ? AND ?", 20, 30), "[2 3]"},
		"IN":                   {q().Where("id IN ?", []int{2, 4}), "[2 4]"},
		"empty IN":             {q().Where("id IN ?", []int{}), "[]"},
		"OR":                   {q().Where("id = ?", 1).Or("n = ?", 40), "[1 4]"},
		"NOT":                  {q().Not("kind = ?", "b"), "[1 2]"},
		"NULL":                 {q().Where("n IS NULL"), "[5]"},
		"limit and offset":     {q().Limit(2).Offset(1), "[2 3]"},
		"offset without limit": {q().Offset(3), "[4 5]"},
		"limit zero":           {q().Limit(0), "[]"},
		"subquery":             {q().Where("n > (?)", q().Select("AVG(n)")), "[3 4]"},
		"EXISTS": {q().Where("EXISTS (?)", db.Table(table+" AS o").Select("1").
			Where("o.kind = "+table+".kind AND o.n > "+table+".n")), "[1 3]"},
		"subquery in FROM": {db.Table("(?) AS big", q().Where("n > ?", 20)), "[3 4]"},
		"FOR UPDATE":       {q().Where("id = ?", 3).Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}), "[3]"},
	} {
		var ids []int
		if err := tc.tx.Order("id").Pluck("id", &ids).Error; err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := fmt.Sprint(ids); got != tc.want {
			t.Errorf("%s: rows %s, want %s", name, got, tc.want)
		}
	}

	var groups []struct {
		Kind  string
		Total int
	}
	err := q().Select("kind, COUNT(*) AS total").Group("kind").Having("COUNT(*) > ?", 2).Scan(&groups).Error
	if got := fmt.Sprint(groups); err != nil || got != "[{b 3}]" {
		t.Errorf("GROUP BY: %s, error %v, want [{b 3}]", got, err)
	}
}

// A NULL does not match any LIKE pattern, not even "%", and is no error. An
// empty string matches "%".
func TestLikeSkipsNull(t *testing.T) {
	db := open(t)
	table := oldTable(t, db)
	for pattern, want := range map[string]string{"01%": "[3]", "%": "[2 3]"} {
		var ids []int
		err := db.Table(table).Where("name LIKE ?", pattern).Order("id").Pluck("id", &ids).Error
		if got := fmt.Sprint(ids); err != nil || got != want {
			t.Errorf("LIKE %q: rows %s, error %v, want %s", pattern, got, err, want)
		}
	}
}

// Five rows in batches of two are three calls, and no row comes twice.
func TestFindInBatchesReadsEveryRowOnce(t *testing.T) {
	db := open(t)
	table := queryTable(t, db)
	var calls [][]int
	var batch []queryRow
	tx := db.Table(table).FindInBatches(&batch, 2, func(*gorm.DB, int) error {
		var ids []int
		for _, row := range batch {
			ids = append(ids, row.ID)
		}
		calls = append(calls, ids)
		return nil
	})
	if got := fmt.Sprint(calls); tx.Error != nil || tx.RowsAffected != 5 || got != "[[1 2] [3 4] [5]]" {
		t.Errorf("batches %s, %d rows, error %v, want [[1 2] [3 4] [5]] and 5", got, tx.RowsAffected, tx.Error)
	}
}

// GORM has no builder for WITH and UNION; Raw sends them as written.
func TestRawWithAndUnion(t *testing.T) {
	db := open(t)
	table := queryTable(t, db)
	for name, tc := range map[string]struct {
		tx   *gorm.DB
		want string
	}{
		"WITH": {db.Raw("WITH big AS (SELECT id, kind FROM "+table+" WHERE n > ?) "+
			"SELECT id FROM big WHERE kind = ? ORDER BY id", 10, "b"), "[3 4]"},
		"UNION": {db.Raw("SELECT id FROM "+table+" WHERE kind = ? UNION "+
			"SELECT id FROM "+table+" WHERE n = ? ORDER BY 1", "a", 40), "[1 2 4]"},
	} {
		var ids []int
		err := tc.tx.Scan(&ids).Error
		if got := fmt.Sprint(ids); err != nil || got != tc.want {
			t.Errorf("%s: rows %s, error %v, want %s", name, got, err, tc.want)
		}
	}
}

// The dialect must refuse a lock that CUBRID does not have, and return no row.
// The server would refuse it too, so the text shows who did.
func TestUnsupportedLockReturnsNoRows(t *testing.T) {
	db := open(t)
	table := queryTable(t, db)
	for _, lock := range []clause.Locking{
		{Strength: clause.LockingStrengthShare},
		{Strength: clause.LockingStrengthUpdate, Options: clause.LockingOptionsNoWait},
	} {
		var rows []queryRow
		err := db.Table(table).Clauses(lock).Find(&rows).Error
		if err == nil || !strings.Contains(err.Error(), "cubrid: unsupported locking clause") || len(rows) != 0 {
			t.Errorf("%v: error %v, %d rows", lock, err, len(rows))
		}
	}
}

// One bad row in a batch must leave none of the batch behind, even without
// GORM's own transaction around the statement.
func TestFailedBatchCreateStoresNothing(t *testing.T) {
	db := open(t)
	table := queryTable(t, db)
	batch := []queryRow{{Kind: "c"}, {Kind: "a kind that is far too long"}, {Kind: "d"}}
	err := db.Session(&gorm.Session{SkipDefaultTransaction: true}).Table(table).Create(&batch).Error
	if err == nil {
		t.Fatal("the value is longer than its column, but Create returned no error")
	}
	var count int64
	if err := db.Table(table).Count(&count).Error; err != nil || count != 5 {
		t.Fatalf("%d rows, error %v, want the 5 from before", count, err)
	}
}
