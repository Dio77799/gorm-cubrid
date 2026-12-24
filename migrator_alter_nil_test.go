package cubrid

import (
	"strings"
	"testing"

	"gorm.io/gorm"
)

// A table name has no model to take the column definition from, so AlterColumn
// must return an error instead of panicking.
func TestAlterColumnWithTableNameReturnsError(t *testing.T) {
	db, err := gorm.Open(New(Config{Conn: lockPool{}, SkipPing: true}), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	err = db.Migrator().AlterColumn("users", "name")
	if err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("error = %v", err)
	}
}
