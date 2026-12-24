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

```mermaid
flowchart TD
    A[Application] --> B[GORM]
    B --> C[gorm-cubrid Dialector]
    C --> D[cubrid-go database/sql]
    D --> E[CUBRID Server]
```

## Requirements

- Go 1.21+
- CUBRID 10.2+ database server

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
| `bool` | `TINYINT(1)` |
| `int8`, `uint8` | `TINYINT` |
| `int16`, `uint16` | `SMALLINT` |
| `int32`, `uint32` | `INT` |
| `int64`, `uint64` | `BIGINT` |
| `float32` | `FLOAT` |
| `float64` | `DOUBLE` |
| `float` with precision | `NUMERIC(p, s)` |
| `string` (size < 65536) | `VARCHAR(n)` |
| `string` (size ≥ 65536) | `CLOB` |
| `time.Time` | `DATETIME` |
| `[]byte` | `BLOB` |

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

- `AutoMigrate` — create and alter tables automatically
- `CreateTable` / `DropTable`
- `HasTable` / `HasColumn` / `HasIndex`
- `GetTables` / `ColumnTypes`
- Standard GORM CRUD operations
- Associations (HasOne, HasMany, BelongsTo, ManyToMany)
- Transactions
- Hooks
- `TranslateError`: unique and foreign key violations become `gorm.ErrDuplicatedKey` and `gorm.ErrForeignKeyViolated`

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

- Treat `bool` as an integer-backed type (`SMALLINT` semantics; emitted as `TINYINT(1)`), because CUBRID has no native `BOOLEAN` type.
- CUBRID has no native JSON type. Store JSON payloads as `VARCHAR`/`CLOB` and validate in the application layer.
- CUBRID DDL statements auto-commit. Schema changes from `AutoMigrate` cannot be rolled back inside a transaction.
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
leaves the earlier ones written. A row that turns out to be a duplicate keeps a
zero primary key.

## Notes

- CUBRID does not support **unsigned** integer types. `uint` fields are mapped
  to their signed equivalents of the next larger size.
- Schema introspection (`HasTable`, `HasColumn`, `ColumnTypes`, etc.) reads the
  CUBRID catalog (`db_class`, `db_attribute`, `db_index`) and `SHOW COLUMNS`,
  limited to the current user's tables (or the owner named as `owner.table`),
  and requires CUBRID 11.2+. A failed lookup is logged; the `Has*`
  method still returns `false`.
- `AUTO_INCREMENT` columns use CUBRID's native `AUTO_INCREMENT` attribute.

## Development setup

Use the [development setup guide](docs/DEVELOPMENT_SETUP.md) for the actual language-specific toolchain, clean dependency install, offline tests, **real CUBRID integration readiness** and known setup blockers. The [ADR index](docs/adr/README.md) records proposed release, architecture, TDD and setup decisions. Documentation alone is not a claim that those tests have run or that an unverified runtime/database version is supported.

## Ecosystem

| Package | Description |
|:--------|:------------|
| [cubrid-go](https://github.com/cubrid-lab/cubrid-go) | database/sql driver + GORM dialector |
| [gorm-cubrid](https://github.com/cubrid-lab/gorm-cubrid) | GORM dialect for CUBRID (this package) |

## Roadmap

See [`ROADMAP.md`](ROADMAP.md) for this project's direction and next milestones.


## Disclaimer

This project is part of [CUBRID Lab](https://github.com/cubrid-lab), an independent open-source initiative for CUBRID developer tooling, and is not affiliated with, sponsored by, or endorsed by CUBRID Corporation or the official CUBRID project.

## License

MIT
