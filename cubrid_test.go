package cubrid

import (
	"database/sql"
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
	cfg := &Config{Conn: &sql.DB{}, SkipPing: true}
	if _, err := gorm.Open(&Dialector{Config: cfg}, &gorm.Config{DisableAutomaticPing: true}); err != nil {
		t.Fatalf("Open: %v", err)
	}
	// The default driver name must be resolved without writing it back.
	if cfg.DriverName != "" {
		t.Errorf("Initialize mutated the shared Config: DriverName = %q", cfg.DriverName)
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
		{"numeric", &schema.Field{DataType: schema.Float, Precision: 10, Scale: 2}, "numeric(10,2)"},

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

// --- buildColumnType (migrator helper) ---
