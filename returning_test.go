package cubrid

import (
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// returningLateRow has hooks that ask for RETURNING.
type returningLateRow struct {
	ID   int
	Name string
}

func (*returningLateRow) BeforeUpdate(tx *gorm.DB) error {
	tx.Statement.AddClause(clause.Returning{})
	return nil
}

func (*returningLateRow) BeforeDelete(tx *gorm.DB) error {
	tx.Statement.AddClause(clause.Returning{})
	return nil
}

// CUBRID has no RETURNING. An update or delete that asks for it must fail and
// send nothing, not even the statements of a hook or for its associations. If it
// ran without the clause, the caller would read an empty result as "no rows".
func TestReturningOnUpdateAndDeleteIsRefused(t *testing.T) {
	pool := &countingPool{}
	db, err := gorm.Open(New(Config{Conn: pool, SkipPing: true}), &gorm.Config{
		SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	returning := func() *gorm.DB { return db.Clauses(clause.Returning{}) }
	column := clause.Returning{Columns: []clause.Column{{Name: "name"}}}
	parent := limitedParent{ID: 1, Name: "a", Children: []limitedChild{{ID: 2}}}
	for name, tx := range map[string]*gorm.DB{
		"update":                   returning().Model(&limitedRow{ID: 1}).Update("name", "a"),
		"update, one column":       db.Clauses(column).Model(&limitedRow{ID: 1}).Update("name", "a"),
		"update without hooks":     returning().Model(&limitedRow{ID: 1}).UpdateColumn("name", "a"),
		"update, association":      returning().Updates(&parent),
		"update, added by a hook":  db.Model(&returningLateRow{ID: 1}).Update("name", "a"),
		"save":                     returning().Save(&limitedRow{ID: 1, Name: "a"}),
		"delete":                   returning().Delete(&limitedRow{ID: 1}),
		"delete, one column":       db.Clauses(column).Delete(&limitedRow{ID: 1}),
		"delete, association":      returning().Select("Children").Delete(&limitedParent{ID: 1}),
		"delete, hook that writes": returning().Delete(&limitedHookRow{ID: 1}),
		"delete, added by a hook":  db.Delete(&returningLateRow{ID: 1}),
		"soft delete":              returning().Delete(&limitedSoftRow{ID: 1}),
	} {
		if tx.Error == nil || !strings.HasPrefix(tx.Error.Error(), "cubrid: ") || !strings.Contains(tx.Error.Error(), "RETURNING") {
			t.Errorf("%s: expected an error that names RETURNING, got %v", name, tx.Error)
		}
	}
	if len(pool.sent) != 0 {
		t.Errorf("refused statements sent %q", pool.sent)
	}

	// The refused statements leave nothing behind for the next ones.
	if err := db.Model(&limitedRow{ID: 1}).Update("name", "a").Error; err != nil {
		t.Errorf("update without RETURNING: %v", err)
	}
	if err := db.Delete(&limitedRow{ID: 1}).Error; err != nil {
		t.Errorf("delete without RETURNING: %v", err)
	}
	if len(pool.sent) != 2 {
		t.Errorf("statements without RETURNING sent %q, want 2", pool.sent)
	}
}
