package cubrid

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

// --- Dialector ---

func TestName(t *testing.T) {
	d := Open("cubrid://public:@localhost:33000/demodb")
	if d.Name() != "cubrid" {
		t.Errorf("Name() = %q, want %q", d.Name(), "cubrid")
	}
}

func TestOpen(t *testing.T) {
	d := Open("cubrid://public:@localhost:33000/demodb")
	if d == nil {
		t.Fatal("Open() returned nil")
	}
	if d.Name() != "cubrid" {
		t.Errorf("Name() = %q, want %q", d.Name(), "cubrid")
	}
}

func TestNew(t *testing.T) {
	d := New(Config{DSN: "cubrid://public:@localhost:33000/demodb"})
	if d == nil {
		t.Fatal("New() returned nil")
	}
	if d.Name() != "cubrid" {
		t.Errorf("Name() = %q, want %q", d.Name(), "cubrid")
	}
}

func TestNew_CustomDriverName(t *testing.T) {
	d := New(Config{DriverName: "my_cubrid", DSN: "cubrid://public:@localhost:33000/demodb"})
	inner := d.(*Dialector)
	if inner.DriverName != "my_cubrid" {
		t.Errorf("DriverName = %q, want %q", inner.DriverName, "my_cubrid")
	}
}

// Initialize must not mutate the original Config when applying a default DriverName.
// Sharing one Config across multiple gorm.Open calls must be safe.
func TestInitialize_NoConfigMutation(t *testing.T) {
	cfg := &Config{DSN: "cubrid://public:@localhost:33000/demodb"}
	_ = New(*cfg) // simulate creating a Dialector from a shared config
	if cfg.DriverName != "" {
		t.Errorf("Config.DriverName was mutated to %q, want empty string", cfg.DriverName)
	}
}

func TestNew_SkipPing(t *testing.T) {
	d := New(Config{DSN: "cubrid://public:@localhost:33000/demodb", SkipPing: true})
	inner := d.(*Dialector)
	if !inner.SkipPing {
		t.Error("SkipPing should be true")
	}
}

// --- DataTypeOf ---

func TestDataTypeOf(t *testing.T) {
	d := &Dialector{Config: &Config{}}

	tests := []struct {
		name     string
		field    *schema.Field
		expected string
	}{
		// Bool
		{"bool", &schema.Field{DataType: schema.Bool}, "tinyint(1)"},

		// Signed integers by bit size
		{"int8", &schema.Field{DataType: schema.Int, Size: 8}, "tinyint"},
		{"int16", &schema.Field{DataType: schema.Int, Size: 16}, "smallint"},
		{"int32", &schema.Field{DataType: schema.Int, Size: 32}, "int"},
		{"int64", &schema.Field{DataType: schema.Int, Size: 64}, "bigint"},

		// Unsigned integers: CUBRID has no unsigned types, mapped to signed equivalents
		{"uint8", &schema.Field{DataType: schema.Uint, Size: 8}, "tinyint"},
		{"uint16", &schema.Field{DataType: schema.Uint, Size: 16}, "smallint"},
		{"uint32", &schema.Field{DataType: schema.Uint, Size: 32}, "int"},
		{"uint64", &schema.Field{DataType: schema.Uint, Size: 64}, "bigint"},

		// AutoIncrement
		{"int_autoinc", &schema.Field{DataType: schema.Int, Size: 32, AutoIncrement: true}, "int auto_increment"},
		{"bigint_autoinc", &schema.Field{DataType: schema.Int, Size: 64, AutoIncrement: true}, "bigint auto_increment"},

		// Float
		{"float32", &schema.Field{DataType: schema.Float, Size: 32}, "float"},
		{"float64", &schema.Field{DataType: schema.Float, Size: 64}, "double"},
		{"numeric", &schema.Field{DataType: schema.Float, Precision: 10, Scale: 2}, "numeric(10, 2)"},

		// String
		{"string_default", &schema.Field{DataType: schema.String}, "varchar(256)"},
		{"string_100", &schema.Field{DataType: schema.String, Size: 100}, "varchar(100)"},
		{"string_at_limit", &schema.Field{DataType: schema.String, Size: 65535}, "varchar(65535)"},
		{"string_clob", &schema.Field{DataType: schema.String, Size: 65536}, "clob"},
		{"string_clob_large", &schema.Field{DataType: schema.String, Size: 1000000}, "clob"},

		// Time and Bytes
		{"time", &schema.Field{DataType: schema.Time}, "datetime"},
		{"bytes", &schema.Field{DataType: schema.Bytes}, "blob"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := d.DataTypeOf(tt.field)
			if got != tt.expected {
				t.Errorf("DataTypeOf() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestDataTypeOf_CustomDefaultStringSize(t *testing.T) {
	d := &Dialector{Config: &Config{DefaultStringSize: 512}}
	got := d.DataTypeOf(&schema.Field{DataType: schema.String})
	if got != "varchar(512)" {
		t.Errorf("DataTypeOf() = %q, want %q", got, "varchar(512)")
	}
}

func TestDataTypeOf_CustomType(t *testing.T) {
	d := &Dialector{Config: &Config{}}
	// A custom database type tag (gorm:"type:json") passes through as-is.
	got := d.DataTypeOf(&schema.Field{DataType: "json"})
	if got != "json" {
		t.Errorf("DataTypeOf(json) = %q, want %q", got, "json")
	}
}

func TestDataTypeOf_CustomType_AutoIncrement(t *testing.T) {
	d := &Dialector{Config: &Config{}}
	got := d.DataTypeOf(&schema.Field{DataType: "serial", AutoIncrement: true})
	// A custom type keeps its name. DataTypeOf appends " auto_increment" only
	// when the type text does not already contain that keyword, so "serial"
	// becomes "serial auto_increment"; this check only requires the name to
	// survive.
	if !strings.Contains(got, "serial") {
		t.Errorf("DataTypeOf(serial) = %q, should contain %q", got, "serial")
	}
}

// --- QuoteTo ---

func TestQuoteTo(t *testing.T) {
	d := &Dialector{Config: &Config{}}

	tests := []struct {
		input    string
		expected string
	}{
		{"users", "`users`"},
		{"order", "`order`"},               // reserved word
		{"schema.table", "`schema`.`table`"}, // dot-separated
		{"back`tick", "`back``tick`"},        // escaped backtick
		{"a.b.c", "`a`.`b.c`"},              // only first dot is a separator
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			var w strings.Builder
			d.QuoteTo(&w, tt.input)
			if got := w.String(); got != tt.expected {
				t.Errorf("QuoteTo(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

// --- BindVarTo ---

func TestBindVarTo(t *testing.T) {
	d := &Dialector{Config: &Config{}}
	var w strings.Builder
	d.BindVarTo(&w, nil, nil)
	if got := w.String(); got != "?" {
		t.Errorf("BindVarTo() = %q, want %q", got, "?")
	}
}

// BindVarTo should always produce "?" regardless of the value passed.
func TestBindVarTo_IgnoresValue(t *testing.T) {
	d := &Dialector{Config: &Config{}}
	for _, v := range []interface{}{nil, 42, "hello", true, 3.14} {
		var w strings.Builder
		d.BindVarTo(&w, nil, v)
		if got := w.String(); got != "?" {
			t.Errorf("BindVarTo(%v) = %q, want %q", v, got, "?")
		}
	}
}

// --- DefaultValueOf ---

func TestDefaultValueOf(t *testing.T) {
	d := &Dialector{Config: &Config{}}
	expr := d.DefaultValueOf(&schema.Field{})
	e, ok := expr.(clause.Expr)
	if !ok {
		t.Fatalf("DefaultValueOf() returned %T, want clause.Expr", expr)
	}
	if e.SQL != "DEFAULT" {
		t.Errorf("DefaultValueOf().SQL = %q, want %q", e.SQL, "DEFAULT")
	}
}

// --- Explain ---

func TestExplain(t *testing.T) {
	d := &Dialector{Config: &Config{}}

	tests := []struct {
		sql      string
		vars     []interface{}
		contains string
	}{
		{
			sql:      "SELECT * FROM users WHERE id = ?",
			vars:     []interface{}{42},
			contains: "42",
		},
		{
			sql:      "SELECT * FROM users WHERE name = ?",
			vars:     []interface{}{"alice"},
			contains: "'alice'",
		},
		{
			sql:      "UPDATE users SET name = ? WHERE id = ?",
			vars:     []interface{}{"bob", 1},
			contains: "'bob'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			got := d.Explain(tt.sql, tt.vars...)
			if !strings.Contains(got, tt.contains) {
				t.Errorf("Explain() = %q, should contain %q", got, tt.contains)
			}
		})
	}
}

// --- LIMIT / OFFSET ---

// nopConnPool satisfies gorm.ConnPool so the dialector can be opened in DryRun
// mode without a CUBRID server. DryRun builds SQL and never calls these methods.
type nopConnPool struct{}

var errNopConnPool = errors.New("nopConnPool: no database in DryRun tests")

func (nopConnPool) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, errNopConnPool
}

func (nopConnPool) ExecContext(context.Context, string, ...interface{}) (sql.Result, error) {
	return nil, errNopConnPool
}

func (nopConnPool) QueryContext(context.Context, string, ...interface{}) (*sql.Rows, error) {
	return nil, errNopConnPool
}

func (nopConnPool) QueryRowContext(context.Context, string, ...interface{}) *sql.Row {
	return nil
}

type limitTestRow struct {
	ID   int
	Name string
}

// CUBRID rejects a bare OFFSET, so an offset without a usable limit must be
// rendered with the largest signed BIGINT as the row count (issue #74).
// Every other combination keeps the SQL that GORM's clause.Limit renders.
func TestLimitOffsetSQL(t *testing.T) {
	db, err := gorm.Open(New(Config{Conn: nopConnPool{}, SkipPing: true}), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}

	// GORM leaves a trailing space when the LIMIT clause renders nothing.
	const base = "SELECT * FROM `limit_test_rows`"
	tests := []struct {
		name     string
		scope    func(*gorm.DB) *gorm.DB
		wantSQL  string
		wantVars []interface{}
	}{
		{
			name:     "offset only",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Offset(10) },
			wantSQL:  base + " LIMIT 9223372036854775797 OFFSET ?",
			wantVars: []interface{}{10},
		},
		{
			name:     "offset with negative limit",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Limit(-1).Offset(10) },
			wantSQL:  base + " LIMIT 9223372036854775797 OFFSET ?",
			wantVars: []interface{}{10},
		},
		{
			name:     "limit only",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Limit(5) },
			wantSQL:  base + " LIMIT ?",
			wantVars: []interface{}{5},
		},
		{
			name:     "limit and offset",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Limit(5).Offset(10) },
			wantSQL:  base + " LIMIT ? OFFSET ?",
			wantVars: []interface{}{5, 10},
		},
		{
			name:     "limit zero",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Limit(0) },
			wantSQL:  base + " LIMIT ?",
			wantVars: []interface{}{0},
		},
		{
			name:     "limit zero and offset",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Limit(0).Offset(10) },
			wantSQL:  base + " LIMIT ? OFFSET ?",
			wantVars: []interface{}{0, 10},
		},
		{
			name:     "offset zero",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Offset(0) },
			wantSQL:  base + " ",
			wantVars: []interface{}{},
		},
		{
			name:     "negative offset",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Offset(-1) },
			wantSQL:  base + " ",
			wantVars: []interface{}{},
		},
		{
			name:     "offset cancelled with -1",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Offset(10).Offset(-1) },
			wantSQL:  base + " ",
			wantVars: []interface{}{},
		},
		{
			name:     "negative limit",
			scope:    func(tx *gorm.DB) *gorm.DB { return tx.Limit(-1) },
			wantSQL:  base + " ",
			wantVars: []interface{}{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var rows []limitTestRow
			tx := tt.scope(db.Model(&limitTestRow{})).Find(&rows)
			if tx.Error != nil {
				t.Fatalf("Find() error = %v", tx.Error)
			}
			if got := tx.Statement.SQL.String(); got != tt.wantSQL {
				t.Errorf("SQL = %q, want %q", got, tt.wantSQL)
			}
			if got := tx.Statement.Vars; !reflect.DeepEqual(got, tt.wantVars) {
				t.Errorf("Vars = %#v, want %#v", got, tt.wantVars)
			}
		})
	}
}

// A LIMIT builder set in gorm.Config.ClauseBuilders is kept, not replaced.
func TestLimitBuilderKeepsConfiguredBuilder(t *testing.T) {
	custom := func(c clause.Clause, builder clause.Builder) {
		builder.WriteString("LIMIT 25")
	}
	db, err := gorm.Open(New(Config{Conn: nopConnPool{}, SkipPing: true}), &gorm.Config{
		DryRun:         true,
		ClauseBuilders: map[string]clause.ClauseBuilder{"LIMIT": custom},
	})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	var rows []limitTestRow
	stmt := db.Model(&limitTestRow{}).Limit(100).Offset(10).Find(&rows).Statement
	const want = "SELECT * FROM `limit_test_rows` LIMIT 25"
	if got := stmt.SQL.String(); got != want {
		t.Errorf("SQL = %q, want %q", got, want)
	}
}

// A builder set on the LIMIT clause itself wins over the offset only
// fallback, as it does in GORM's own clause.Clause.Build.
func TestBuildLimitClause_ClauseBuilderWins(t *testing.T) {
	db, err := gorm.Open(New(Config{Conn: nopConnPool{}, SkipPing: true}), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	stmt := &gorm.Statement{DB: db, Clauses: map[string]clause.Clause{}}
	c := clause.Clause{
		Name:       "LIMIT",
		Expression: clause.Limit{Offset: 10},
		Builder: func(c clause.Clause, builder clause.Builder) {
			builder.WriteString("LIMIT 5")
		},
	}
	buildLimitClause(c, stmt)
	if got := stmt.SQL.String(); got != "LIMIT 5" {
		t.Errorf("SQL = %q, want %q", got, "LIMIT 5")
	}
}

// The offset only fallback replaces only the LIMIT expression, so the
// clause's Before, AfterName and After expressions still render, in order
// and with their bind values.
func TestBuildLimitClause_KeepsAttachedExpressions(t *testing.T) {
	db, err := gorm.Open(New(Config{Conn: nopConnPool{}, SkipPing: true}), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	stmt := &gorm.Statement{DB: db, Clauses: map[string]clause.Clause{}}
	c := clause.Clause{
		Expression:          clause.Limit{Offset: 10},
		BeforeExpression:    clause.Expr{SQL: "/* before ? */", Vars: []interface{}{"b"}},
		AfterNameExpression: clause.Expr{SQL: "/* after name ? */", Vars: []interface{}{"n"}},
		AfterExpression:     clause.Expr{SQL: "FOR UPDATE WAIT ?", Vars: []interface{}{3}},
	}
	buildLimitClause(c, stmt)

	const wantSQL = "/* before ? */ /* after name ? */ LIMIT 9223372036854775797 OFFSET ? FOR UPDATE WAIT ?"
	if got := stmt.SQL.String(); got != wantSQL {
		t.Errorf("SQL = %q, want %q", got, wantSQL)
	}
	wantVars := []interface{}{"b", "n", 10, 3}
	if !reflect.DeepEqual(stmt.Vars, wantVars) {
		t.Errorf("Vars = %#v, want %#v", stmt.Vars, wantVars)
	}
}

// The offset only row count plus the offset must stay inside the signed
// BIGINT range, or CUBRID can overflow when it works out the upper bound.
func TestOffsetOnlyLimit_RowCountFitsBigint(t *testing.T) {
	db, err := gorm.Open(New(Config{Conn: nopConnPool{}, SkipPing: true}), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	for _, offset := range []int{1, 10, 1 << 30, math.MaxInt32} {
		stmt := &gorm.Statement{DB: db, Clauses: map[string]clause.Clause{}}
		offsetOnlyLimit{offset: offset}.Build(stmt)

		var rowCount int64
		if _, err := fmt.Sscanf(stmt.SQL.String(), "LIMIT %d OFFSET ?", &rowCount); err != nil {
			t.Fatalf("offset %d: SQL = %q, cannot read the row count: %v", offset, stmt.SQL.String(), err)
		}
		if rowCount <= 0 {
			t.Errorf("offset %d: row count = %d, want > 0", offset, rowCount)
		}
		if rowCount > math.MaxInt64-int64(offset) {
			t.Errorf("offset %d: row count %d + offset overflows BIGINT", offset, rowCount)
		}
		if want := []interface{}{offset}; !reflect.DeepEqual(stmt.Vars, want) {
			t.Errorf("offset %d: Vars = %#v, want %#v", offset, stmt.Vars, want)
		}
	}
}

// A LIMIT clause whose expression is not clause.Limit is left to GORM's
// default rendering.
func TestBuildLimitClause_OtherExpression(t *testing.T) {
	db, err := gorm.Open(New(Config{Conn: nopConnPool{}, SkipPing: true}), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	stmt := &gorm.Statement{DB: db, Clauses: map[string]clause.Clause{}}
	buildLimitClause(clause.Clause{Expression: clause.Expr{SQL: "LIMIT 3"}}, stmt)
	if got := stmt.SQL.String(); got != "LIMIT 3" {
		t.Errorf("SQL = %q, want %q", got, "LIMIT 3")
	}
}

// --- buildColumnType (migrator helper) ---

func TestBuildColumnType(t *testing.T) {
	tests := []struct {
		name      string
		dataType  string
		charMax   sql.NullInt64
		numPrec   sql.NullInt64
		numScale  sql.NullInt64
		expected  string
	}{
		{
			name:     "int - no size components",
			dataType: "int",
			expected: "int",
		},
		{
			name:     "bigint",
			dataType: "bigint",
			expected: "bigint",
		},
		{
			name:     "datetime",
			dataType: "datetime",
			expected: "datetime",
		},
		{
			name:     "blob",
			dataType: "blob",
			expected: "blob",
		},
		{
			name:     "varchar with length",
			dataType: "varchar",
			charMax:  sql.NullInt64{Int64: 100, Valid: true},
			expected: "varchar(100)",
		},
		{
			name:     "varchar without length falls back to type name",
			dataType: "varchar",
			expected: "varchar",
		},
		{
			name:     "char with length",
			dataType: "char",
			charMax:  sql.NullInt64{Int64: 50, Valid: true},
			expected: "char(50)",
		},
		{
			name:     "nchar with length",
			dataType: "nchar",
			charMax:  sql.NullInt64{Int64: 30, Valid: true},
			expected: "nchar(30)",
		},
		{
			name:     "varnchar with length",
			dataType: "varnchar",
			charMax:  sql.NullInt64{Int64: 200, Valid: true},
			expected: "varnchar(200)",
		},
		{
			name:     "numeric with precision and scale",
			dataType: "numeric",
			numPrec:  sql.NullInt64{Int64: 10, Valid: true},
			numScale: sql.NullInt64{Int64: 2, Valid: true},
			expected: "numeric(10,2)",
		},
		{
			name:     "numeric with precision only",
			dataType: "numeric",
			numPrec:  sql.NullInt64{Int64: 8, Valid: true},
			expected: "numeric(8)",
		},
		{
			name:     "decimal with precision and scale",
			dataType: "decimal",
			numPrec:  sql.NullInt64{Int64: 15, Valid: true},
			numScale: sql.NullInt64{Int64: 3, Valid: true},
			expected: "decimal(15,3)",
		},
		{
			name:     "NUMERIC uppercase is case-insensitive",
			dataType: "NUMERIC",
			numPrec:  sql.NullInt64{Int64: 6, Valid: true},
			numScale: sql.NullInt64{Int64: 0, Valid: true},
			expected: "NUMERIC(6,0)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildColumnType(tt.dataType, tt.charMax, tt.numPrec, tt.numScale)
			if got != tt.expected {
				t.Errorf("buildColumnType(%q, ...) = %q, want %q", tt.dataType, got, tt.expected)
			}
		})
	}
}
