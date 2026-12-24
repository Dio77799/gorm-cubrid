package cubrid

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// buildLockingClause renders FOR UPDATE [OF table], the only locking reads
// CUBRID has. Any other strength or option sets an error, so the query is not
// sent. The clause is still written: GORM does not carry a subquery's error to
// the outer statement, and the server must then reject the SQL rather than run
// it without the lock.
func buildLockingClause(c clause.Clause, builder clause.Builder) {
	stmt, isStatement := builder.(*gorm.Statement)
	locking, isLocking := c.Expression.(clause.Locking)
	if isStatement && isLocking && c.Builder == nil &&
		(!strings.EqualFold(locking.Strength, clause.LockingStrengthUpdate) || locking.Options != "") {
		_ = stmt.AddError(fmt.Errorf("cubrid: unsupported locking clause %q: only FOR UPDATE [OF table] is supported",
			strings.TrimSpace("FOR "+locking.Strength+" "+locking.Options)))
	}
	c.Build(builder)
}
