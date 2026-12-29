//go:build integration

package integration

import (
	"fmt"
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

// BelongsTo, HasOne and ManyToMany are saved with their owner and read back by Preload,
// the first two also by Joins.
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

	var joined livePerson
	if err := db.Joins("City").Joins("Passport").First(&joined, saved.ID).Error; err != nil {
		t.Fatalf("Joins: %v", err)
	}
	if joined.Name != "Ada" || joined.City != saved.City || joined.Passport != saved.Passport {
		t.Errorf("Joins: read %+v, want %+v", joined, saved)
	}
}

type liveSkill struct {
	ID   int
	Name string
}

type liveWorker struct {
	ID     int
	Name   string
	DeptID *int
	Dept   *liveDept
	Skills []liveSkill `gorm:"many2many:gorm_live_worker_skills"`
}

type liveDept struct {
	ID    int
	Name  string
	Staff []liveWorker `gorm:"foreignKey:DeptID"`
}

func (liveSkill) TableName() string  { return "gorm_live_skills" }
func (liveWorker) TableName() string { return "gorm_live_workers" }
func (liveDept) TableName() string   { return "gorm_live_depts" }

// Several owners are loaded in one query, and each one must get its own related
// rows. Ann and Bob work in dev, Cem in ops, Dee has no department; Ann and Cem
// share a skill, and nobody works in the department "empty".
func TestAssociationsOfSeveralOwners(t *testing.T) {
	db := open(t)
	drop := func() {
		for _, table := range []string{
			"gorm_live_worker_skills", "gorm_live_workers", "gorm_live_depts", "gorm_live_skills",
		} {
			if err := db.Exec("DROP TABLE IF EXISTS `" + table + "`").Error; err != nil {
				t.Errorf("drop %s: %v", table, err)
			}
		}
	}
	drop()
	t.Cleanup(drop)
	if err := db.AutoMigrate(&liveDept{}, &liveSkill{}, &liveWorker{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	depts := []liveDept{{Name: "dev"}, {Name: "ops"}, {Name: "empty"}}
	skills := []liveSkill{{Name: "go"}, {Name: "sql"}}
	if err := db.Create(&depts).Error; err != nil {
		t.Fatalf("create departments: %v", err)
	}
	if err := db.Create(&skills).Error; err != nil {
		t.Fatalf("create skills: %v", err)
	}
	workers := []liveWorker{
		{Name: "Ann", DeptID: &depts[0].ID, Skills: skills},
		{Name: "Bob", DeptID: &depts[0].ID},
		{Name: "Cem", DeptID: &depts[1].ID, Skills: skills[1:]},
		{Name: "Dee"},
	}
	if err := db.Create(&workers).Error; err != nil {
		t.Fatalf("create workers: %v", err)
	}
	byName := func(tx *gorm.DB) *gorm.DB { return tx.Order("name") }

	// Has many.
	var found []liveDept
	if err := db.Preload("Staff", byName).Order("id").Find(&found).Error; err != nil {
		t.Fatalf("Preload Staff: %v", err)
	}
	got := ""
	for _, dept := range found {
		got += dept.Name + ":"
		for _, worker := range dept.Staff {
			got += " " + worker.Name
		}
		got += ";"
	}
	if want := "dev: Ann Bob;ops: Cem;empty:;"; got != want {
		t.Errorf("Preload has many: %q, want %q", got, want)
	}

	// Belongs to, and many to many for several owners.
	const dev, ops = "in dev;", "in ops;"
	for name, tc := range map[string]struct {
		tx   *gorm.DB
		want string
	}{
		"Preload": {db.Preload("Dept").Preload("Skills", byName),
			"Ann [go sql] " + dev + "Bob [] " + dev + "Cem [sql] " + ops + "Dee [] nil;"},
		"Joins": {db.Joins("Dept"),
			"Ann [] " + dev + "Bob [] " + dev + "Cem [] " + ops + "Dee [] nil;"},
		"InnerJoins": {db.InnerJoins("Dept"),
			"Ann [] " + dev + "Bob [] " + dev + "Cem [] " + ops},
		"Joins with a condition": {db.Joins("Dept").Where("`Dept`.name = ?", "ops"),
			"Cem [] " + ops},
		"Joins with SQL": {db.Joins("LEFT JOIN gorm_live_depts d ON d.id = gorm_live_workers.dept_id AND d.name = ?", "ops").
			Where("d.id IS NULL"), "Ann [] nil;Bob [] nil;Dee [] nil;"},
	} {
		var rows []liveWorker
		if err := tc.tx.Order("gorm_live_workers.id").Find(&rows).Error; err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := ""
		for _, row := range rows {
			names := []string{}
			for _, skill := range row.Skills {
				names = append(names, skill.Name)
			}
			got += fmt.Sprintf("%s %v ", row.Name, names)
			switch {
			case row.Dept == nil:
				got += "nil;"
			case row.DeptID == nil || row.Dept.ID != *row.DeptID:
				got += fmt.Sprintf("wrong department %+v;", *row.Dept)
			default:
				got += "in " + row.Dept.Name + ";"
			}
		}
		if got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
	}
}
