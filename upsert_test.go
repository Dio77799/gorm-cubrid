package cubrid

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type upsertPool struct{}

func (upsertPool) PrepareContext(context.Context, string) (*sql.Stmt, error) { return nil, nil }
func (upsertPool) ExecContext(context.Context, string, ...interface{}) (sql.Result, error) {
	return nil, nil
}
func (upsertPool) QueryContext(context.Context, string, ...interface{}) (*sql.Rows, error) {
	return nil, nil
}
func (upsertPool) QueryRowContext(context.Context, string, ...interface{}) *sql.Row { return nil }

type upsertTag struct {
	ID   uint
	Name string
}

func upsertDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(New(Config{Conn: upsertPool{}, SkipPing: true}), &gorm.Config{
		DryRun: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// CUBRID has no ON CONFLICT; "do nothing" becomes a self-assignment of the key.
func TestOnConflictDoNothing(t *testing.T) {
	stmt := upsertDB(t).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&[]upsertTag{{Name: "a"}, {Name: "b"}}).Statement
	want := "INSERT INTO `upsert_tags` (`name`) VALUES (?),(?) ON DUPLICATE KEY UPDATE `id`=`id`"
	if got := stmt.SQL.String(); got != want || stmt.Error != nil {
		t.Fatalf("got %q, error %v", got, stmt.Error)
	}
}

// CUBRID has no VALUES(col), so the inserted value is bound a second time.
func TestOnConflictUpdateAll(t *testing.T) {
	stmt := upsertDB(t).Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&upsertTag{ID: 1, Name: "x"}).Statement
	want := "INSERT INTO `upsert_tags` (`name`,`id`) VALUES (?,?) ON DUPLICATE KEY UPDATE `name`=?"
	if got := stmt.SQL.String(); got != want || stmt.Error != nil {
		t.Fatalf("got %q, error %v", got, stmt.Error)
	}
	if len(stmt.Vars) != 3 || stmt.Vars[2] != "x" {
		t.Fatalf("unexpected parameters %v", stmt.Vars)
	}
}

// A batch whose rows share the updated value (as when GORM sets the foreign key
// of several associated records) can still be expressed.
func TestOnConflictBatchWithSharedValue(t *testing.T) {
	stmt := upsertDB(t).Clauses(clause.OnConflict{DoUpdates: clause.AssignmentColumns([]string{"name"})}).
		Create(&[]upsertTag{{ID: 1, Name: "s"}, {ID: 2, Name: "s"}}).Statement
	if stmt.Error != nil || !strings.HasSuffix(stmt.SQL.String(), "ON DUPLICATE KEY UPDATE `name`=?") {
		t.Fatalf("got %q, error %v", stmt.SQL.String(), stmt.Error)
	}
}

// Forms CUBRID cannot express fail before any SQL is sent.
func TestOnConflictUnsupportedForms(t *testing.T) {
	two := []upsertTag{{ID: 1, Name: "a"}, {ID: 2, Name: "b"}}
	for name, tc := range map[string]struct {
		conflict clause.OnConflict
		rows     []upsertTag
	}{
		"batch with different values": {clause.OnConflict{UpdateAll: true}, two},
		"non-key conflict target": {
			clause.OnConflict{Columns: []clause.Column{{Name: "name"}}, DoNothing: true}, two},
		"constraint name": {clause.OnConflict{OnConstraint: "uq", DoNothing: true}, two},
		"conditional update": {clause.OnConflict{
			Where:     clause.Where{Exprs: []clause.Expression{clause.Eq{Column: "name", Value: "a"}}},
			DoUpdates: clause.AssignmentColumns([]string{"name"}),
		}, two[:1]},
		"excluded inside an expression": {clause.OnConflict{
			DoUpdates: clause.Assignments(map[string]interface{}{"name": gorm.Expr("excluded.name")}),
		}, two[:1]},
	} {
		t.Run(name, func(t *testing.T) {
			rows := append([]upsertTag(nil), tc.rows...)
			if err := upsertDB(t).Clauses(tc.conflict).Create(&rows).Error; err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

type upsertPost struct {
	ID   uint
	Tags []upsertTag `gorm:"many2many:upsert_post_tags"`
}

// GORM adds OnConflict by itself when it saves associations.
func TestCreateWithAssociations(t *testing.T) {
	if err := upsertDB(t).Create(&upsertPost{Tags: []upsertTag{{Name: "a"}, {Name: "b"}}}).Error; err != nil {
		t.Fatal(err)
	}
}
