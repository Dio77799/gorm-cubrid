//go:build integration

package integration

import (
	"testing"

	"gorm.io/gorm"
)

type liveCity struct {
	ID   int
	Name string
}

type livePassport struct {
	ID       int
	Number   string
	PersonID int
}

type liveClub struct {
	ID   int
	Name string
}

type livePerson struct {
	ID       int
	Name     string
	CityID   int
	City     liveCity
	Passport livePassport `gorm:"foreignKey:PersonID"`
	Clubs    []liveClub   `gorm:"many2many:gorm_live_person_clubs"`
}

func (liveCity) TableName() string     { return "gorm_live_cities" }
func (livePassport) TableName() string { return "gorm_live_passports" }
func (liveClub) TableName() string     { return "gorm_live_clubs" }
func (livePerson) TableName() string   { return "gorm_live_people" }

// BelongsTo, HasOne and ManyToMany are saved with their owner and read back by Preload.
func TestAssociationsRoundTrip(t *testing.T) {
	db := open(t)
	drop := func() {
		for _, table := range []string{
			"gorm_live_person_clubs", "gorm_live_passports", "gorm_live_people",
			"gorm_live_clubs", "gorm_live_cities",
		} {
			if err := db.Exec("DROP TABLE IF EXISTS `" + table + "`").Error; err != nil {
				t.Errorf("drop %s: %v", table, err)
			}
		}
	}
	drop()
	t.Cleanup(drop)
	if err := db.AutoMigrate(&liveCity{}, &liveClub{}, &livePerson{}, &livePassport{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}

	saved := livePerson{
		Name:     "Ada",
		City:     liveCity{Name: "Seoul"},
		Passport: livePassport{Number: "M1"},
		Clubs:    []liveClub{{Name: "chess"}, {Name: "rowing"}},
	}
	if err := db.Create(&saved).Error; err != nil {
		t.Fatalf("Create: %v", err)
	}

	var got livePerson
	err := db.Preload("City").Preload("Passport").
		Preload("Clubs", func(tx *gorm.DB) *gorm.DB { return tx.Order("name") }).
		First(&got, saved.ID).Error
	if err != nil {
		t.Fatalf("Preload: %v", err)
	}
	if got.City.Name != "Seoul" || got.CityID != saved.City.ID {
		t.Errorf("BelongsTo: %+v", got.City)
	}
	if got.Passport.Number != "M1" || got.Passport.PersonID != saved.ID {
		t.Errorf("HasOne: %+v", got.Passport)
	}
	if len(got.Clubs) != 2 || got.Clubs[0].Name != "chess" || got.Clubs[1].Name != "rowing" {
		t.Errorf("ManyToMany: %+v", got.Clubs)
	}
}
