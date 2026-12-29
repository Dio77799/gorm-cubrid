package cubrid

import (
	"fmt"

	"gorm.io/gorm"
)

// registerReturningChecks makes an UPDATE or DELETE with clause.Returning fail.
// CUBRID has no RETURNING, and GORM leaves out a clause that is not in the list
// for the statement, so the write would succeed and the caller would read an
// empty result as "no rows changed".
//
// The check runs before the hooks and before associations are written, so a
// refused statement changes nothing, and again after the hooks, because a hook
// can add the clause.
func registerReturningChecks(db *gorm.DB) error {
	update, remove := db.Callback().Update(), db.Callback().Delete()
	checkUpdate, checkDelete := refuseReturning("UPDATE"), refuseReturning("DELETE")
	for _, err := range []error{
		update.Before("gorm:before_update").Register("cubrid:check_returning", checkUpdate),
		update.Before("gorm:save_before_associations").Register("cubrid:check_returning_after_hooks", checkUpdate),
		remove.Before("gorm:before_delete").Register("cubrid:check_returning", checkDelete),
		remove.Before("gorm:delete_before_associations").Register("cubrid:check_returning_after_hooks", checkDelete),
	} {
		if err != nil {
			return fmt.Errorf("cubrid: register returning callback: %w", err)
		}
	}
	return nil
}

func refuseReturning(statement string) func(*gorm.DB) {
	return func(db *gorm.DB) {
		if _, ok := db.Statement.Clauses["RETURNING"]; ok && db.Error == nil {
			_ = db.AddError(fmt.Errorf("cubrid: %s does not support RETURNING; read the rows with a separate query", statement))
		}
	}
}
