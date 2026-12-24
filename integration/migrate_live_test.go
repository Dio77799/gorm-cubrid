//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

// ddlRecorder collects the schema-changing statements a session sends.
type ddlRecorder struct {
	logger.Interface
	statements *[]string
}

func (r ddlRecorder) LogMode(logger.LogLevel) logger.Interface { return r }

func (r ddlRecorder) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	for _, verb := range []string{"CREATE", "ALTER", "DROP", "RENAME"} {
		if strings.HasPrefix(sql, verb) {
			*r.statements = append(*r.statements, sql)
		}
	}
}

// Migrating an unchanged model again must not change the schema: a unique
// index, a `unique` column, a mixed-case column, a NUMERIC and a foreign key
// all have to be recognised from CUBRID's catalog.
func TestAutoMigrateTwiceSendsNoDDL(t *testing.T) {
	db := open(t)
	suffix := fmt.Sprint(time.Now().UnixNano())

	type Owner struct {
		ID   int `gorm:"primaryKey;autoIncrement"`
		Name string
	}
	type Item struct {
		ID      int     `gorm:"primaryKey;autoIncrement"`
		Code    string  `gorm:"size:32;uniqueIndex"`
		Serial  string  `gorm:"size:32;unique"`
		Label   string  `gorm:"column:ItemLabel;size:64;index"`
		Price   float64 `gorm:"precision:10;scale:2"`
		OwnerID int
		Owner   Owner
	}
	scoped := db.Session(&gorm.Session{})
	scoped.Config.NamingStrategy = namingWithSuffix(suffix)
	t.Cleanup(func() {
		if err := scoped.Migrator().DropTable(&Item{}); err != nil {
			t.Errorf("drop items: %v", err)
		}
		if err := scoped.Migrator().DropTable(&Owner{}); err != nil {
			t.Errorf("drop owners: %v", err)
		}
	})
	if err := scoped.AutoMigrate(&Owner{}, &Item{}); err != nil {
		t.Fatalf("first AutoMigrate: %v", err)
	}
	for run := 2; run <= 3; run++ {
		var ddl []string
		again := scoped.Session(&gorm.Session{Logger: ddlRecorder{logger.Discard, &ddl}})
		if err := again.AutoMigrate(&Owner{}, &Item{}); err != nil {
			t.Fatalf("AutoMigrate %d: %v", run, err)
		}
		if len(ddl) != 0 {
			t.Fatalf("AutoMigrate %d changed the schema: %q", run, ddl)
		}
	}
}

// namingWithSuffix gives each run its own table, index and constraint names.
func namingWithSuffix(suffix string) schema.Namer {
	return schema.NamingStrategy{TablePrefix: "m" + suffix[len(suffix)-10:] + "_"}
}
