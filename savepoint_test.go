package cubrid

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type savepointPool struct{ statements []string }

func (p *savepointPool) PrepareContext(context.Context, string) (*sql.Stmt, error) { return nil, nil }
func (p *savepointPool) ExecContext(_ context.Context, q string, _ ...interface{}) (sql.Result, error) {
	p.statements = append(p.statements, q)
	return driver.RowsAffected(0), nil
}
func (p *savepointPool) QueryContext(context.Context, string, ...interface{}) (*sql.Rows, error) {
	return nil, nil
}
func (p *savepointPool) QueryRowContext(context.Context, string, ...interface{}) *sql.Row { return nil }

// Nested db.Transaction relies on these two statements.
func TestSavePointAndRollbackTo(t *testing.T) {
	pool := &savepointPool{}
	db, err := gorm.Open(New(Config{Conn: pool, SkipPing: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SavePoint("sp1").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.RollbackTo("sp1").Error; err != nil {
		t.Fatal(err)
	}
	want := []string{"SAVEPOINT sp1", "ROLLBACK TO SAVEPOINT sp1"}
	if len(pool.statements) != 2 || pool.statements[0] != want[0] || pool.statements[1] != want[1] {
		t.Fatalf("got %q", pool.statements)
	}

	// The name is part of the SQL text, so anything but an identifier is refused.
	if err := db.Session(&gorm.Session{}).SavePoint("x; DROP TABLE t").Error; err == nil {
		t.Fatal("expected an invalid name to be rejected")
	}
	if len(pool.statements) != 2 {
		t.Fatalf("an invalid name was sent: %q", pool.statements)
	}
}
