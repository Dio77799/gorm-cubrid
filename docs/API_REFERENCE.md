# API Reference

Complete API documentation for the GORM CUBRID dialect (`gorm-cubrid`).

## Architecture

```mermaid
flowchart TD
    App[Application Code] --> GORM[GORM Framework]
    GORM --> Dialector[gorm-cubrid Dialector]
    Dialector --> Driver[cubrid-go Driver]
    Driver --> CAS[CAS Protocol]
    CAS --> CUBRID[(CUBRID Database)]

    subgraph "gorm-cubrid"
        Dialector --> Migrator[Migrator]
        Dialector --> DataTypeOf[DataTypeOf]
        Dialector --> QuoteTo[QuoteTo]
        Dialector --> BindVarTo[BindVarTo]
    end
```

## Quick Start

```go
import (
    "gorm.io/gorm"
    cubrid "github.com/cubrid-lab/gorm-cubrid"
    _ "github.com/cubrid-lab/cubrid-go"
)

db, err := gorm.Open(cubrid.Open("cubrid://dba@localhost:33000/demodb"), &gorm.Config{})
```

## Types

### `Config`

Configuration struct for the CUBRID dialect.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `DriverName` | `string` | `"cubrid"` | SQL driver name. Override for custom-registered drivers. |
| `DSN` | `string` | — | Data source name. Format: `cubrid://[user[:password]]@host[:port]/database` |
| `Conn` | `gorm.ConnPool` | `nil` | Existing connection pool. When set, `DSN` is ignored. |
| `DefaultStringSize` | `uint` | `256` | Default VARCHAR length when no explicit size is provided. |
| `SkipPing` | `bool` | `false` | Skip `Ping()` on initialization. Useful for lazy connections. |

### `Dialector`

Implements `gorm.Dialector` for CUBRID databases.

```go
type Dialector struct {
    *Config
}
```

### `Migrator`

CUBRID-specific migrator for schema management. Embeds `gorm.Migrator` with CUBRID customizations. `RenameIndex` always returns an error, because CUBRID cannot rename an index: create the new index and drop the old one.

## Functions

### `Open(dsn string) gorm.Dialector`

Creates a new CUBRID Dialector from a DSN string.

```go
db, err := gorm.Open(cubrid.Open("cubrid://dba@localhost:33000/demodb"), &gorm.Config{})
```

**DSN format**: `cubrid://[user[:password]]@host[:port]/database[?autocommit=true&timeout=30s]`

### `New(config Config) gorm.Dialector`

Creates a new CUBRID Dialector from a `Config` struct. Use this for advanced configuration.

```go
db, err := gorm.Open(cubrid.New(cubrid.Config{
    DSN:               "cubrid://dba@localhost:33000/demodb",
    DefaultStringSize: 512,
    SkipPing:          true,
}), &gorm.Config{})
```

## Dialector Methods

### `Name() string`

Returns `"cubrid"`.

### `Initialize(db *gorm.DB) error`

Sets up the connection pool and registers GORM callbacks. Opens a new connection via `DSN` unless `Config.Conn` is provided. Pings the database unless `SkipPing` is true.

### `DataTypeOf(field *schema.Field) string`

Maps GORM schema types to CUBRID SQL types:

| GORM Type | CUBRID SQL Type | Notes |
|-----------|----------------|-------|
| `Bool` | `SMALLINT` | Stored as `0` and `1` |
| `Int` (≤8 bit) | `TINYINT` | CUBRID stores it as `SMALLINT` |
| `Int` (≤16 bit) | `SMALLINT` | |
| `Int` (≤32 bit) | `INT` | |
| `Int` (>32 bit) | `BIGINT` | |
| `Uint` (≤8 bit) | `SMALLINT` | CUBRID has no unsigned types, so each gets the next larger signed type |
| `Uint` (≤16 bit) | `INT` | |
| `Uint` (≤32 bit) | `BIGINT` | |
| `Uint` (>32 bit) | `BIGINT` | Values above 9223372036854775807 do not fit |
| `Float` (≤32 bit) | `FLOAT` | |
| `Float` (>32 bit) | `DOUBLE` | |
| `Float` (precision>0) | `NUMERIC(p,s)` | |
| `String` (size<65536) | `VARCHAR(n)` | Default size: 256 |
| `String` (size≥65536) | `CLOB` | Reads return a LOB locator |
| `Time` | `DATETIME` | |
| `Bytes` | `BLOB` | Reads return a LOB locator |

### `Migrator(db *gorm.DB) gorm.Migrator`

Returns a CUBRID-specific migrator. Creates indexes after table creation (`CreateIndexAfterCreateTable: true`).

### `QuoteTo(writer clause.Writer, str string)`

Writes backtick-quoted identifiers. Handles dot-separated `schema.table` names with proper escaping.

### `BindVarTo(writer clause.Writer, stmt *gorm.Statement, v interface{})`

Writes `?` positional placeholder (MySQL-style).

### `DefaultValueOf(field *schema.Field) clause.Expression`

Returns `DEFAULT` keyword expression.

### `Explain(sql string, vars ...interface{}) string`

Formats SQL with bind variables substituted for debugging/logging.

### `SavePoint(tx *gorm.DB, name string) error`

Sends `SAVEPOINT name`. GORM calls it for `tx.SavePoint(name)` and for a `db.Transaction` inside another one. The name can have ASCII letters, digits and underscores, and does not start with a digit. Any other name returns an error and is not sent.

### `RollbackTo(tx *gorm.DB, name string) error`

Sends `ROLLBACK TO SAVEPOINT name`. GORM calls it for `tx.RollbackTo(name)` and for a nested `db.Transaction` that fails. Only the work since the savepoint is undone, and the transaction goes on.

- **The context has ended:** the rollback is still sent. It has 30 seconds after the end of the context.
- **The rollback fails**, for example because the server refuses the name or the connection is lost: the work is still in the transaction, so `RollbackTo` rolls back the whole transaction. This also ends the transaction of an explicit `tx.RollbackTo(name)`. A later commit returns an error that wraps `sql.ErrTxDone`. GORM does not return the error of the rollback in a nested `db.Transaction`.
- **The rollback of the whole transaction fails too, or gets no answer within 30 seconds:** the error says that it `is not confirmed`. A later commit is still refused (by `database/sql`; a connection pool of your own must do that itself), but it is not known whether the server has undone the work. Without an answer, the connection stays in use until the driver returns, and the server can hold the locks of the transaction. This case is tested only offline, with a stand-in for the driver.
- **The transaction failed to start or has ended:** nothing is sent. The error is the one of `Begin`, or `sql.ErrTxDone`.

### `Translate(err error) error`

Implements `gorm.ErrorTranslator`. With `gorm.Config{TranslateError: true}`, GORM passes statement errors through it:

| CUBRID server error code | GORM error |
|--------------------------|------------|
| `-670`, `-886` (unique or primary key violation) | `gorm.ErrDuplicatedKey` |
| `-922`, `-924` (foreign key violation) | `gorm.ErrForeignKeyViolated` |

The original error stays wrapped, so `errors.Is` and `errors.As` still find it and the `cubrid-go` error inside it. The code is read from the `Code` field of the driver error, never from the message. Only the `cubrid-go` error types (`CubridError`, `IntegrityError`, `ProgrammingError`, `OperationalError` under `github.com/cubrid-lab/cubrid-go` or `github.com/cubrid-labs/cubrid-go`) are read, found through both `Unwrap() error` and `Unwrap() []error` (`errors.Join`); hook and application errors with a `Code` field are not translated. Codes that the CAS broker reports (`Indicator` other than `-2`) and all other errors are returned unchanged. Checked offline with driver shaped errors; not yet run against a live CUBRID server.

## Constants

| Constant | Value | Description |
|----------|-------|-------------|
| `DefaultStringSize` | `256` | Default VARCHAR length |

## Connection Examples

```go
// Basic connection
db, err := gorm.Open(cubrid.Open("cubrid://dba@localhost:33000/demodb"), &gorm.Config{})

// With password
db, err := gorm.Open(cubrid.Open("cubrid://dba:secret@localhost:33000/demodb"), &gorm.Config{})

// With query parameters
db, err := gorm.Open(cubrid.Open("cubrid://dba@localhost:33000/demodb?autocommit=true&timeout=30s"), &gorm.Config{})

// Using existing connection pool
sqlDB, _ := sql.Open("cubrid", "cubrid://dba@localhost:33000/demodb")
db, err := gorm.Open(cubrid.New(cubrid.Config{Conn: sqlDB}), &gorm.Config{})
```

## CRUD Operations

```go
// Create
db.Create(&User{Name: "Alice", Age: 30})

// Read
var user User
db.First(&user, 1)
db.Where("name = ?", "Alice").First(&user)

// Update
db.Model(&user).Update("age", 31)

// Delete
db.Delete(&user)
```

## Auto-Migration

```go
db.AutoMigrate(&User{}, &Product{}, &Order{})
```

## Limitations

- No `RETURNING`: `clause.Returning` on an update or delete returns an error and changes nothing; on `Create` it is ignored
- No `RenameIndex`: it returns an error
- No JSON query helpers; a `string` field with `type:json` creates a native `JSON` column
- LOB columns need an explicit column type, and `uint64` values above 9223372036854775807 do not fit: see [known limitations](../README.md#known-limitations)
- No sequence/serial — uses `AUTO_INCREMENT`
