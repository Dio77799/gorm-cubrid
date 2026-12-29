//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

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

// The context of an inner transaction ends before its work is done. Its first
// row must not be committed with the outer transaction.
func TestNestedTransactionWithEndedContext(t *testing.T) {
	db := open(t)
	table := newTable(t, db)
	insert := func(tx *gorm.DB, name string) error {
		return tx.Table(table).Create(&liveUser{Name: name}).Error
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := insert(tx, "outer"); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := tx.WithContext(ctx).Transaction(func(tx2 *gorm.DB) error {
			if err := insert(tx2, "inner"); err != nil {
				return err
			}
			<-ctx.Done()
			return insert(tx2, "too late")
		}); !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("nested transaction: %w", err)
		}
		return insert(tx, "after")
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	if err := open(t).Table(table).Order("id").Pluck("name", &names).Error; err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(names) != "[outer after]" {
		t.Fatalf("committed rows = %v, want [outer after]", names)
	}
}

// If the server refuses the rollback to a savepoint, the work since then is
// still in the transaction, so nothing of it may be committed.
func TestRefusedRollbackToCommitsNothing(t *testing.T) {
	db := open(t)
	table := newTable(t, db)
	tx := db.Begin()
	if err := tx.Table(table).Create(&liveUser{Name: "a"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.RollbackTo("never_set").Error; err == nil {
		t.Error("the rollback to an unknown savepoint returned no error")
	}
	if err := tx.Commit().Error; err == nil {
		t.Error("the commit returned no error")
	}
	var count int64
	if err := db.Table(table).Count(&count).Error; err != nil || count != 0 {
		t.Errorf("%d rows, error %v; want none", count, err)
	}
}
