//go:build integration

package cubrid

import (
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	_ "github.com/cubrid-labs/cubrid-go" // register the "cubrid" database/sql driver
	"gorm.io/gorm"
)

// integrationDSN returns CUBRID_DSN, or the default used by `make test-integration`.
func integrationDSN() string {
	if dsn := os.Getenv("CUBRID_DSN"); dsn != "" {
		return dsn
	}
	return "cubrid://dba:@localhost:33000/demodb"
}

type limitOffsetRow struct {
	ID    int64
	Label string
}

// Runs each LIMIT/OFFSET shape against a real CUBRID server and checks the
// rows it returns. Before issue #74 the offset only queries failed with a
// syntax error because GORM rendered a bare OFFSET.
func TestIntegrationLimitOffset(t *testing.T) {
	db, err := gorm.Open(Open(integrationDSN()), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}

	// A table name unique to this run, so cleanup never drops a table the
	// test did not create.
	table := fmt.Sprintf("gorm_cubrid_limit_%d", time.Now().UnixNano())
	if err := db.Exec("CREATE TABLE " + table + " (id INT PRIMARY KEY, label VARCHAR(16))").Error; err != nil {
		t.Fatalf("CREATE TABLE error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Exec("DROP TABLE " + table).Error; err != nil {
			t.Errorf("DROP TABLE error = %v", err)
		}
	})
	for id := 1; id <= 5; id++ {
		if err := db.Exec("INSERT INTO "+table+" (id, label) VALUES (?, ?)", id, fmt.Sprintf("row%d", id)).Error; err != nil {
			t.Fatalf("INSERT id %d error = %v", id, err)
		}
	}

	tests := []struct {
		name    string
		scope   func(*gorm.DB) *gorm.DB
		wantIDs []int64
	}{
		{"offset only", func(tx *gorm.DB) *gorm.DB { return tx.Offset(2) }, []int64{3, 4, 5}},
		{"offset with negative limit", func(tx *gorm.DB) *gorm.DB { return tx.Limit(-1).Offset(3) }, []int64{4, 5}},
		{"offset past the last row", func(tx *gorm.DB) *gorm.DB { return tx.Offset(10) }, []int64{}},
		{"limit only", func(tx *gorm.DB) *gorm.DB { return tx.Limit(2) }, []int64{1, 2}},
		{"limit and offset", func(tx *gorm.DB) *gorm.DB { return tx.Limit(2).Offset(1) }, []int64{2, 3}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var rows []limitOffsetRow
			if err := tt.scope(db.Table(table).Order("id")).Find(&rows).Error; err != nil {
				t.Fatalf("Find() error = %v", err)
			}
			gotIDs := make([]int64, 0, len(rows))
			for _, row := range rows {
				gotIDs = append(gotIDs, row.ID)
			}
			if !reflect.DeepEqual(gotIDs, tt.wantIDs) {
				t.Errorf("ids = %v, want %v", gotIDs, tt.wantIDs)
			}
		})
	}
}
