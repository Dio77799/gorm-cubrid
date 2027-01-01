# Troubleshooting

Common issues and solutions for the GORM CUBRID dialect.

## Diagnostic Flow

```mermaid
flowchart TD
    Start[Error Encountered] --> Q1{Connection error?}
    Q1 -->|Yes| DSN[Check DSN Format]
    Q1 -->|No| Q2{Type error?}
    Q2 -->|Yes| TypeMap[Check Type Mapping]
    Q2 -->|No| Q3{Migration error?}
    Q3 -->|Yes| DDL[Check DDL Limitations]
    Q3 -->|No| Q4{Query error?}
    Q4 -->|Yes| SQL[Check SQL Compatibility]
    Q4 -->|No| General[Check General Issues]

    DSN --> Fix1[Verify cubrid:// URL scheme]
    TypeMap --> Fix2[Review DataTypeOf mapping]
    DDL --> Fix3[Check transaction and type limits]
    SQL --> Fix4[Review CUBRID SQL differences]
```

## Connection Issues

### Error: `failed to open database connection`

**Cause**: Invalid DSN format or unreachable database server.

**Solution**:
1. Verify the DSN uses `cubrid://` URL scheme (not `cci:CUBRID:`):
   ```go
   // ✅ Correct
   cubrid.Open("cubrid://dba@localhost:33000/demodb")

   // ❌ Wrong — old format, no longer supported
   cubrid.Open("cci:CUBRID:localhost:33000:demodb:::")
   ```
2. Ensure the CUBRID database is running and accessible on the specified host/port.
3. Check firewall rules for port `33000` (default CUBRID broker port).

### Error: `failed to ping database`

**Cause**: Connection opened successfully but the database didn't respond to ping.

**Solution**:
- Check if the CUBRID broker is running (`cubrid broker status`).
- If using Docker, wait for the container to be fully initialized:
  ```bash
  docker compose up -d
  sleep 10  # CUBRID needs time to initialize
  ```
- For test/lazy connections, use `SkipPing: true`:
  ```go
  cubrid.New(cubrid.Config{DSN: dsn, SkipPing: true})
  ```

### Error: `driver "cubrid" not registered`

**Cause**: Missing cubrid-go driver import.

**Solution**: Add a blank import for the driver:
```go
import _ "github.com/cubrid-lab/cubrid-go"
```

### Migrating the driver import

cubrid-go v0.3.0 is the first release published as `github.com/cubrid-lab/cubrid-go`. v0.2.1 and earlier declare the module path `github.com/cubrid-labs/cubrid-go` and can only be required under it. To move to the new path:

```sh
go get github.com/cubrid-lab/cubrid-go@latest
find . -name '*.go' -exec grep -l 'github.com/cubrid-labs/cubrid-go' {} + \
  | while IFS= read -r f; do sed -i 's#github.com/cubrid-labs/cubrid-go#github.com/cubrid-lab/cubrid-go#g' "$f"; done
go mod tidy
[ -d vendor ] && go mod vendor
```

On macOS use `sed -i ''`. Run the commands in each Go module separately: the `find` also rewrites files of nested modules (directories with their own `go.mod`), so migrate those by running the steps in their own directory and skip them in the parent.

- Requesting v0.3.0 or later through the old path fails with a "module declares its path as: github.com/cubrid-lab/cubrid-go" error. Projects that stay on the old path must pin `github.com/cubrid-labs/cubrid-go@v0.2.1`; an unversioned `go get` of the old path now resolves to v0.3.0 and fails.
- Both driver versions register the `cubrid` SQL driver name, so linking both panics at startup. If a dependency still imports the old path, upgrade it first, then check that the old driver is gone: `go mod why -m github.com/cubrid-labs/cubrid-go` should report that no package needs it, and `go list -deps ./... | grep cubrid-labs/cubrid-go` should print nothing.

## Type Mapping Issues

### `AutoMigrate` fails with a syntax error on a `bool` field

**Cause**: Versions without the fix of [#75](https://github.com/cubrid-lab/gorm-cubrid/issues/75), such as v0.1.0, send `TINYINT(1)`, and CUBRID rejects the `(1)` with error -493. The dialect now sends `SMALLINT`.

**Solution**: Upgrade, or name the column type. Values are stored as `0` (false) and `1` (true).
```go
type Feature struct {
    Enabled bool `gorm:"type:smallint"`
}
```

### `[]byte` or a large string reads back as unreadable bytes

**Cause**: `BLOB` and `CLOB` columns return a LOB locator, the reference to the stored content, instead of the content ([cubrid-go#115](https://github.com/cubrid-lab/cubrid-go/issues/115)).

**Solution**: Use a type that is not a LOB:
```go
type Document struct {
    Thumbnail []byte `gorm:"type:bit varying(8000)"`   // up to 1000 bytes
    Body      string `gorm:"type:varchar(1000000)"`
}
```

### Large strings truncated

**Cause**: Default `VARCHAR` size is 256 characters.

**Solution**: Set a larger default or use field tags:
```go
// Option 1: Increase default size globally
cubrid.New(cubrid.Config{DSN: dsn, DefaultStringSize: 4096})

// Option 2: Use field tags
type Article struct {
    Content string `gorm:"type:varchar(1000000)"` // Very large text; not CLOB, see above
    Summary string `gorm:"type:varchar(2000)"`    // Explicit size
}
```

### No unsigned integers

CUBRID does not support `UNSIGNED` integer types. A `uint` field in a Go model gets the next larger signed type: `SMALLINT` for `uint8`, `INT` for `uint16` and `BIGINT` for `uint32`. There is none above `BIGINT`, so a `uint` or `uint64` above `math.MaxInt64` is refused by Go's `database/sql`.

## Migration Issues

### A failed migration leaves some changes behind

**Cause**: `AutoMigrate` sends several statements. Outside a transaction, and with the default `autocommit=true`, each one commits by itself.

**Solution**: Run it in a transaction. CUBRID does not commit DDL implicitly, so a rollback undoes the schema changes and the rows written earlier in the same transaction:
```go
err := db.Transaction(func(tx *gorm.DB) error {
    return tx.AutoMigrate(&User{}, &Order{})
})
```

Live tests cover the rollback of `CREATE TABLE`, an added column, `DROP INDEX` and `DROP TABLE`. Other DDL is not covered. Test a migration with `ALTER TABLE` on a copy of your data first.

### `AutoMigrate` fails on a `uint16` or `uint32` foreign key after an upgrade

**Cause**: Earlier versions created `uint16` columns as `SMALLINT` and `uint32` columns as `INT`. `AutoMigrate` now widens such columns to `INT` and `BIGINT`, but GORM never changes the type of a primary key, and CUBRID refuses to change a column that belongs to a foreign key.

**Solution**: Keep the old type by naming it on the primary key. The foreign key takes its type from there, so `AutoMigrate` leaves both columns alone:
```go
type Owner struct {
    ID uint32 `gorm:"type:int;primaryKey"`
}

type Item struct {
    ID      uint32 `gorm:"type:int;primaryKey"`
    OwnerID uint32 // INT, like Owner.ID
    Owner   Owner
}
```

`type:int` is a GORM type whose column depends on the size of the Go field: `SMALLINT` for `uint16` and `INT` for `uint32`, as before.

If both tables are new, no tag is needed. A new table that refers to a `uint16` or `uint32` key from an earlier version needs the tag on that key, not on its own. Without it, the new foreign key column is wider than the key, and CUBRID refuses to create the table with error -921.

### `AutoMigrate` creates indexes after table

This is by design. CUBRID requires indexes to be created in separate statements after `CREATE TABLE`, matching the dialect's `CreateIndexAfterCreateTable: true` setting.

### `cannot rename index`

**Cause**: CUBRID does not support renaming an index, so `Migrator().RenameIndex` returns an error and sends nothing.

**Solution**: Create the index under the new name with `CreateIndex`, then drop the old one with `DropIndex`.

## Query Issues

### No `RETURNING` clause

CUBRID does not support `INSERT ... RETURNING` or `UPDATE ... RETURNING`. `Create` reads a generated key from the driver's `LastInsertId`.

`clause.Returning` on an update or a delete returns an error and changes nothing. Read the rows with a separate query, before a delete or after an update, in the same transaction if other sessions write to them. On `Create` the clause is ignored: only the generated key is set.

### Identifier quoting

CUBRID uses backtick (`` ` ``) quoting for identifiers, similar to MySQL. The dialect handles this automatically. If you use raw SQL, quote identifiers manually:
```go
db.Raw("SELECT `name`, `age` FROM `users` WHERE `id` = ?", 1)
```

### Placeholder style

CUBRID uses `?` positional placeholders (MySQL-style), not `$1` (PostgreSQL-style). The dialect handles this automatically for all GORM operations.

## Docker Issues

### Container takes long to start

CUBRID needs 10-15 seconds to fully initialize. Use health checks:
```yaml
services:
  cubrid:
    image: cubrid/cubrid:11.4
    ports:
      - "33000:33000"
    healthcheck:
      test: ["CMD", "bash", "-c", "echo > /dev/tcp/127.0.0.1/33000"]
      interval: 10s
      timeout: 5s
      retries: 12
```

## Getting Help

1. Check the [README](../README.md) for basic usage
2. Review [API Reference](API_REFERENCE.md) for all available options
3. Open an issue on [GitHub](https://github.com/cubrid-lab/gorm-cubrid/issues)
