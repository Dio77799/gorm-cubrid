package cubrid

import (
	"fmt"
	"regexp"

	"gorm.io/gorm"
)

var _ gorm.SavePointerDialectorInterface = Dialector{}

// savepointName limits names to plain identifiers, because a savepoint name
// cannot be bound as a parameter. GORM's own names ("sp1234") match.
var savepointName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SavePoint creates a savepoint; GORM uses it for nested transactions.
func (dialector Dialector) SavePoint(tx *gorm.DB, name string) error {
	return execSavepoint(tx, "SAVEPOINT ", name)
}

// RollbackTo undoes the work done since the named savepoint.
func (dialector Dialector) RollbackTo(tx *gorm.DB, name string) error {
	return execSavepoint(tx, "ROLLBACK TO SAVEPOINT ", name)
}

func execSavepoint(tx *gorm.DB, command, name string) error {
	if !savepointName.MatchString(name) {
		return fmt.Errorf("cubrid: invalid savepoint name %q", name)
	}
	return tx.Exec(command + name).Error
}
