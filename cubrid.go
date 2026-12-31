// Package cubrid implements a GORM dialector for CUBRID database.
//
// # Usage
//
// Users must import the CUBRID SQL driver separately:
//
//	import _ "github.com/cubrid-lab/cubrid-go"
//
// Then open a connection using the CUBRID DSN format:
//
//	cubrid://[user[:password]]@host[:port]/database[?autocommit=true&timeout=30s]
//
// Example:
//
//	db, err := gorm.Open(cubrid.Open("cubrid://public:@localhost:33000/demodb"), &gorm.Config{})
package cubrid

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/migrator"
	"gorm.io/gorm/schema"
)

// DefaultStringSize is the default length used for string (VARCHAR) fields
// when no explicit size is provided.
const DefaultStringSize uint = 256

// Config holds CUBRID-specific configuration for the Dialector.
type Config struct {
	// DriverName overrides the default SQL driver name ("cubrid").
	// Useful when using a custom-registered driver.
	DriverName string

	// DSN is the CUBRID data source name.
	// Format: cubrid://[user[:password]]@host[:port]/database[?autocommit=true&timeout=30s]
	// Example: cubrid://public:@localhost:33000/demodb
	DSN string

	// Conn allows providing an existing *sql.DB connection pool instead of
	// opening a new connection via DSN.
	Conn gorm.ConnPool

	// DefaultStringSize sets the default length for VARCHAR fields.
	// Defaults to 256 if not set.
	DefaultStringSize uint

	// SkipPing skips the connection validation Ping() on Initialize.
	// Useful for lazy connections, test environments, or when the caller
	// manages connection health separately.
	SkipPing bool
}

// Dialector implements gorm.Dialector for CUBRID databases.
type Dialector struct {
	*Config
}

// Open creates a new CUBRID Dialector from a DSN string.
//
// DSN format: cubrid://[user[:password]]@host[:port]/database[?autocommit=true&timeout=30s]
//
// Note: The CUBRID SQL driver must be imported separately:
//
//	import _ "github.com/cubrid-lab/cubrid-go"
func Open(dsn string) gorm.Dialector {
	return &Dialector{Config: &Config{DSN: dsn}}
}

// New creates a new CUBRID Dialector from a Config struct.
func New(config Config) gorm.Dialector {
	return &Dialector{Config: &config}
}

// Name returns the dialect name ("cubrid").
func (dialector Dialector) Name() string {
	return "cubrid"
}

// Initialize sets up the CUBRID connection pool and registers GORM callbacks.
// If Config.Conn is provided, it is used directly; otherwise a new connection
// is opened using Config.DSN.
func (dialector Dialector) Initialize(db *gorm.DB) (err error) {
	// Resolve driver name locally to avoid mutating the shared *Config.
	driverName := dialector.DriverName
	if driverName == "" {
		driverName = "cubrid"
	}

	if dialector.Conn != nil {
		db.ConnPool = dialector.Conn
	} else {
		db.ConnPool, err = sql.Open(driverName, dialector.DSN) // #nosec G201 -- DSN is user-provided configuration, not injectable
		if err != nil {
			return fmt.Errorf("failed to open database connection: %w", err)
		}
	}

	// GORM's default lists leave ORDER BY and LIMIT out of UPDATE and DELETE,
	// so a statement limited to one row would change every matching row.
	callbacks.RegisterDefaultCallbacks(db, &callbacks.Config{
		UpdateClauses: []string{"UPDATE", "SET", "WHERE", "ORDER BY", "LIMIT"},
		// The server refuses DELETE ... ORDER BY. The clause is in this list so
		// that an ordered, limited delete can never run without its order;
		// checkLimitedDelete takes an order without a limit out again.
		DeleteClauses: []string{"DELETE", "FROM", "WHERE", "ORDER BY", "LIMIT"},
	})
	// Keep a builder the caller set in gorm.Config.ClauseBuilders.
	if _, ok := db.ClauseBuilders["LIMIT"]; !ok {
		db.ClauseBuilders["LIMIT"] = buildLimitClause
	}
	if _, ok := db.ClauseBuilders["ON CONFLICT"]; !ok {
		db.ClauseBuilders["ON CONFLICT"] = buildOnConflictClause
	}
	if _, ok := db.ClauseBuilders["FOR"]; !ok {
		db.ClauseBuilders["FOR"] = buildLockingClause
	}
	if err = db.Callback().Create().Replace("gorm:create", createRowByRow(callbacks.Create(&callbacks.Config{}))); err != nil {
		return fmt.Errorf("cubrid: register create callback: %w", err)
	}

	// Runs before BeforeDelete hooks, so a refused delete changes nothing, and
	// again after them, because a hook can add a limit, but before GORM deletes
	// associations.
	for _, step := range [][2]string{
		{"cubrid:check_limited_delete", "gorm:before_delete"},
		{"cubrid:check_limited_delete_after_hooks", "gorm:delete_before_associations"},
	} {
		if err = db.Callback().Delete().Before(step[1]).Register(step[0], checkLimitedDelete); err != nil {
			return fmt.Errorf("cubrid: register delete callback: %w", err)
		}
	}
	if err = registerReturningChecks(db); err != nil {
		return err
	}

	if dialector.SkipPing {
		// gorm.Open pings the pool itself after Initialize unless this is set,
		// so SkipPing has to turn that ping off as well.
		db.DisableAutomaticPing = true
	} else {
		if sqlDB, ok := db.ConnPool.(*sql.DB); ok {
			if err = sqlDB.Ping(); err != nil {
				// A pool this call opened is released here, so an application
				// that retries gorm.Open while the server is down does not
				// accumulate unreleased pools. A pool the caller supplied
				// through Config.Conn belongs to the caller and stays open.
				if dialector.Conn == nil {
					_ = sqlDB.Close()
				}
				return fmt.Errorf("failed to ping database: %w", err)
			}
		}
	}
	return nil
}

// checkLimitedDelete refuses three deletes that CUBRID cannot run as asked:
//   - with an offset: CUBRID has no OFFSET in DELETE, nor in the UPDATE that a
//     soft delete sends.
//   - with an order and a limit: CUBRID has no DELETE ... ORDER BY, so the
//     server would pick the rows. A soft delete is an UPDATE, which accepts
//     both. Without a limit the order changes nothing and is left out.
//   - with selected associations and a limit: GORM deletes those of every given
//     parent before it deletes the parents.
func checkLimitedDelete(db *gorm.DB) {
	stmt := db.Statement
	limit, ok := stmt.Clauses["LIMIT"].Expression.(clause.Limit)
	limited, skips := limit.Limit != nil && *limit.Limit >= 0, limit.Offset > 0
	if db.Error != nil {
		return
	}
	if !ok || !limited && !skips {
		delete(stmt.Clauses, "ORDER BY")
		return
	}
	if skips {
		_ = db.AddError(errors.New("cubrid: DELETE does not support OFFSET; select the keys first and delete by key"))
		return
	}
	if _, ordered := stmt.Clauses["ORDER BY"]; ordered && !isSoftDelete(db) {
		_ = db.AddError(errors.New("cubrid: DELETE does not support ORDER BY with LIMIT; select the keys first and delete by key"))
		return
	}
	if stmt.Schema == nil {
		return
	}
	selected, _ := stmt.SelectAndOmitColumns(true, false)
	for name := range stmt.Schema.Relationships.Relations {
		if selected[name] {
			_ = db.AddError(fmt.Errorf("cubrid: cannot delete association %q together with LIMIT; select the keys first and delete by key", name))
			return
		}
	}
}

// isSoftDelete reports whether GORM will send this delete as an UPDATE. The
// delete clauses of a field type can replace the statement, as gorm.DeletedAt
// does, or only add a condition, which leaves it a DELETE. To tell them apart,
// they are applied to a copy of the statement with an empty model, and the SQL
// they build decides. Nothing is sent and the caller's model does not change.
// A field type that decides by the value of the model can still be taken for a
// soft delete and send a DELETE. That one keeps its ORDER BY, so the server
// refuses it.
func isSoftDelete(db *gorm.DB) bool {
	parsed := db.Statement.Schema
	if parsed == nil || len(parsed.DeleteClauses) == 0 || db.Statement.Unscoped {
		return false
	}
	// Session copies the statement when it is asked to skip hooks.
	stmt := db.Session(&gorm.Session{SkipHooks: true, DryRun: true}).Statement
	model := reflect.New(parsed.ModelType)
	stmt.Model, stmt.Dest, stmt.ReflectValue = model.Interface(), model.Interface(), model.Elem()
	for _, c := range parsed.DeleteClauses {
		stmt.AddClause(c)
	}
	// The field can put a comment or a hint in front.
	built := strings.TrimSpace(stmt.SQL.String())
	for strings.HasPrefix(built, "/*") {
		_, rest, _ := strings.Cut(built, "*/")
		built = strings.TrimSpace(rest)
	}
	return strings.HasPrefix(built, "UPDATE")
}

// buildLimitClause renders GORM's LIMIT clause. CUBRID rejects a bare
// OFFSET, so an offset without a usable limit gets the largest row count
// whose sum with the offset still fits in a signed BIGINT. Every other case
// renders exactly as clause.Limit does, and a builder set on the clause
// itself still runs first, as in GORM.
// Only the LIMIT expression is replaced, so the clause's Before, AfterName
// and After expressions still render through clause.Clause.Build.
func buildLimitClause(c clause.Clause, builder clause.Builder) {
	if limit, ok := c.Expression.(clause.Limit); ok && c.Builder == nil &&
		limit.Offset > 0 && (limit.Limit == nil || *limit.Limit < 0) {
		c.Expression = offsetOnlyLimit{offset: limit.Offset}
	}
	c.Build(builder)
}

// offsetOnlyLimit renders an offset without a row limit in a form CUBRID
// accepts. CUBRID has no unsigned BIGINT, so MySQL's 18446744073709551615
// cannot be used as "no limit". The row count is math.MaxInt64 minus the
// offset, so offset + row count never goes past the signed BIGINT range.
type offsetOnlyLimit struct {
	offset int
}

func (l offsetOnlyLimit) Build(builder clause.Builder) {
	rowCount := math.MaxInt64 - int64(l.offset)
	builder.WriteString("LIMIT " + strconv.FormatInt(rowCount, 10) + " OFFSET ") // #nosec G104 -- clause.Builder buffer write; error always nil
	builder.AddVar(builder, l.offset)
}

// Migrator returns a CUBRID-specific Migrator for schema management.
func (dialector Dialector) Migrator(db *gorm.DB) gorm.Migrator {
	return Migrator{
		Migrator: migrator.Migrator{
			Config: migrator.Config{
				DB:                          db,
				Dialector:                   dialector,
				CreateIndexAfterCreateTable: true,
			},
		},
	}
}

// DataTypeOf returns the CUBRID SQL data type for the given schema field.
//
// Supported GORM schema types and their CUBRID equivalents:
//   - Bool      → SMALLINT
//   - Int       → TINYINT / SMALLINT / INT / BIGINT (by size)
//   - Uint      → SMALLINT / INT / BIGINT (the next larger signed type)
//   - Float     → FLOAT / DOUBLE / NUMERIC(p,s)
//   - String    → VARCHAR(n) / CLOB
//   - Time      → DATETIME
//   - Bytes     → BLOB
func (dialector Dialector) DataTypeOf(field *schema.Field) string {
	switch field.DataType {
	case schema.Bool:
		// CUBRID has no BOOLEAN column type and rejects a display width such as TINYINT(1).
		return "smallint"
	case schema.Int, schema.Uint:
		return intSQLType(field)
	case schema.Float:
		return floatSQLType(field)
	case schema.String:
		return dialector.stringSQLType(field)
	case schema.Time:
		return "datetime"
	case schema.Bytes:
		return "blob"
	default:
		sqlType := string(field.DataType)
		if field.AutoIncrement && !strings.Contains(strings.ToLower(sqlType), "auto_increment") {
			sqlType += " auto_increment"
		}
		return sqlType
	}
}

// intSQLType maps an integer schema field to the appropriate CUBRID SQL type.
// CUBRID has no unsigned integer types, so a uint field gets the next larger
// signed type. There is none above BIGINT: values of uint and uint64 fields
// above math.MaxInt64 do not fit.
func intSQLType(field *schema.Field) string {
	bits := field.Size
	if field.DataType == schema.Uint {
		bits++ // the sign bit
	}
	var sqlType string
	switch {
	case bits <= 8:
		sqlType = "tinyint"
	case bits <= 16:
		sqlType = "smallint"
	case bits <= 32:
		sqlType = "int"
	default:
		sqlType = "bigint"
	}
	if field.AutoIncrement {
		sqlType += " auto_increment"
	}
	return sqlType
}

// floatSQLType maps a float schema field to the appropriate CUBRID SQL type.
func floatSQLType(field *schema.Field) string {
	if field.Precision > 0 {
		return fmt.Sprintf("numeric(%d,%d)", field.Precision, field.Scale)
	}
	if field.Size <= 32 {
		return "float"
	}
	return "double"
}

func (dialector Dialector) stringSQLType(field *schema.Field) string {
	size := field.Size
	if size == 0 {
		defaultSize := dialector.DefaultStringSize
		if defaultSize == 0 {
			defaultSize = DefaultStringSize
		}
		size = int(defaultSize)
	}
	if size >= 65536 {
		return "clob"
	}
	return fmt.Sprintf("varchar(%d)", size)
}

// DefaultValueOf returns the DEFAULT keyword expression for a field's default value.
func (dialector Dialector) DefaultValueOf(_ *schema.Field) clause.Expression {
	return clause.Expr{SQL: "DEFAULT"}
}

// BindVarTo writes a "?" positional bind variable placeholder.
// CUBRID uses MySQL-style "?" placeholders.
func (dialector Dialector) BindVarTo(writer clause.Writer, _ *gorm.Statement, _ interface{}) {
	writer.WriteByte('?') // #nosec G104 -- clause.Writer buffer write; error always nil
}

// QuoteTo writes a backtick-quoted identifier to writer.
// Handles dot-separated schema.table identifiers and backtick escaping.
func (dialector Dialector) QuoteTo(writer clause.Writer, str string) {
	writer.WriteByte('`') // #nosec G104 -- clause.Writer buffer write; error always nil
	if strings.Contains(str, ".") {
		parts := strings.SplitN(str, ".", 2)
		writer.WriteString(strings.ReplaceAll(parts[0], "`", "``")) // #nosec G104 -- clause.Writer buffer write; error always nil
		writer.WriteString("`.`") // #nosec G104 -- clause.Writer buffer write; error always nil
		writer.WriteString(strings.ReplaceAll(parts[1], "`", "``")) // #nosec G104 -- clause.Writer buffer write; error always nil
	} else {
		writer.WriteString(strings.ReplaceAll(str, "`", "``")) // #nosec G104 -- clause.Writer buffer write; error always nil
	}
	writer.WriteByte('`') // #nosec G104 -- clause.Writer buffer write; error always nil
}

// Explain formats an SQL statement with its bind variables substituted,
// for use in logging and debugging.
func (dialector Dialector) Explain(sql string, vars ...interface{}) string {
	return logger.ExplainSQL(sql, nil, `'`, vars...)
}
