package cubrid

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// catalogFake is an offline database/sql backend that records every query and
// answers it from the reply function.
type catalogFake struct {
	mu      sync.Mutex
	queries []string
	args    [][]driver.Value
	reply   func(query string) ([]string, [][]driver.Value, error)
}

func (f *catalogFake) Connect(context.Context) (driver.Conn, error) { return catalogConn{f}, nil }
func (f *catalogFake) Driver() driver.Driver                        { return nil }

type catalogConn struct{ f *catalogFake }

func (c catalogConn) Prepare(q string) (driver.Stmt, error) { return catalogStmt{c.f, q}, nil }
func (c catalogConn) Close() error                          { return nil }
func (c catalogConn) Begin() (driver.Tx, error)             { return nil, errors.New("not supported") }

type catalogStmt struct {
	f *catalogFake
	q string
}

func (s catalogStmt) Close() error  { return nil }
func (s catalogStmt) NumInput() int { return -1 }
func (s catalogStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("unexpected exec: " + s.q)
}

func (s catalogStmt) Query(args []driver.Value) (driver.Rows, error) {
	s.f.mu.Lock()
	s.f.queries = append(s.f.queries, s.q)
	s.f.args = append(s.f.args, args)
	s.f.mu.Unlock()
	cols, rows, err := s.f.reply(s.q)
	if err != nil {
		return nil, err
	}
	return &catalogRows{cols: cols, rows: rows}, nil
}

type catalogRows struct {
	cols []string
	rows [][]driver.Value
}

func (r *catalogRows) Columns() []string { return r.cols }
func (r *catalogRows) Close() error      { return nil }
func (r *catalogRows) Next(dest []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(dest, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

func openCatalogFake(t *testing.T, reply func(string) ([]string, [][]driver.Value, error)) (*gorm.DB, *catalogFake) {
	t.Helper()
	fake := &catalogFake{reply: reply}
	sqlDB := sql.OpenDB(fake)
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(New(Config{Conn: sqlDB, SkipPing: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return db, fake
}

func countOne(string) ([]string, [][]driver.Value, error) {
	return []string{"c"}, [][]driver.Value{{int64(1)}}, nil
}

type catalogUser struct {
	ID   int64  `gorm:"primaryKey"`
	Name string `gorm:"column:UserName;index:IdxUserName"`
}

// CUBRID has no information_schema, so lookups must use its own catalog, only
// for the current user's classes, with identifiers folded to lower case.
func TestCatalogLookupsUseCubridCatalogAndOwner(t *testing.T) {
	db, fake := openCatalogFake(t, countOne)
	m := db.Migrator()

	if !m.HasTable(&catalogUser{}) || !m.HasColumn(&catalogUser{}, "Name") ||
		!m.HasIndex(&catalogUser{}, "IdxUserName") || !m.HasConstraint(&catalogUser{}, "fk_Some") {
		t.Fatal("expected every lookup to report true")
	}
	if len(fake.queries) != 4 {
		t.Fatalf("expected 4 queries, got %v", fake.queries)
	}
	for i, q := range fake.queries {
		if strings.Contains(q, "information_schema") {
			t.Errorf("query %d uses information_schema: %s", i, q)
		}
		if !strings.Contains(q, "owner_name = CURRENT_USER") {
			t.Errorf("query %d is not limited to the current owner: %s", i, q)
		}
		for _, arg := range fake.args[i] {
			if s, ok := arg.(string); ok && s != strings.ToLower(s) {
				t.Errorf("query %d passes a mixed-case identifier %q", i, s)
			}
		}
	}
}

// A table written as owner.table is looked up under that owner.
func TestCatalogLookupsHonourQualifiedOwner(t *testing.T) {
	db, fake := openCatalogFake(t, countOne)
	db.Migrator().HasTable("app.Items")

	if !strings.Contains(fake.queries[0], "owner_name = UPPER(?)") {
		t.Fatalf("owner not taken from the table name: %s", fake.queries[0])
	}
	if got := fake.args[0]; len(got) != 2 || got[0] != "items" || got[1] != "app" {
		t.Fatalf("unexpected arguments: %v", got)
	}
}

// A failing lookup must not look like a missing object without any trace.
func TestCatalogLookupFailureIsReported(t *testing.T) {
	boom := errors.New("catalog unavailable")
	for name, call := range map[string]func(gorm.Migrator) bool{
		"table":      func(m gorm.Migrator) bool { return m.HasTable(&catalogUser{}) },
		"column":     func(m gorm.Migrator) bool { return m.HasColumn(&catalogUser{}, "Name") },
		"index":      func(m gorm.Migrator) bool { return m.HasIndex(&catalogUser{}, "IdxUserName") },
		"constraint": func(m gorm.Migrator) bool { return m.HasConstraint(&catalogUser{}, "fk_x") },
	} {
		db, _ := openCatalogFake(t, func(string) ([]string, [][]driver.Value, error) { return nil, nil, boom })
		tx := db.Session(&gorm.Session{})
		tx.Statement.Error = nil
		migrator := tx.Migrator().(Migrator)
		if call(migrator) {
			t.Errorf("%s: expected false", name)
		}
		if !errors.Is(migrator.DB.Error, boom) {
			t.Errorf("%s: lookup error was discarded, db.Error = %v", name, migrator.DB.Error)
		}
	}
}

func TestColumnTypesReadsShowColumns(t *testing.T) {
	db, fake := openCatalogFake(t, func(string) ([]string, [][]driver.Value, error) {
		return []string{"Field", "Type", "Null", "Key", "Default", "Extra"}, [][]driver.Value{
			{"id", "BIGINT", "NO", "PRI", nil, "auto_increment"},
			{"username", "VARCHAR(100)", "YES", "UNI", "guest", ""},
			{"price", "NUMERIC(10,2)", "YES", "", nil, ""},
		}, nil
	})

	cols, err := db.Migrator().ColumnTypes(&catalogUser{})
	if err != nil {
		t.Fatal(err)
	}
	if fake.queries[0] != "SHOW COLUMNS IN `catalog_users`" {
		t.Fatalf("unexpected query: %s", fake.queries[0])
	}
	if len(cols) != 3 {
		t.Fatalf("got %d columns", len(cols))
	}

	if primary, _ := cols[0].PrimaryKey(); !primary {
		t.Error("id should be the primary key")
	}
	if auto, _ := cols[0].AutoIncrement(); !auto {
		t.Error("id should be auto increment")
	}
	// An integer has no length: reporting one would make AutoMigrate alter it.
	if _, ok := cols[0].Length(); ok {
		t.Error("bigint must not report a length")
	}
	if n, _ := cols[1].Length(); n != 100 || cols[1].DatabaseTypeName() != "VARCHAR" {
		t.Errorf("username: type %s length %d", cols[1].DatabaseTypeName(), n)
	}
	if unique, _ := cols[1].Unique(); !unique {
		t.Error("username should be unique")
	}
	if p, s, ok := cols[2].DecimalSize(); !ok || p != 10 || s != 2 {
		t.Errorf("price: decimal size %d,%d", p, s)
	}
}

// A column covered only by a unique index reads as unique. There is no
// constraint to drop then, and dropping one would fail on the server.
func TestMigrateColumnUniqueKeepsUniqueIndex(t *testing.T) {
	db, fake := openCatalogFake(t, func(q string) ([]string, [][]driver.Value, error) {
		if strings.HasPrefix(q, "SHOW COLUMNS") {
			return []string{"Field", "Type", "Null", "Key", "Default", "Extra"},
				[][]driver.Value{{"username", "VARCHAR(100)", "YES", "UNI", nil, ""}}, nil
		}
		return []string{"c"}, [][]driver.Value{{int64(0)}}, nil
	})
	cols, err := db.Migrator().ColumnTypes(&catalogUser{})
	if err != nil {
		t.Fatal(err)
	}
	if cols[0].Name() != "UserName" {
		t.Errorf("column name = %q, want the model's spelling", cols[0].Name())
	}
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(&catalogUser{}); err != nil {
		t.Fatal(err)
	}
	// The fake rejects every Exec, so a DROP CONSTRAINT would fail here.
	if err := db.Migrator().(Migrator).MigrateColumnUnique(&catalogUser{}, stmt.Schema.LookUpField("Name"), cols[0]); err != nil {
		t.Fatal(err)
	}
	if len(fake.queries) != 2 {
		t.Errorf("queries = %v", fake.queries)
	}
}

// The error of one lookup stays on the handle, and GORM runs no query on a
// handle with an error. The next lookup must still ask the server.
func TestCatalogLookupsWorkAfterFailedLookup(t *testing.T) {
	boom := errors.New("catalog unavailable")
	for name, call := range map[string]func(gorm.Migrator) bool{
		"table":      func(m gorm.Migrator) bool { return m.HasTable(&catalogUser{}) },
		"column":     func(m gorm.Migrator) bool { return m.HasColumn(&catalogUser{}, "Name") },
		"index":      func(m gorm.Migrator) bool { return m.HasIndex(&catalogUser{}, "IdxUserName") },
		"constraint": func(m gorm.Migrator) bool { return m.HasConstraint(&catalogUser{}, "fk_x") },
		"database":   func(m gorm.Migrator) bool { return m.CurrentDatabase() == "demodb" },
	} {
		t.Run(name, func(t *testing.T) {
			failed := false
			db, _ := openCatalogFake(t, func(query string) ([]string, [][]driver.Value, error) {
				switch {
				case !failed:
					failed = true
					return nil, nil, boom
				case strings.Contains(query, "database()"):
					return []string{"database()"}, [][]driver.Value{{"demodb"}}, nil
				}
				return countOne(query)
			})
			m := db.Migrator().(Migrator)
			if m.HasColumn(&catalogUser{}, "Name") {
				t.Fatal("the first lookup should fail")
			}
			if !call(m) {
				t.Error("the lookup after a failed one did not use the server's answer")
			}
			if got := m.DB.Error; !errors.Is(got, boom) || strings.Count(got.Error(), boom.Error()) != 1 {
				t.Errorf("the first error should be kept once, db.Error = %v", got)
			}
		})
	}
}

// A dry run prints changes instead of running them, but lookups only read.
func TestCatalogLookupsReadInDryRun(t *testing.T) {
	db, fake := openCatalogFake(t, countOne)
	if !db.Session(&gorm.Session{DryRun: true}).Migrator().HasTable(&catalogUser{}) {
		t.Error("HasTable should report the table in a dry run")
	}
	if len(fake.queries) != 1 {
		t.Errorf("queries = %v, want one lookup", fake.queries)
	}
}
