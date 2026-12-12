package cubrid

import (
	"fmt"
	"reflect"

	"gorm.io/gorm"
)

// serverErrorIndicator is the Indicator value cubrid-go sets when the database
// server, not the CAS broker, reported the error. Broker error codes are
// numbered independently, so only server codes are translated.
const serverErrorIndicator = -2

// translatedErrors maps CUBRID database server error codes, named as in the
// CUBRID source (src/base/error_code.h), to the GORM errors they represent.
var translatedErrors = map[int64]error{
	-670: gorm.ErrDuplicatedKey,      // ER_BTREE_UNIQUE_FAILED: unique or primary key
	-886: gorm.ErrDuplicatedKey,      // ER_UNIQUE_VIOLATION_WITHKEY
	-922: gorm.ErrForeignKeyViolated, // ER_FK_INVALID: no parent row for the foreign key value
	-924: gorm.ErrForeignKeyViolated, // ER_FK_RESTRICT: a child row restricts the update or delete
}

// Translate implements gorm.ErrorTranslator. When gorm.Config.TranslateError
// is enabled, a unique constraint violation becomes gorm.ErrDuplicatedKey and
// a foreign key violation becomes gorm.ErrForeignKeyViolated. The original
// error stays wrapped, so errors.Is and errors.As still reach it and the driver
// error inside it. Any other error is returned unchanged.
//
// The translation is keyed on the CUBRID error code, never on the message,
// which the server may localize. The dialector does not import the driver, so
// the code is read from the Code field of the cubrid-go error types.
func (dialector Dialector) Translate(err error) error {
	code, ok := serverErrorCode(err)
	if !ok {
		return err
	}
	if gormErr, found := translatedErrors[code]; found {
		return fmt.Errorf("%w: %w", gormErr, err)
	}
	return err
}

// driverErrorTypes holds the cubrid-go error types, keyed by import path and
// type name. GORM also passes hook and application errors through Translate,
// so only these types are read; any other error with a Code field is not a
// CUBRID error. The types are named rather than imported because gorm-cubrid
// does not depend on the driver.
var driverErrorTypes = func() map[string]bool {
	types := map[string]bool{}
	for _, pkg := range []string{
		"github.com/cubrid-lab/cubrid-go",  // cubrid-go v0.3.0 and later
		"github.com/cubrid-labs/cubrid-go", // cubrid-go v0.2.1 and earlier
	} {
		for _, name := range []string{"CubridError", "IntegrityError", "ProgrammingError", "OperationalError"} {
			types[pkg+"."+name] = true
		}
	}
	return types
}()

func driverErrorTypeKey(t reflect.Type) string {
	return t.PkgPath() + "." + t.Name()
}

// serverErrorCode walks the error tree in the same order as errors.As,
// following both Unwrap() error and Unwrap() []error (errors.Join), and returns
// the code of the first cubrid-go error the database server reported.
func serverErrorCode(err error) (int64, bool) {
	if err == nil {
		return 0, false
	}
	if code, ok := driverErrorCode(err); ok {
		return code, true
	}
	switch e := err.(type) {
	case interface{ Unwrap() error }:
		return serverErrorCode(e.Unwrap())
	case interface{ Unwrap() []error }:
		for _, inner := range e.Unwrap() {
			if code, ok := serverErrorCode(inner); ok {
				return code, true
			}
		}
	}
	return 0, false
}

// driverErrorCode returns the Code of err when err is a cubrid-go error. An
// error whose Indicator field says the CAS broker reported it is skipped. Only
// cubrid-go main has the Indicator field so far; released versions have none,
// and their codes are used as they are. A field that cannot be read, such as
// one promoted through a nil embedded pointer, counts as no match.
func driverErrorCode(err error) (int64, bool) {
	v := reflect.ValueOf(err)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return 0, false
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct || !driverErrorTypes[driverErrorTypeKey(v.Type())] {
		return 0, false
	}
	code, ok := intField(v, "Code")
	if !ok {
		return 0, false
	}
	if _, declared := v.Type().FieldByName("Indicator"); declared {
		indicator, ok := intField(v, "Indicator")
		if !ok || indicator != serverErrorIndicator {
			return 0, false
		}
	}
	return code, true
}

// intField reads an integer field of the struct v, also one promoted from an
// embedded struct, without panicking on a nil embedded pointer.
func intField(v reflect.Value, name string) (int64, bool) {
	field, ok := v.Type().FieldByName(name)
	if !ok || !isInt(field.Type.Kind()) {
		return 0, false
	}
	value, err := v.FieldByIndexErr(field.Index)
	if err != nil {
		return 0, false
	}
	return value.Int(), true
}

func isInt(kind reflect.Kind) bool {
	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return true
	}
	return false
}
