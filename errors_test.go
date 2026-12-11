package cubrid

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// driverError has the same shape as the cubrid-go *CubridError: an integer
// Code and an Indicator that is -2 when the database server reported the error
// and -1 when the CAS broker did. The dialector does not import the driver, so
// the tests use a local type with the same fields.
type driverError struct {
	Code      int
	Message   string
	Indicator int
}

func (e *driverError) Error() string {
	return fmt.Sprintf("cubrid: [%d] %s", e.Code, e.Message)
}

// driverIntegrityError mirrors the cubrid-go *IntegrityError, which embeds the
// base error and unwraps to it.
type driverIntegrityError struct{ driverError }

func (e *driverIntegrityError) Unwrap() error { return &e.driverError }

// legacyDriverError mirrors older cubrid-go releases, whose error type has a
// Code but no Indicator field.
type legacyDriverError struct {
	Code    int
	Message string
}

func (e *legacyDriverError) Error() string {
	return fmt.Sprintf("cubrid: [%d] %s", e.Code, e.Message)
}

func serverError(code int) error {
	return &driverIntegrityError{driverError{Code: code, Message: "constraint failed", Indicator: -2}}
}

// With TranslateError enabled, GORM only maps errors when the dialector
// implements gorm.ErrorTranslator.
func TestDialectorImplementsErrorTranslator(t *testing.T) {
	d := Open("cubrid://public:@localhost:33000/demodb")
	if _, ok := d.(gorm.ErrorTranslator); !ok {
		t.Fatalf("%T does not implement gorm.ErrorTranslator", d)
	}
}

func TestTranslate(t *testing.T) {
	plain := errors.New("connection reset")

	tests := []struct {
		name string
		err  error
		want error // nil means the error must come back unchanged
	}{
		{"unique constraint, -670", serverError(-670), gorm.ErrDuplicatedKey},
		{"unique constraint with key, -886", serverError(-886), gorm.ErrDuplicatedKey},
		{"missing parent row, -922", serverError(-922), gorm.ErrForeignKeyViolated},
		{"child row restricts delete, -924", serverError(-924), gorm.ErrForeignKeyViolated},
		{"base driver error without wrapper", &driverError{Code: -670, Indicator: -2}, gorm.ErrDuplicatedKey},
		{"driver error wrapped by caller", fmt.Errorf("insert user: %w", serverError(-670)), gorm.ErrDuplicatedKey},
		{"older driver without Indicator", &legacyDriverError{Code: -886}, gorm.ErrDuplicatedKey},
		// A CAS broker error code is numbered independently of server codes,
		// so the same number from the broker must not be translated.
		{"same code reported by the CAS broker", &driverError{Code: -670, Indicator: -1}, nil},
		{"NOT NULL violation stays unchanged", serverError(-631), nil},
		{"syntax error stays unchanged", &driverError{Code: -493, Indicator: -2}, nil},
		{"error without a code", plain, nil},
	}

	d := Dialector{Config: &Config{}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := d.Translate(tt.err)
			if tt.want == nil {
				if got != tt.err {
					t.Fatalf("Translate() = %v, want the original error %v", got, tt.err)
				}
				return
			}
			if !errors.Is(got, tt.want) {
				t.Fatalf("Translate() = %v, want errors.Is(_, %v)", got, tt.want)
			}
			// The driver error must stay reachable so callers can still read
			// the CUBRID code and message.
			if !errors.Is(got, tt.err) {
				t.Errorf("Translate() = %v, original error %v is no longer reachable", got, tt.err)
			}
		})
	}
}

func TestTranslate_Nil(t *testing.T) {
	d := Dialector{Config: &Config{}}
	if got := d.Translate(nil); got != nil {
		t.Fatalf("Translate(nil) = %v, want nil", got)
	}
}

// failingPool is a gorm.ConnPool whose statements fail with a fixed error,
// so the GORM error path can be tested without a CUBRID server.
type failingPool struct{ err error }

func (p failingPool) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, p.err
}

func (p failingPool) ExecContext(context.Context, string, ...interface{}) (sql.Result, error) {
	return nil, p.err
}

func (p failingPool) QueryContext(context.Context, string, ...interface{}) (*sql.Rows, error) {
	return nil, p.err
}

func (p failingPool) QueryRowContext(context.Context, string, ...interface{}) *sql.Row {
	return nil
}

// A user who opens GORM with TranslateError gets gorm.ErrDuplicatedKey from a
// statement that fails with a CUBRID unique constraint violation.
func TestTranslateError_ThroughGORM(t *testing.T) {
	driverErr := serverError(-670)
	db, err := gorm.Open(New(Config{Conn: failingPool{err: driverErr}, SkipPing: true}), &gorm.Config{
		TranslateError: true,
		Logger:         logger.Discard,
	})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}

	err = db.Exec("INSERT INTO users (id) VALUES (?)", 1).Error
	if !errors.Is(err, gorm.ErrDuplicatedKey) {
		t.Fatalf("Exec() error = %v, want errors.Is(_, gorm.ErrDuplicatedKey)", err)
	}
	var target *driverIntegrityError
	if !errors.As(err, &target) || target.Code != -670 {
		t.Errorf("Exec() error = %v, want the driver error with code -670 to stay reachable", err)
	}
}
