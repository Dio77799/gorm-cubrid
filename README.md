<!-- CUBRID-LAB-ICON:START -->
<p align="center">
  <a href="https://github.com/cubrid-lab/brand"><img src="https://raw.githubusercontent.com/cubrid-lab/brand/e55990a6a0b2c3b0d133985951d41e42b62a8588/dist/icons/gorm-cubrid.svg" alt="gorm-cubrid icon (CUBRID Lab brand repository)" width="120"></a>
</p>
<!-- CUBRID-LAB-ICON:END -->

# GORM CUBRID Driver

<!-- BADGES:START -->
[![Go Reference](https://pkg.go.dev/badge/github.com/cubrid-lab/gorm-cubrid.svg)](https://pkg.go.dev/github.com/cubrid-lab/gorm-cubrid)
[![v0.1.0](https://img.shields.io/badge/version-v0.1.0-blue.svg)](https://github.com/cubrid-lab/gorm-cubrid/releases)
[![Go 1.21+](https://img.shields.io/badge/go-1.21%2B-00ADD8.svg)](https://go.dev)
[![ci workflow](https://github.com/cubrid-lab/gorm-cubrid/actions/workflows/ci.yml/badge.svg)](https://github.com/cubrid-lab/gorm-cubrid/actions/workflows/ci.yml)
[![license](https://img.shields.io/github/license/cubrid-lab/gorm-cubrid)](https://github.com/cubrid-lab/gorm-cubrid/blob/main/LICENSE)
[![GitHub stars](https://img.shields.io/github/stars/cubrid-lab/gorm-cubrid)](https://github.com/cubrid-lab/gorm-cubrid)
<!-- BADGES:END -->


CUBRID database driver for [GORM](https://gorm.io/).

> **Maintenance only.** This package gets bug fixes and compatibility updates. New GORM features are developed in [`cubrid-go/dialector`](https://github.com/cubrid-lab/cubrid-go/tree/main/dialector). [Two dialects](docs/DIALECT_CONTRACT.md#5-two-dialects) compares them and says how to change the import.

```mermaid
flowchart TD
    A[Application] --> B[GORM]
    B --> C[gorm-cubrid Dialector]
    C --> D[cubrid-go database/sql]
    D --> E[CUBRID Server]
```

## Requirements

- Go 1.21+
- A CUBRID 11.4 or 11.2 server. CI runs the live tests on 11.4 for every push to
  `main` and every pull request to `main` that changes more than documentation.
  The same tests passed on 11.2.9 on 2026-12-28, but no pull request check runs
  them there. Other versions are not covered. On 10.2 and 11.0 a second `AutoMigrate`
  of an unchanged model with an index fails with error -272, and 10.2 can change
  stored values when a column is altered.

## Installation

```bash
go get github.com/cubrid-lab/gorm-cubrid
```

The CUBRID Go SQL driver must also be installed:

```bash
go get github.com/cubrid-lab/cubrid-go
```

`cubrid-go` is a pure Go driver — no CGO or native libraries required.

> **Import path change:** the gorm-cubrid module path is `github.com/cubrid-lab/gorm-cubrid` starting with the first release after v0.1.0; v0.1.0 is published as `github.com/cubrid-labs/gorm-cubrid`. The driver import path is `github.com/cubrid-lab/cubrid-go` starting with cubrid-go v0.3.0; cubrid-go v0.2.1 and earlier are published as `github.com/cubrid-labs/cubrid-go`. See the [upgrade notes](docs/releases/v0.2.0.md#upgrade-notes) and [migrating the driver import](docs/TROUBLESHOOTING.md#migrating-the-driver-import).

## Usage

```go
package main

import (
    _ "github.com/cubrid-lab/cubrid-go" // register CUBRID SQL driver

    cubrid "github.com/cubrid-lab/gorm-cubrid"
    "gorm.io/gorm"
)

func main() {
    // DSN format: cubrid://[user[:password]]@host[:port]/database[?autocommit=true&timeout=30s]
    dsn := "cubrid://public:@localhost:33000/demodb"

    db, err := gorm.Open(cubrid.Open(dsn), &gorm.Config{})
    if err != nil {
        panic(err)
    }

    // AutoMigrate example
    type Product struct {
        gorm.Model
        Name  string
        Price float64
    }
    db.AutoMigrate(&Product{})
}
```

### Advanced Configuration

```go
db, err := gorm.Open(cubrid.New(cubrid.Config{
    DSN:               "cubrid://public:@localhost:33000/demodb",
    DefaultStringSize: 512, // default VARCHAR size (default: 256)
}), &gorm.Config{})
```

### Using an Existing Connection

```go
import "database/sql"

sqlDB, err := sql.Open("cubrid", "cubrid://public:@localhost:33000/demodb")
if err != nil {
    panic(err)
}

db, err := gorm.Open(cubrid.New(cubrid.Config{Conn: sqlDB}), &gorm.Config{})
```

## Data Type Mapping

| Go / GORM Type | CUBRID Type |
|---|---|
| `bool` | `TINYINT(1)`, which CUBRID rejects: see [known limitations](#known-limitations) |
| `int8`, `uint8` | `TINYINT` |
| `int16`, `uint16` | `SMALLINT` |
| `int32`, `uint32` | `INT` |
| `int64`, `uint64` | `BIGINT` |
| `float32` | `FLOAT` |
| `float64` | `DOUBLE` |
| `float` with precision | `NUMERIC(p, s)` |
| `string` (size < 65536) | `VARCHAR(n)` |
| `string` (size ≥ 65536) | `CLOB`, reads return a locator: see [known limitations](#known-limitations) |
| `time.Time` | `DATETIME` |
| `[]byte` | `BLOB`, reads return a locator: see [known limitations](#known-limitations) |

## DSN Format

```
cubrid://[user[:password]]@host[:port]/database[?autocommit=true&timeout=30s]
```

| Field | Description | Example |
|---|---|---|
| `host` | CUBRID server hostname or IP (required) | `localhost` |
| `port` | CUBRID broker port (default: 33000) | `33000` |
| `database` | Database name (required) | `demodb` |
| `user` | Database user (optional) | `public` |
| `password` | User password (optional) | `` |

Example:
```
cubrid://dba:password@localhost:33000/demodb
```

## Supported Features

These work on CUBRID 11.4 and 11.2 with cubrid-go v0.3.0:

- `AutoMigrate`: create tables, columns, indexes and foreign keys, and run again
  without changes on an unchanged model
- `CreateTable` / `DropTable`
- `HasTable` / `HasColumn` / `HasIndex`
- `GetTables` / `ColumnTypes`
- Standard GORM CRUD operations
- Associations (HasOne, HasMany, BelongsTo, ManyToMany) and `Preload`
- Transactions, and nested transactions through savepoints. When a nested one
  fails, only its work is undone, also when its context has ended. If the rollback
  to the savepoint fails, for example because the connection is lost, the dialect
  rolls back the whole transaction. With a transaction of `database/sql`, the
  outer commit then returns an error that wraps `sql.ErrTxDone`; a connection pool
  of your own must refuse it itself. The same applies to your own `tx.RollbackTo(name)`: if the
  server refuses it, for example because no savepoint has this name, the
  transaction has ended. See
  [`RollbackTo`](docs/API_REFERENCE.md#rollbacktotx-gormdb-name-string-error)
- Hooks. When `BeforeUpdate` replaces a value of `Update("name", ...)` or of a map,
  call `SetColumn("name", ...)` with the same key. With `"Name"` GORM assigns the
  column twice, and CUBRID refuses that with error -494
- `TranslateError`: unique and foreign key violations become `gorm.ErrDuplicatedKey` and `gorm.ErrForeignKeyViolated`

### Known limitations

| Go field | What happens | What to use now |
|---|---|---|
| `bool` | `AutoMigrate` sends `TINYINT(1)`, a syntax error on CUBRID ([#75](https://github.com/cubrid-lab/gorm-cubrid/issues/75)) | `gorm:"type:smallint"`, which stores and reads `true` and `false` |
| `uint16`, `uint32` | the column is a signed type of the same width, so a value above 32767 or 2147483647 fails with error -494 ([#75](https://github.com/cubrid-lab/gorm-cubrid/issues/75)) | `gorm:"type:integer"` for `uint16` (not `type:int`, which GORM reads as its own size-based type), `gorm:"type:bigint"` for `uint32` |
| `uint`, `uint64` | the column is `BIGINT`; Go's `database/sql` refuses a value above 9223372036854775807 | keep values in the signed range |
| `[]byte` | the value is stored, but a read returns the bytes of a LOB locator instead of the content ([cubrid-go#115](https://github.com/cubrid-lab/cubrid-go/issues/115)) | `gorm:"type:bit varying(n)"`, with `n` in bits |
| `string` with size 65536 or more | the same as `[]byte`, for the `CLOB` column | `gorm:"type:varchar(n)"` with a large `n` |

## AutoMigrate with CUBRID

Basic usage:

```go
type User struct {
    ID   uint
    Name string
}

type Product struct {
    ID    uint
    Name  string
    Price float64
}

if err := db.AutoMigrate(&User{}, &Product{}); err != nil {
    panic(err)
}
```

Best practices and CUBRID-specific notes:

- Give every `bool` field `gorm:"type:smallint"`. CUBRID has no `BOOLEAN` column type, and the default mapping is rejected (see [known limitations](#known-limitations)).
- CUBRID has a native `JSON` type. A `string` field with `gorm:"type:json"` creates a `JSON` column and reads the document back as text. gorm-cubrid adds no JSON query helpers; use raw SQL such as `JSON_EXTRACT`.
- CUBRID runs DDL inside the current transaction. A rollback of `db.Transaction` undoes a `CREATE TABLE`, an added column, a `DROP INDEX` and a `DROP TABLE` inside it; the live tests cover these four. Outside a transaction, and with the default `autocommit=true`, each statement commits by itself, so a migration that fails midway leaves its earlier statements in place.
- Keep index definitions explicit (`gorm:"index"`, `gorm:"uniqueIndex"`) and review generated indexes for large tables before production rollout.
- `AutoMigrate` handles table creation and additive changes well, but complex column type changes and some `ALTER TABLE` patterns may require manual SQL.
- For production-critical systems, prefer versioned/manual migration files (or a dedicated migration tool) for deterministic review and rollback planning.

## Soft Delete Support

GORM soft delete works with CUBRID when a model includes `gorm.DeletedAt`.

```go
import "gorm.io/gorm"

type User struct {
    ID        uint
    Name      string
    DeletedAt gorm.DeletedAt `gorm:"index"`
}

// Soft delete: sets deleted_at instead of physical delete.
db.Delete(&user)

// Normal queries automatically exclude rows where deleted_at is not NULL.
var users []User
db.Find(&users)

// Include soft-deleted rows.
db.Unscoped().Find(&users)

// Permanently delete rows.
db.Unscoped().Delete(&user)
```

Notes:

- This works because CUBRID supports `DATETIME` columns and `WHERE ... IS NULL` filters used by GORM soft delete.
- Soft delete in GORM is application-level behavior (query/update conventions), not a database-native soft-delete feature.

## Limited updates and deletes

`Limit` and `Order` apply to `UPDATE`, including soft deletes. `DELETE` accepts
`Limit` only: CUBRID has no `DELETE ... ORDER BY`, so `Order` with `Limit`
returns an error and deletes nothing. So does `Limit` on a delete that also
selects associations, because GORM would delete the associations of every given
row. `Offset` returns an error for both. For a delete, these errors come before
any `BeforeDelete` hook runs.

`db.First(&user).Delete(&user)` in one chain returns the `Order` with `Limit`
error too, because the delete inherits the `ORDER BY` and `LIMIT 1` of `First`.
`Last` does the same. Call `db.Delete(&user)` separately, or use `Take`, which
adds no order. A soft delete accepts both and is not affected.

An `UPDATE` with `Limit` still saves the associations of every model in the slice
that you pass, also of rows that the limit leaves out. Add
`Omit(clause.Associations)` when the slice can hold more models than the limit.

## RETURNING

CUBRID has no `RETURNING`. `clause.Returning` on an update or a delete returns an
error and changes nothing. This includes soft deletes and `Save` of one struct
with a primary key. Read the rows with a separate query instead. On `Create` the
clause is ignored: only the generated key is set.

## Upserts

`clause.OnConflict` is rendered as CUBRID's `ON DUPLICATE KEY UPDATE`.

- CUBRID applies it on a clash with **any** unique key, so only the primary key
  is accepted as a conflict target. Other targets, `OnConstraint` and `Where`
  return an error.
- CUBRID has no `VALUES(column)`, so a batch upsert is only possible when the
  updated columns have the same value in every row. Otherwise upsert the rows
  one at a time.

## Locking reads

Only `FOR UPDATE` and `FOR UPDATE OF <table>` are supported. `FOR SHARE`,
`NOWAIT`, `SKIP LOCKED` and other forms return an error. In a subquery GORM does
not carry that error to the outer query; the clause stays in the SQL, so the
server rejects it. `Row()` panics on a rejected clause (GORM returns no row);
use `Rows()` to receive the error.

Upserts of structs are sent one row per statement, so a batch or an association
save costs one round trip per row. With `SkipDefaultTransaction`, a failing row
leaves the earlier ones written. After an error, `RowsAffected` does not count the
row that failed, but it does count the earlier ones, also when the transaction has
undone them. A row that turns out to be a duplicate keeps a zero primary key.

## Notes

- CUBRID does not support **unsigned** integer types. `uint` fields are mapped
  to signed types of the same width, and plain `uint` always to `BIGINT` (see [known limitations](#known-limitations)).
- Schema introspection (`HasTable`, `HasColumn`, `ColumnTypes`, etc.) reads the
  CUBRID catalog (`db_class`, `db_attribute`, `db_index`) and `SHOW COLUMNS`,
  limited to the current user's tables (or the owner named as `owner.table`).
  CUBRID has no `INFORMATION_SCHEMA`. A failed lookup is logged; the `Has*`
  method still returns `false`.
- `AUTO_INCREMENT` columns use CUBRID's native `AUTO_INCREMENT` attribute.
- `Migrator().RenameIndex` returns an error, because CUBRID cannot rename an index.
  Create the new index and drop the old one.

## Development setup

Use the [development setup guide](docs/DEVELOPMENT_SETUP.md) for the actual language-specific toolchain, clean dependency install, offline tests, **real CUBRID integration readiness** and known setup blockers. The [ADR index](docs/adr/README.md) records proposed release, architecture, TDD and setup decisions. Documentation alone is not a claim that those tests have run or that an unverified runtime/database version is supported.

## Ecosystem

| Package | Description |
|:--------|:------------|
| [cubrid-go](https://github.com/cubrid-lab/cubrid-go) | database/sql driver + GORM dialector |
| [gorm-cubrid](https://github.com/cubrid-lab/gorm-cubrid) | GORM dialect for CUBRID (this package) |

New GORM work happens in the driver repository's dialect; this package gets maintenance only. The two map some types differently, so use one of them for migrations: see [Two dialects](docs/DIALECT_CONTRACT.md#5-two-dialects).

## Roadmap

See [`ROADMAP.md`](ROADMAP.md) for this project's direction and next milestones.


## Disclaimer

This project is part of [CUBRID Lab](https://github.com/cubrid-lab), an independent open-source initiative for CUBRID developer tooling, and is not affiliated with, sponsored by, or endorsed by CUBRID Corporation or the official CUBRID project.

## License

MIT
