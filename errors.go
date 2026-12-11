package cubrid

import (
	"errors"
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
// a foreign key violation becomes gorm.ErrForeignKeyViolated. The driver error
// stays wrapped, so errors.As still reaches it. Any other error is returned
// unchanged.
//
// The translation is keyed on the CUBRID error code, never on the message,
// which the server may localize. The dialector does not import the driver, so
// the code is read from the Code field of the cubrid-go error type.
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

// serverErrorCode walks the error chain and returns the code of the first
// error shaped like the cubrid-go error: a struct with an integer Code field.
// An error whose integer Indicator field says the CAS broker reported it is
// skipped. Only cubrid-go main has the Indicator field so far; released versions
// have none, and their codes are used as they are.
func serverErrorCode(err error) (int64, bool) {
	for ; err != nil; err = errors.Unwrap(err) {
		v := reflect.ValueOf(err)
		for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
			if v.IsNil() {
				break
			}
			v = v.Elem()
		}
		if v.Kind() != reflect.Struct {
			continue
		}
		code := v.FieldByName("Code")
		if !code.IsValid() || !isInt(code.Kind()) {
			continue
		}
		indicator := v.FieldByName("Indicator")
		if indicator.IsValid() && isInt(indicator.Kind()) && indicator.Int() != serverErrorIndicator {
			continue
		}
		return code.Int(), true
	}
	return 0, false
}

func isInt(kind reflect.Kind) bool {
	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return true
	}
	return false
}
