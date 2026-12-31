# Dialect contract: queries, writes, migrations, ownership and verification

**Status:** Accepted on 2026-12-29 by the maintainer (@yeongseon) in [#109](https://github.com/cubrid-lab/gorm-cubrid/pull/109), together with the decision in section 5 that this repository gets maintenance only. The page describes this module's behavior for the 0.x line and changes no code. Parent: [#44](https://github.com/cubrid-lab/gorm-cubrid/issues/44). It covers [#50](https://github.com/cubrid-lab/gorm-cubrid/issues/50) (query clauses), [#51](https://github.com/cubrid-lab/gorm-cubrid/issues/51) (writes and transactions), [#52](https://github.com/cubrid-lab/gorm-cubrid/issues/52) (schema lookup and migration), [#53](https://github.com/cubrid-lab/gorm-cubrid/issues/53) (the two dialects) and [#54](https://github.com/cubrid-lab/gorm-cubrid/issues/54) (verification).

The behavior in the tables was observed on CUBRID 11.4.7 with GORM v1.31.2, cubrid-go v0.3.0 and this repository at `c9eb7d2`, connected as the table owner. Nothing here was run on another server version, except the catalog columns that section 4 names for 10.2, 11.0 and 11.2.

- **Live** names a test in `integration/` that checks the case on a server. CI runs those tests on CUBRID 11.4. Tests marked (#108) came with [#108](https://github.com/cubrid-lab/gorm-cubrid/pull/108).
- **Offline** names a test that checks only the generated SQL or uses a fake driver.
- **Observed** means it was run by hand for this page and has no test yet.

One rule applies to every section: a clause or option that CUBRID cannot run is an error. The dialect does not drop it and does not replace it with something close. Section 7 lists where the code does not follow this rule yet.

## 1. Layers

| Concern | Owner |
|:--------|:------|
| Models, associations, hooks, clause building, statement order | GORM |
| Quoting, type names, clause text for CUBRID, catalog queries, error translation | this module |
| Pool, `*sql.Tx`, one connection for each transaction | `database/sql` |
| Requests, value encoding, lost connections, `LastInsertId`, isolation levels | `cubrid-go` |

The dialect holds no connection state. It uses only these public GORM extension points, so it needs no GORM fork:

| Extension point | Used for |
|:----------------|:---------|
| `gorm.Dialector` | types, quoting, `?` placeholders, `DEFAULT` |
| `ClauseBuilders` | `LIMIT`, `ON CONFLICT`, `FOR`. A builder that the application sets in `gorm.Config` wins |
| `callbacks.Config` | which clauses an `UPDATE` or `DELETE` may contain |
| `Callback().Create().Replace("gorm:create", ...)` | one statement for each row of an upsert |
| `Callback().Delete().Before("gorm:delete_before_associations")` ([#107](https://github.com/cubrid-lab/gorm-cubrid/pull/107)) | refuses a delete with a limit or an offset that cannot be honored, before its associations are deleted |
| `Callback().Update()` and `Callback().Delete()`, `Before` the hooks and before the associations | refuses `clause.Returning` before anything is written |
| `gorm.SavePointerDialectorInterface`, `gorm.ErrorTranslator` | savepoints; `ErrDuplicatedKey`, `ErrForeignKeyViolated` |
| `migrator.Migrator` | embedded; overridden where the catalog or the DDL differs |

Three of them depend on GORM internals: the callback names (`gorm:create`, `gorm:before_delete`, `gorm:delete_before_associations`, `gorm:before_update` and `gorm:save_before_associations`), and the clause names in `callbacks.Config`. A GORM upgrade must run the live suite before it is merged.

## 2. Query clauses

| GORM call | SQL and result on CUBRID | Evidence |
|:----------|:-------------------------|:---------|
| `Where` with struct, map, `IN`, `Or`, `Not`, `LIKE`, `BETWEEN` | values are bound with `?` | live: `TestQueryClausesSelectTheRightRows` (#108), `TestLikeSkipsNull` |
| `IN` with an empty slice | `IN (NULL)`, no rows | live: same test |
| `Joins("Relation")`, `InnerJoins`, `Joins("LEFT JOIN ...", args)` | rows and nested fields are filled | live: `TestAssociationsOfSeveralOwners`, `TestAssociationsRoundTrip` |
| `Group`, `Having`, `Distinct`, `Count` | as in GORM | live for `Group` and `Having`: same test; the rest observed |
| `Limit`, `Offset` | `LIMIT n OFFSET m`; `Limit(0)` returns no rows | live: same test; offline: `TestLimitOffsetSQL` |
| `Offset` without `Limit` | `LIMIT 9223372036854775807-m OFFSET m`, because a bare `OFFSET` is a syntax error | live: same test; offline: `TestLimitOffsetSQL` |
| `Clauses(clause.Locking{Strength: "UPDATE"})`, also with `OF table` | `FOR UPDATE`, `FOR UPDATE OF t` | offline: `TestLockingClause` |
| `FOR SHARE`, `NOWAIT`, `SKIP LOCKED` | an error; nothing is sent | live: `TestUnsupportedLockReturnsNoRows` (#108); offline: `TestLockingClause` |
| Such a lock inside a subquery | stays in the SQL, so the server refuses the outer query | offline: `TestRejectedSubqueryLockIsNotDropped` |
| Subquery in `FROM` or `WHERE`, `EXISTS` | works | live: `TestQueryClausesSelectTheRightRows` |
| `Rows`, `ScanRows`, `FindInBatches`, `FirstOrCreate` | works | live for `FindInBatches`: `TestFindInBatchesReadsEveryRowOnce`; the rest observed |
| `Raw` with `WITH` or `UNION` | sent as written | live: `TestRawWithAndUnion` |
| Names | quoted with backticks, so a reserved word such as `on` can be a column name; `owner.table` is quoted in two parts | offline: `TestQuoteTo`; the reserved word observed |

GORM has no builder for common table expressions, window functions or set operations. `Raw` is the supported way to use them.

The first test cases for this section, and the live tests that check them:

| Case | Expected | Test |
|:-----|:---------|:-----|
| `Where("name LIKE ?", "a%")` with a row that is `NULL` | the matching rows only, no error | `TestLikeSkipsNull` |
| `Joins("Dept")` for a row without a department | the row is returned and the relation is `nil` | `TestAssociationsOfSeveralOwners` |
| `FindInBatches` with a batch size of 2 on 5 rows | three calls with 2, 2 and 1 rows, no row twice | `TestFindInBatchesReadsEveryRowOnce` |
| `Raw` with `WITH` and a bound value | the rows of the inner query that match the value | `TestRawWithAndUnion` |

## 3. Writes and transactions

### Results that the caller sees

| Operation | Result | Evidence |
|:----------|:-------|:---------|
| `Create` of one row | the ID that the server generated | live: `TestCreateReadUpdateDelete` |
| `Create` of a slice | one `INSERT` with several rows; every element gets the ID that is in the table | live: `TestQueryClausesSelectTheRightRows` (#108) |
| `CreateInBatches` | as above for each batch | observed |
| A failing row in a multi-row `INSERT` | no row of that statement is stored, also with `SkipDefaultTransaction` | live: `TestFailedBatchCreateStoresNothing` (#108) |
| A zero value in a field with a `default` tag | `DEFAULT` is sent and the default is stored. Use a pointer to store zero | observed |
| Explicit ID in an `AUTO_INCREMENT` column | stored, but the counter does **not** move. After an insert with ID 1000 the next generated ID was 13, so the counter can later meet that row and fail with a duplicate key | observed |
| `Update` | `RowsAffected` counts matched rows, also when the value did not change | observed |
| `Update` or `Delete` without a condition | `gorm.ErrMissingWhereClause`; nothing is sent | observed |
| `Update` or `Delete` with `Limit` | only that many rows change. `Order` with `Limit` on a `DELETE` is an error, because CUBRID has no `DELETE ... ORDER BY`. So are `Offset` on either, and `Limit` on a delete that also selects associations | [#107](https://github.com/cubrid-lab/gorm-cubrid/pull/107); on `c9eb7d2` the limit is dropped and every matching row changes |
| Upsert | `ON DUPLICATE KEY UPDATE`, one statement for each row; unsupported forms are errors | live: `TestUpsert`; offline: `TestOnConflictUnsupportedForms` |
| `clause.Returning` on `Update` and `Delete` | an error, because CUBRID has no `RETURNING`; nothing is sent. On `Create` the clause is still ignored, see section 7 | live: `TestReturningOnUpdateAndDeleteChangesNothing`; offline: `TestReturningOnUpdateAndDeleteIsRefused` |
| `NULL` and an empty string | stay different | live: `TestMigratorOperationsChangeTheCatalog` (#108) |
| Text that is too long for the column | server error -494, nothing stored | observed |
| `time.Time` | stored in UTC, cut to milliseconds | observed; rule of the driver |

### Errors

| Condition | Error | Evidence |
|:----------|:------|:---------|
| Unique key violated, `TranslateError: true` | `gorm.ErrDuplicatedKey` | live: `TestUniqueViolationIsDuplicatedKey` |
| Foreign key violated, `TranslateError: true` | `gorm.ErrForeignKeyViolated` | live: `TestForeignKeyViolationIsForeignKeyViolated` |
| Any other server error | the driver's error with the server code | offline: `TestTranslate` |
| Reply lost after the request was sent | the driver's "execution outcome unknown" error. The dialect passes it on and never sends the statement again | driver tests; missing here |
| Row not found with `First`, `Take`, `Last` | `gorm.ErrRecordNotFound` | live: `TestCreateReadUpdateDelete` |

### Transactions

| Case | Result | Evidence |
|:-----|:-------|:---------|
| `db.Transaction` returns `nil` or an error | committed or rolled back | live: `TestTransactionCommitAndRollback` |
| Nested `db.Transaction` | `SAVEPOINT` and `ROLLBACK TO SAVEPOINT`; the outer work stays | live: `TestNestedTransactionRollsBackToSavepoint` |
| A statement fails inside a transaction and the application continues | the earlier work can still be committed | live: `TestErrorInTheMiddleOfATransaction` |
| The context is canceled inside a transaction | `context.Canceled`; nothing is committed | observed |
| Isolation level or `ReadOnly` in `sql.TxOptions` | decided by the driver. cubrid-go v0.3.0 refuses every level but the default | observed |
| `COMMIT` fails or its reply is lost | the driver's error, never success. The application must check the data before it repeats the transaction | driver tests; missing here |

Each GORM write runs in its own transaction unless `SkipDefaultTransaction` is set. Goroutines can share a `*gorm.DB`, but not the `tx` handle of one transaction.

## 4. Schema lookup and migration

### Lookup

CUBRID has no `information_schema`.

| Method | Source | Limits |
|:-------|:-------|:-------|
| `GetTables` | `db_class` | tables of the current user; no views, no system classes |
| `HasTable`, `HasColumn` | `db_class`, `db_attribute` | current user, or the owner in `owner.table`. A view is not a table |
| `HasIndex`, `HasConstraint` | `db_index` | unique keys and foreign keys appear as an index with the same name |
| `ColumnTypes` | `SHOW COLUMNS` | type, length, precision, nullable, default, key |
| `GetIndexes`, `TableType` | none | `not support` error from GORM |

The owner condition needs `db_attribute.owner_name` and `db_index.owner_name`, which CUBRID 11.2 and later have. On 10.2 and 11.0 only `db_class` has that column, so `GetTables` and `HasTable` work, but `HasColumn`, `HasIndex` and `HasConstraint` fail. Those versions are not supported by the lookup.

A lookup that fails is logged, and `Has*` returns `false` because its signature has no error. `AutoMigrate` then tries to create an object that may exist; the server refuses a duplicate, so no data is lost. Evidence: `TestCatalogLookupFailureIsReported` and `TestCatalogLookupsUseCubridCatalogAndOwner`, both offline.

### Operations

"Risk" is the risk to stored data.

| Operation | DDL | Risk | Failure and evidence |
|:----------|:----|:-----|:---------------------|
| `AutoMigrate`: new table | `CREATE TABLE`, then `CREATE INDEX` | none | live: `TestAutoMigrateCreatesColumns` |
| `AutoMigrate`: unchanged model | no DDL (exceptions in section 7) | none | live: `TestAutoMigrateTwiceSendsNoDDL` |
| `AutoMigrate`, `AddColumn`, `CreateIndex`: something new | `ADD`, `CREATE INDEX`, `ADD CONSTRAINT` | none | a unique index or key on repeated values is refused with -670. An object that exists is refused with -245 or -272. Live: `TestMigratorOperationsChangeTheCatalog`, `TestRefusedChangeKeepsColumnAndRows` (both #108), `TestConstraintsAreAddedAndDropped` |
| `AutoMigrate`, `AlterColumn`: longer `VARCHAR`, new default | `MODIFY COLUMN` | none seen | live for the length: `TestMigratorOperationsChangeTheCatalog` (#108) |
| `AutoMigrate`: `uint16` or `uint32` column created with the earlier, narrower type | `MODIFY COLUMN` | none seen | rows unchanged. Primary keys keep their type. Refused while the column belongs to a foreign key; `type:int` on the referenced primary key avoids the change. Live: `TestAutoMigrateWidensUnsignedColumns`, `TestUnsignedForeignKeys` |
| `AutoMigrate`, `AlterColumn`: shorter `VARCHAR` than a stored value | `MODIFY COLUMN` | none seen | refused with -1058, column and rows unchanged. Live: `TestRefusedChangeKeepsColumnAndRows` (#108) |
| `AlterColumn`: `NOT NULL` | `MODIFY COLUMN` | none seen | refused with -1063 while a row is `NULL`. Live: same test |
| `AutoMigrate`: only `not null` was added to the model | nothing | the column still accepts `NULL` | GORM's design. Call `AlterColumn` |
| A column is removed from the model | nothing | none | the column stays, by GORM's design |
| `DropColumn`, `DropTable`, `DropConstraint`, `DropIndex` | `DROP ...` | **destroys data or a guarantee**. Only on an explicit call | live for column and index: `TestMigratorOperationsChangeTheCatalog` (#108); for foreign key and unique constraint: `TestConstraintsAreAddedAndDropped` |
| `DropTable(&Parent{}, &Child{})` | GORM drops the last argument first | as above | in the wrong order the foreign key refuses the parent with -923. There is no transaction, so tables dropped before that stay dropped |
| `RenameTable`, `RenameColumn` | `RENAME TABLE`, `ALTER TABLE ... RENAME COLUMN` | none for data; existing queries break | live: `TestMigratorOperationsChangeTheCatalog` (#108) |
| `RenameIndex` | none | none | always an error, and nothing is sent: no form of an index rename that was tried on 11.4.7 is accepted. Create the new index and drop the old one. Live: `TestRefusedRenameIndexKeepsTheIndex` |
| `CreateView`, `DropView` | `CREATE [OR REPLACE] VIEW`, `DROP VIEW` | none | live: `TestViewsAreCreatedReplacedAndDropped` |
| `check` tag | accepted by the server, but **not stored and not enforced** | a false guarantee | no error, see section 7 |

### Transactions and partial failure

Schema changes belong to the transaction on 11.4.7. A rollback undid `CREATE TABLE` ([#104](https://github.com/cubrid-lab/gorm-cubrid/pull/104)), `ALTER TABLE`, `DROP INDEX` and `DROP TABLE` (`TestSchemaChangesRollBack`, #108).

`AutoMigrate` does not open a transaction by itself. When one of its statements fails, the earlier ones stay (`TestFailedAutoMigrateAloneAndInTransaction`, #108).

The recommended way to migrate:

1. Back up, or run the migration on a copy first.
2. Run it with a user that owns the tables.
3. Wrap it, so that a failure undoes all of it: `db.Transaction(func(tx *gorm.DB) error { return tx.AutoMigrate(&User{}) })`. Other sessions that read a changed table wait until the transaction ends.
4. Run `AutoMigrate` a second time with SQL logging. DDL in the second run points to a difference that the migrator cannot resolve.
5. After a failure outside a transaction, compare `ColumnTypes` with the model, correct the cause and run it again. Statements that already succeeded are skipped.

The dialect adds no confirmation flag for destructive calls. `AutoMigrate` never drops a table or a column. It drops one thing: the unique constraint of a column whose `unique` tag was removed, and only if that constraint exists (`TestMigrateColumnUniqueKeepsUniqueIndex`).

## 5. Two dialects

GORM can reach CUBRID through two modules.

**Decision (maintainer, 2026-12-29).** New GORM work happens in the driver repository, in the module `github.com/cubrid-lab/cubrid-go/dialector`. This repository gets maintenance only:

- **Here:** bug fixes, and updates that keep the module working with new GORM, Go, cubrid-go and CUBRID versions.
- **There:** new features. The behavior that only this module has (see the table) still has to be moved there, each part with its own tests.

This confirms what the driver repository decided on 2026-12-10 ([cubrid-go #151](https://github.com/cubrid-lab/cubrid-go/pull/151)): GORM stays there. Nobody has to change now. This module is not deprecated or archived; that would need its own decision, after the consumer cases of section 6 pass for both modules, and a notice in a release first.

| | `github.com/cubrid-lab/gorm-cubrid` | `github.com/cubrid-lab/cubrid-go/dialector` |
|:--|:--|:--|
| Owner of code, issues and releases | this repository | the driver repository |
| Release state | only `v0.1.0`, under the old path `cubrid-labs`. `go get` without a version fails with a module path error; `@main` works | part of cubrid-go up to v0.3.0; a separate module on `main`, no tag yet |
| Exported API | `Open`, `New(Config)`, `Dialector` (value), `Migrator`, `DefaultStringSize` | `Open`, `OpenDB`, `Dialector` (pointer), `Migrator` |
| Driver import | the application imports the driver | the package imports it |
| `gorm:"type:..."` tags, `clause.OnConflict`, `Limit` on writes, `Offset` without `Limit`, unsupported locks, savepoints, error translation | handled, see above | not all of them; the open ones are in [cubrid-go #191](https://github.com/cubrid-lab/cubrid-go/issues/191) |
| `bool` | `SMALLINT` | `SMALLINT` |
| Unsigned integers | the next larger signed type; `uint` and `uint64` stay `BIGINT` | the same |
| Long strings | `CLOB` from size 65536 | `VARCHAR(n)`, `STRING` from 1073741823 |

One program can import both. A program that opened both on the same table created and read rows through each.

They do not agree on types, so changing the import can change the schema:

- A `bool` column that `dialector` created as `SMALLINT` is left alone by this module's `AutoMigrate`.
- A string of size 100000 that `dialector` created as `VARCHAR` makes this module's `AutoMigrate` fail with -1046, because CUBRID cannot change it to `CLOB`. The column is unchanged. Set the type in the model, for example `gorm:"type:varchar(100000)"`, to keep it.

Rules:

1. Each repository owns its dialect and its version numbers. Neither release waits for the other, and no version number has to match.
2. An application uses one of them for migrations.
3. A bug found here that also exists there is reported there with its own reproduction.

How to change to `cubrid-go/dialector`:

```go
// before
import (
	_ "github.com/cubrid-lab/cubrid-go"
	cubrid "github.com/cubrid-lab/gorm-cubrid"
)

// after
import cubrid "github.com/cubrid-lab/cubrid-go/dialector"
```

`cubrid.Open(dsn)` is the same in both. Replace `cubrid.New(cubrid.Config{Conn: db})` with `cubrid.OpenDB(db)`. Read [cubrid-go #191](https://github.com/cubrid-lab/cubrid-go/issues/191) first, and do not change yet if the application uses something that is still open there. A `type:` tag that the other dialect ignores, for example, gives new tables another schema without an error. Run `AutoMigrate` on a copy of the schema with SQL logging and read the DDL before using it on real data. To go back, restore the import. The data needs no change unless `AutoMigrate` altered a column in between.

## 6. Verification

A test counts as evidence for a version only if it ran SQL on that version and asserted a result. CI already fails when the integration job runs no test or skips one. Actual test work belongs to [#43](https://github.com/cubrid-lab/gorm-cubrid/issues/43).

**Environment to record with every result:** commit, `go version`, GORM and cubrid-go versions, `SELECT version()` and the image digest.

"Blocks" means a release candidate cannot ship while the case fails or did not run.

| Area | Case and expected result | State | Release |
|:-----|:-------------------------|:------|:--------|
| Run guard | at least one live test ran, none skipped | in CI | blocks |
| CRUD | generated ID, `RowsAffected`, read back, not found | live | blocks |
| Batch insert | every ID in the slice equals the ID in the table; one bad row stores none | live in #108 | blocks |
| Update and delete | only the rows that match, with and without `Limit` | live in #107 | blocks |
| Query clauses | the rows of section 2 with fixed data | live, except the rows of section 2 that name no live test | blocks for wrong rows, warns for a clear error |
| Associations | belongs to, has many, many to many, with `Preload` and `Joins` | live | blocks |
| Unsupported clauses | an error, and the table is unchanged | locks live in #108, upsert and `RETURNING` live, the rest offline | blocks |
| Types | each documented column type, `NULL`, smallest and largest value | live, except `BLOB` and `CLOB` ([cubrid-go #115](https://github.com/cubrid-lab/cubrid-go/issues/115)) | blocks for wrong values |
| Transactions | rollback, commit, nested rollback, error in the middle | live | blocks |
| `COMMIT` reply lost, connection lost | an error, never success, no second send | covered in the driver | blocks in the driver |
| Migration operations | each row of section 4: the catalog before and after, and the rows still there | live, except the rows of section 4 that name no live test | blocks |
| Failed migration | outside a transaction the earlier steps stay; inside, nothing stays | live in #108 | blocks |
| Second `AutoMigrate` | no DDL | live for one model | blocks |
| Concurrent use | several goroutines on one `*gorm.DB`, each with its own transaction | missing | warns |
| Outside consumer | an empty module runs `go get` for the candidate, compiles, migrates and runs one query | in the release preflight | blocks |
| Both dialects in one program | compiles; each reads what the other wrote | missing | warns |
| Oldest Go in `go.mod` | build and offline tests | in CI | blocks |
| Other server versions | the live suite on 11.2 and 11.3 | 11.2 in the release preflight; 11.3 missing | 11.2 blocks, 11.3 warns; the README names only versions that passed |

A SQL string that looks right, a healthy container or a dry run is not evidence for a "blocks" row. A change that touches only documentation does not need these cases.

For a new case, write the test against the current code first and keep the failing output in the pull request. Read the result with a second handle or from the catalog, not from the struct that was just written.

### Fixtures for migration tests

1. Create the first version of the table with SQL, not with `AutoMigrate`, and insert rows with `NULL`, an empty string and the longest value.
2. Save the output of `SHOW COLUMNS` and the rows of `db_index`.
3. Run the operation with the second version of the model.
4. Compare the catalog and every row with the expected state, and run the operation again.

## 7. Open work that this page names

| Gap | Where |
|:----|:------|
| `clause.Returning` is ignored on `Create`. The generated ID is set, but no other column is read back | needs an issue: refuse it, or keep it for programs that only need the ID |
| A `check` tag looks like a constraint but has no effect, and every `AutoMigrate` sends it again | needs an issue: refuse it, or skip it with a warning |
| A decimal default such as `default:1.5` on `NUMERIC(10,2)` is read back as `1.50`, so every `AutoMigrate` sends `MODIFY COLUMN` | needs an issue |
| A `comment` tag is ignored | needs an issue |
| `go get github.com/cubrid-lab/gorm-cubrid` fails until a version with the new module path is tagged | [#67](https://github.com/cubrid-lab/gorm-cubrid/pull/67) prepares that release |
| Reading `BLOB` and `CLOB` columns | [cubrid-go #115](https://github.com/cubrid-lab/cubrid-go/issues/115) |
