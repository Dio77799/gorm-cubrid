package cubrid

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// driverError has the same shape as the cubrid-go *CubridError: an integer
// Code and an Indicator that is -2 when the database server reported the error
// and -1 when the CAS broker did. The dialector does not import the driver, so
// the tests use local types with the same fields and register them as driver
// types with useDriverTypes.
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

// nilEmbeddedDriverError promotes Code and Indicator through an embedded
// pointer, which is nil here. Reading a promoted field through it panics.
type nilEmbeddedDriverError struct{ *driverError }

func (e *nilEmbeddedDriverError) Error() string { return "nil embedded driver error" }

// hookError is an error that does not come from the driver but has an integer
// Code, like one an application might return from a GORM hook.
type hookError struct {
	Code    int
	Message string
}

func (e *hookError) Error() string { return e.Message }

// nilEmbeddedHookError is an application error whose Code is promoted through
// a nil embedded pointer.
type nilEmbeddedHookError struct{ *hookError }

func (e *nilEmbeddedHookError) Error() string { return "nil embedded hook error" }

// useDriverTypes lets Translate treat the local copies of the cubrid-go error
// types as driver errors for the duration of a test. Without it, only the
// types declared in the driver packages are translated.
func useDriverTypes(t *testing.T) {
	t.Helper()
	for _, v := range []interface{}{driverError{}, driverIntegrityError{}, legacyDriverError{}, nilEmbeddedDriverError{}} {
		key := driverErrorTypeKey(reflect.TypeOf(v))
		driverErrorTypes[key] = true
		t.Cleanup(func() { delete(driverErrorTypes, key) })
	}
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
		{"driver error inside errors.Join", errors.Join(errors.New("close statement"), serverError(-670)), gorm.ErrDuplicatedKey},
		{"errors.Join wrapped by caller", fmt.Errorf("insert user: %w", errors.Join(serverError(-922), plain)), gorm.ErrForeignKeyViolated},
		{"older driver without Indicator", &legacyDriverError{Code: -886}, gorm.ErrDuplicatedKey},
		// A CAS broker error code is numbered independently of server codes,
		// so the same number from the broker must not be translated.
		{"same code reported by the CAS broker", &driverError{Code: -670, Indicator: -1}, nil},
		{"NOT NULL violation stays unchanged", serverError(-631), nil},
		{"syntax error stays unchanged", &driverError{Code: -493, Indicator: -2}, nil},
		{"error without a code", plain, nil},
		// GORM passes every error given to AddError through Translate, hook
		// errors included, so a Code field alone must not be enough.
		{"application error with Code -670", &hookError{Code: -670, Message: "hook failed"}, nil},
		{"application error with Code -670 inside errors.Join", errors.Join(&hookError{Code: -670}, plain), nil},
		{"driver type with a nil embedded pointer", &nilEmbeddedDriverError{}, nil},
		{"application type with a nil embedded pointer", &nilEmbeddedHookError{}, nil},
	}

	useDriverTypes(t)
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

// An error with the same fields as the driver error, but declared outside the
// cubrid-go packages, is returned unchanged.
func TestTranslate_DriverShapeOutsideDriverPackage(t *testing.T) {
	d := Dialector{Config: &Config{}}
	for _, err := range []error{serverError(-670), &driverError{Code: -886, Indicator: -2}, &legacyDriverError{Code: -670}} {
		if got := d.Translate(err); got != err {
			t.Errorf("Translate(%T) = %v, want the original error", err, got)
		}
	}
}

// The error types of both driver module paths are recognized: cubrid-go v0.3.0
// and later, and v0.2.1 and earlier.
func TestDriverErrorTypes(t *testing.T) {
	for _, pkg := range []string{"github.com/cubrid-lab/cubrid-go", "github.com/cubrid-labs/cubrid-go"} {
		for _, name := range []string{"CubridError", "IntegrityError", "ProgrammingError", "OperationalError"} {
			if !driverErrorTypes[pkg+"."+name] {
				t.Errorf("driverErrorTypes is missing %s.%s", pkg, name)
			}
		}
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

func openFailing(t *testing.T, err error) *gorm.DB {
	t.Helper()
	db, openErr := gorm.Open(New(Config{Conn: failingPool{err: err}, SkipPing: true}), &gorm.Config{
		TranslateError:         true,
		SkipDefaultTransaction: true,
		Logger:                 logger.Discard,
	})
	if openErr != nil {
		t.Fatalf("gorm.Open() error = %v", openErr)
	}
	return db
}

// A user who opens GORM with TranslateError gets gorm.ErrDuplicatedKey from a
// statement that fails with a CUBRID unique constraint violation, also when a
// custom connection joins the driver error with another error.
func TestTranslateError_ThroughGORM(t *testing.T) {
	useDriverTypes(t)
	tests := []struct {
		name string
		err  error
	}{
		{"driver error", serverError(-670)},
		{"driver error joined with a cleanup error", errors.Join(serverError(-670), errors.New("close statement"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := openFailing(t, tt.err).Exec("INSERT INTO users (id) VALUES (?)", 1).Error
			if !errors.Is(err, gorm.ErrDuplicatedKey) {
				t.Fatalf("Exec() error = %v, want errors.Is(_, gorm.ErrDuplicatedKey)", err)
			}
			if !errors.Is(err, tt.err) {
				t.Errorf("Exec() error = %v, original error %v is no longer reachable", err, tt.err)
			}
			var target *driverIntegrityError
			if !errors.As(err, &target) || target.Code != -670 {
				t.Errorf("Exec() error = %v, want the driver error with code -670 to stay reachable", err)
			}
		})
	}
}

// hookUser fails in BeforeCreate with the error stored in the context.
type hookUser struct {
	ID   uint
	Name string
}

type hookErrKey struct{}

func (u *hookUser) BeforeCreate(tx *gorm.DB) error {
	return tx.Statement.Context.Value(hookErrKey{}).(error)
}

// GORM translates hook errors too. An application error that happens to carry
// Code -670 must reach the caller unchanged and must not panic, even when its
// fields are promoted through a nil embedded pointer.
func TestTranslateError_HookErrorThroughGORM(t *testing.T) {
	useDriverTypes(t)
	tests := []struct {
		name string
		err  error
	}{
		{"application error with Code -670", &hookError{Code: -670, Message: "hook failed"}},
		{"application error with a nil embedded pointer", &nilEmbeddedHookError{}},
		{"driver type with a nil embedded pointer", &nilEmbeddedDriverError{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), hookErrKey{}, tt.err)
			err := openFailing(t, errors.New("statement must not run")).WithContext(ctx).Create(&hookUser{Name: "a"}).Error
			if err != tt.err {
				t.Fatalf("Create() error = %v, want the hook error unchanged", err)
			}
		})
	}
}
