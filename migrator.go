package cubrid

import (
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/migrator"
	"gorm.io/gorm/schema"
)

// Migrator implements gorm.Migrator for CUBRID databases.
// It embeds migrator.Migrator (GORM's common base implementation) and overrides
// methods that require CUBRID-specific SQL.
//
// CUBRID has no information_schema. Introspection reads the catalog views
// db_class, db_attribute and db_index, limited to one owner (CUBRID 11.2+ lists
// the classes of every user the caller may read), and SHOW COLUMNS.
type Migrator struct {
	migrator.Migrator
}

// CurrentDatabase returns the name of the currently selected database.
func (m Migrator) CurrentDatabase() string {
	var name string
	//nolint:errcheck // CurrentDatabase is a GORM interface method that returns string only;
	// the error is safely ignored — empty string is acceptable fallback.
	_ = m.lookup(&name, "SELECT database()") // #nosec G104
	return name
}

// GetTables returns the current user's tables.
func (m Migrator) GetTables() (tableList []string, err error) {
	err = m.DB.Raw(
		"SELECT class_name FROM db_class " +
			"WHERE class_type = 'CLASS' AND is_system_class = 'NO' AND owner_name = CURRENT_USER " +
			"ORDER BY class_name",
	).Scan(&tableList).Error
	return
}

// HasTable reports whether the table for value exists in the database.
// value may be a struct, pointer to struct, or table name string.
func (m Migrator) HasTable(value interface{}) bool {
	var found bool
	m.report(m.RunWithValue(value, func(stmt *gorm.Statement) (err error) {
		found, err = m.exists(stmt, qualifiedTable(stmt),
			"SELECT count(*) FROM db_class WHERE class_name = ? AND class_type = 'CLASS'")
		return err
	}))
	return found
}

// HasColumn reports whether the column field exists in the table for value.
// field may be the Go struct field name or the DB column name.
func (m Migrator) HasColumn(value interface{}, field string) bool {
	var found bool
	m.report(m.RunWithValue(value, func(stmt *gorm.Statement) (err error) {
		columnName := field
		if stmt.Schema != nil {
			if f := stmt.Schema.LookUpField(field); f != nil {
				columnName = f.DBName
			}
		}
		found, err = m.exists(stmt, qualifiedTable(stmt),
			"SELECT count(*) FROM db_attribute WHERE class_name = ? AND attr_name = ? AND attr_type = 'INSTANCE'",
			strings.ToLower(columnName))
		return err
	}))
	return found
}

// HasIndex reports whether an index with the given name exists on the table for value.
func (m Migrator) HasIndex(value interface{}, name string) bool {
	var found bool
	m.report(m.RunWithValue(value, func(stmt *gorm.Statement) (err error) {
		if stmt.Schema != nil {
			if idx := stmt.Schema.LookIndex(name); idx != nil {
				name = idx.Name
			}
		}
		found, err = m.exists(stmt, qualifiedTable(stmt),
			"SELECT count(*) FROM db_index WHERE class_name = ? AND index_name = ?",
			strings.ToLower(name))
		return err
	}))
	return found
}

// HasConstraint reports whether a foreign key or unique constraint exists.
// CUBRID backs both with an index of the constraint's name. CHECK constraints
// are not stored by CUBRID and are never found.
func (m Migrator) HasConstraint(value interface{}, name string) bool {
	var found bool
	m.report(m.RunWithValue(value, func(stmt *gorm.Statement) (err error) {
		constraint, table := m.GuessConstraintInterfaceAndTable(stmt, name)
		if constraint != nil {
			name = constraint.GetName()
		}
		if table == "" || table == stmt.Table {
			table = qualifiedTable(stmt)
		}
		found, err = m.exists(stmt, table,
			"SELECT count(*) FROM db_index WHERE class_name = ? AND index_name = ?",
			strings.ToLower(name))
		return err
	}))
	return found
}

// MigrateColumnUnique adds or drops the unique constraint of a column tagged
// `unique`. SHOW COLUMNS also reports a column as unique when only a unique
// index covers it, so a constraint is dropped only if it actually exists.
func (m Migrator) MigrateColumnUnique(value interface{}, field *schema.Field, columnType gorm.ColumnType) error {
	unique, ok := columnType.Unique()
	if !ok || field.PrimaryKey || unique == field.Unique {
		return nil
	}
	return m.RunWithValue(value, func(stmt *gorm.Statement) error {
		name := m.DB.NamingStrategy.UniqueName(stmt.Table, field.DBName)
		exists := m.DB.Migrator().HasConstraint(value, name)
		switch {
		case unique && exists:
			return m.DB.Migrator().DropConstraint(value, name)
		case !unique && !exists:
			return m.DB.Migrator().CreateConstraint(value, name)
		}
		return nil
	})
}

// GetTypeAliases lists the type names DataTypeOf may use for a type that
// SHOW COLUMNS reports, so AutoMigrate does not alter an unchanged column.
func (m Migrator) GetTypeAliases(databaseTypeName string) []string {
	switch strings.ToLower(databaseTypeName) {
	case "integer":
		return []string{"int"}
	case "short", "smallint":
		return []string{"smallint", "tinyint"}
	}
	return nil
}

// exists runs a catalog count query whose first parameter is the class name,
// limited to the owner named in table ("owner.table") or else the current user.
func (m Migrator) exists(stmt *gorm.Statement, table, query string, args ...interface{}) (bool, error) {
	owner, name := "", table
	if i := strings.LastIndex(table, "."); i >= 0 {
		owner, name = table[:i], table[i+1:]
	}
	params := append([]interface{}{strings.ToLower(name)}, args...)
	if owner == "" {
		query += " AND owner_name = CURRENT_USER"
	} else {
		query += " AND owner_name = UPPER(?)"
		params = append(params, owner)
	}

	var count int64
	err := m.lookup(&count, query, params...)
	return count > 0, err
}

// lookup reads one value from the server into dest. GORM runs no query on a
// handle that holds an error or is in dry-run mode, and Row then returns nil.
// report leaves the error of a failed lookup on m.DB, so a lookup uses a
// session of its own that has neither.
func (m Migrator) lookup(dest interface{}, query string, params ...interface{}) error {
	tx := m.DB.Session(&gorm.Session{})
	tx.Error = nil
	tx.DryRun = false
	return tx.Raw(query, params...).Scan(dest).Error
}

// report records a failed lookup. The Has* methods can only return a bool, so
// without this a failure would look exactly like a missing object.
func (m Migrator) report(err error) {
	if err != nil {
		m.DB.Logger.Error(m.DB.Statement.Context, "cubrid: schema lookup failed: %v", err)
		_ = m.DB.AddError(fmt.Errorf("cubrid: schema lookup failed: %w", err))
	}
}

// qualifiedTable returns the statement's table with its owner when the model
// names one; GORM keeps only the table part in stmt.Table in that case.
func qualifiedTable(stmt *gorm.Statement) string {
	if stmt.Schema != nil && strings.HasSuffix(stmt.Schema.Table, "."+stmt.Table) {
		return stmt.Schema.Table
	}
	return stmt.Table
}

// RenameTable renames a table.
// CUBRID uses "RENAME TABLE old TO new" rather than "ALTER TABLE old RENAME TO new".
func (m Migrator) RenameTable(oldName, newName interface{}) error {
	return m.RunWithValue(oldName, func(oldStmt *gorm.Statement) error {
		return m.RunWithValue(newName, func(newStmt *gorm.Statement) error {
			return m.DB.Exec(
				"RENAME TABLE ? TO ?",
				m.CurrentTable(oldStmt),
				clause.Table{Name: newStmt.Table},
			).Error
		})
	})
}

// DropIndex drops the named index from the table associated with value.
// CUBRID requires "DROP INDEX idx ON table", unlike the base "DROP INDEX idx".
func (m Migrator) DropIndex(value interface{}, name string) error {
	return m.RunWithValue(value, func(stmt *gorm.Statement) error {
		if stmt.Schema != nil {
			if idx := stmt.Schema.LookIndex(name); idx != nil {
				name = idx.Name
			}
		}
		return m.DB.Exec(
			"DROP INDEX ? ON ?",
			clause.Column{Name: name},
			m.CurrentTable(stmt),
		).Error
	})
}

// RenameIndex always returns an error. GORM would send ALTER TABLE ... RENAME
// INDEX, which is a syntax error on CUBRID, and no other form of an index rename
// that was tried on 11.4.7 is accepted. Creating the new index and dropping the old one can
// take long on a large table, so that is left to the caller.
func (m Migrator) RenameIndex(_ interface{}, oldName, newName string) error {
	return fmt.Errorf("cubrid: cannot rename index %q to %q: CUBRID does not support it; "+
		"create the new index and drop the old one", oldName, newName)
}

// AlterColumn changes an existing column's definition.
// CUBRID uses "ALTER TABLE t MODIFY COLUMN col type" instead of the PostgreSQL-style
// "ALTER TABLE t ALTER COLUMN col TYPE type" that the base migrator generates.
func (m Migrator) AlterColumn(value interface{}, field string) error {
	return m.RunWithValue(value, func(stmt *gorm.Statement) error {
		if stmt.Schema == nil {
			return fmt.Errorf("cubrid: cannot alter column %q: no model schema; pass a model value, not a table name", field)
		}
		if f := stmt.Schema.LookUpField(field); f != nil {
			fileType := m.DB.Migrator().FullDataTypeOf(f)
			return m.DB.Exec(
				"ALTER TABLE ? MODIFY COLUMN ? ?",
				m.CurrentTable(stmt),
				clause.Column{Name: f.DBName},
				fileType,
			).Error
		}
		return fmt.Errorf("failed to look up field with name: %s", field)
	})
}

// ColumnTypes returns detailed column type information for the table
// associated with value, in ordinal position order.
func (m Migrator) ColumnTypes(value interface{}) (columnTypes []gorm.ColumnType, err error) {
	err = m.RunWithValue(value, func(stmt *gorm.Statement) error {
		rows, rowErr := m.DB.Raw("SHOW COLUMNS IN ?",
			clause.Table{Name: strings.ToLower(qualifiedTable(stmt))}).Rows()
		if rowErr != nil {
			return rowErr
		}
		defer rows.Close()

		for rows.Next() {
			ct, scanErr := scanColumnType(rows)
			if scanErr != nil {
				return scanErr
			}
			// CUBRID folds names to lower case, while GORM compares them
			// with the model's column names exactly.
			if stmt.Schema != nil {
				for _, dbName := range stmt.Schema.DBNames {
					if strings.EqualFold(dbName, ct.NameValue.String) {
						ct.NameValue.String = dbName
						break
					}
				}
			}
			columnTypes = append(columnTypes, ct)
		}
		return rows.Err()
	})
	return
}

// columnTypePattern splits a type such as VARCHAR(100) or NUMERIC(10,2).
var columnTypePattern = regexp.MustCompile(`^([^(]+?)\s*(?:\((\d+)(?:,\s*(\d+))?\))?$`)

// scanColumnType reads one SHOW COLUMNS row
// (Field, Type, Null, Key, Default, Extra).
func scanColumnType(rows *sql.Rows) (*migrator.ColumnType, error) {
	var (
		name, fullType, isNullable string
		key, defaultValue, extra   sql.NullString
	)
	if err := rows.Scan(&name, &fullType, &isNullable, &key, &defaultValue, &extra); err != nil {
		return nil, err
	}

	ct := &migrator.ColumnType{}
	ct.NameValue = sql.NullString{String: name, Valid: true}
	ct.ColumnTypeValue = sql.NullString{String: fullType, Valid: true}
	ct.NullableValue = sql.NullBool{Bool: strings.EqualFold(isNullable, "YES"), Valid: true}
	ct.PrimaryKeyValue = sql.NullBool{Bool: key.String == "PRI", Valid: true}
	ct.UniqueValue = sql.NullBool{Bool: key.String == "UNI", Valid: true}
	ct.AutoIncrementValue = sql.NullBool{
		Bool:  strings.Contains(strings.ToLower(extra.String), "auto_increment"),
		Valid: true,
	}
	ct.DefaultValueValue = defaultValue

	baseType := fullType
	if i := strings.Index(baseType, "("); i >= 0 {
		baseType = strings.TrimSpace(baseType[:i])
	}
	ct.DataTypeValue = sql.NullString{String: baseType, Valid: true}

	// A length is reported only for character and bit types. GORM compares it
	// with the field size, which for numbers is the Go bit width.
	if parts := columnTypePattern.FindStringSubmatch(fullType); parts != nil && parts[2] != "" {
		first, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse column type %q: %w", fullType, err)
		}
		switch strings.ToUpper(parts[1]) {
		case "CHAR", "VARCHAR", "NCHAR", "NCHAR VARYING", "BIT", "BIT VARYING":
			ct.LengthValue = sql.NullInt64{Int64: first, Valid: true}
		case "NUMERIC", "DECIMAL":
			ct.DecimalSizeValue = sql.NullInt64{Int64: first, Valid: true}
			if scale, err := strconv.ParseInt(parts[3], 10, 64); err == nil {
				ct.ScaleValue = sql.NullInt64{Int64: scale, Valid: true}
			}
		}
	}

	return ct, nil
}
