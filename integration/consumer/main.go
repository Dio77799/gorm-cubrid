// Command consumer uses gorm-cubrid as an application does: it creates a table
// of its own, writes and reads one row through GORM and prints the server
// version. CUBRID_DSN names the server. scripts/consumer_test.sh builds it in
// an outside module.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	_ "github.com/cubrid-lab/cubrid-go"
	cubrid "github.com/cubrid-lab/gorm-cubrid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type note struct {
	ID   int
	Text string `gorm:"size:32"`
}

func main() {
	version, err := run(os.Getenv("CUBRID_DSN"))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(version)
}

func run(dsn string) (version string, err error) {
	db, err := gorm.Open(cubrid.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return "", err
	}
	if err := db.Raw("SELECT version()").Scan(&version).Error; err != nil {
		return "", err
	}

	table := fmt.Sprintf("gorm_consumer_%d", time.Now().UnixNano())
	if err := db.Table(table).AutoMigrate(&note{}); err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, db.Migrator().DropTable(table)) }()

	var got note
	if err := db.Table(table).Create(&note{Text: "hello"}).Error; err != nil {
		return "", err
	}
	if err := db.Table(table).First(&got).Error; err != nil {
		return "", err
	}
	if got.ID == 0 || got.Text != "hello" {
		return "", fmt.Errorf("read back %+v", got)
	}
	return version, nil
}
