//go:build integration

package integration

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
)

// A failed inner transaction must roll back only its own rows, and the outer
// transaction must still be able to commit, including a later nested one.
func TestNestedTransactionRollsBackToSavepoint(t *testing.T) {
	db := open(t)
	table := newTable(t, db)
	inner := errors.New("inner")
	insert := func(tx *gorm.DB, name string) error {
		return tx.Table(table).Create(&liveUser{Name: name}).Error
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := insert(tx, "outer"); err != nil {
			return err
		}
		if err := tx.Transaction(func(tx2 *gorm.DB) error {
			if err := insert(tx2, "inner"); err != nil {
				return err
			}
			return inner
		}); !errors.Is(err, inner) {
			return fmt.Errorf("nested rollback: %w", err)
		}
		return tx.Transaction(func(tx2 *gorm.DB) error { return insert(tx2, "second") })
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	if err := open(t).Table(table).Order("id").Pluck("name", &names).Error; err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(names) != "[outer second]" {
		t.Fatalf("committed rows = %v, want [outer second]", names)
	}
}
