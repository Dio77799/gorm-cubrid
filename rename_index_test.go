package cubrid

import (
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// CUBRID cannot rename an index. The error must say so and name both indexes,
// and GORM's ALTER TABLE ... RENAME INDEX, a syntax error there, is not sent.
func TestRenameIndexIsRefused(t *testing.T) {
	pool := &countingPool{}
	db, err := gorm.Open(New(Config{Conn: pool, SkipPing: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]interface{}{"model": &limitedRow{}, "table name": "limited_rows"} {
		err := db.Migrator().RenameIndex(value, "idx_old", "idx_new")
		if err == nil || !strings.HasPrefix(err.Error(), "cubrid: ") ||
			!strings.Contains(err.Error(), `"idx_old"`) || !strings.Contains(err.Error(), `"idx_new"`) {
			t.Errorf("%s: expected an error that names both indexes, got %v", name, err)
		}
	}
	if len(pool.sent) != 0 {
		t.Errorf("a refused rename sent %q", pool.sent)
	}
}
