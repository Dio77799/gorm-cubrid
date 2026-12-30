//go:build integration

package integration

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// typeRow has the column types that the README documents. The first group is the
// default mapping, the second the types it recommends in a tag. BLOB and CLOB
// are missing, because the driver returns a locator for them instead of the
// value. bool and the unsigned types without a tag are in TestDefaultBoolAndUnsignedColumns.
type typeRow struct {
	ID       int
	Tiny     *int8
	Small    *int16
	Normal   *int32
	Big      *int64
	Single   *float32
	Double   *float64
	Price    *float64 `gorm:"precision:10;scale:2"`
	Text     *string  `gorm:"size:10"`
	Happened *time.Time

	Enabled *bool   `gorm:"type:smallint"`
	Port    *uint16 `gorm:"type:integer"`
	Counter *uint32 `gorm:"type:bigint"`
	Payload *string `gorm:"type:json"`
	Bits    *[]byte `gorm:"type:bit varying(8000)"`
	Long    *string `gorm:"type:varchar(100000)"`
}

func ptr[T any](value T) *T { return &value }

// The smallest and the largest value of every type, and NULL, must come back
// unchanged through a second connection.
func TestTypeLimitsAndNull(t *testing.T) {
	db := open(t)
	table := fmt.Sprintf("gorm_live_limits_%d", time.Now().UnixNano())
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS `" + table + "`") })
	if err := db.Table(table).AutoMigrate(&typeRow{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}

	for _, tc := range []struct {
		name string
		row  typeRow
	}{
		{"NULL", typeRow{}},
		{"smallest", typeRow{
			Tiny: ptr(int8(math.MinInt8)), Small: ptr(int16(math.MinInt16)),
			Normal: ptr(int32(math.MinInt32)), Big: ptr(int64(math.MinInt64)),
			Single: ptr(float32(-math.MaxFloat32)), Double: ptr(-math.MaxFloat64), Price: ptr(-99999999.99),
			Text: ptr(""), Happened: ptr(time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)),
			Enabled: ptr(false), Port: ptr(uint16(0)), Counter: ptr(uint32(0)),
			Payload: ptr(`{}`), Bits: ptr([]byte{0}), Long: ptr(""),
		}},
		{"largest", typeRow{
			Tiny: ptr(int8(math.MaxInt8)), Small: ptr(int16(math.MaxInt16)),
			Normal: ptr(int32(math.MaxInt32)), Big: ptr(int64(math.MaxInt64)),
			Single: ptr(float32(math.MaxFloat32)), Double: ptr(math.MaxFloat64), Price: ptr(99999999.99),
			Text: ptr("0123456789"), Happened: ptr(time.Date(9999, 12, 31, 23, 59, 59, 999e6, time.UTC)),
			Enabled: ptr(true), Port: ptr(uint16(math.MaxUint16)), Counter: ptr(uint32(math.MaxUint32)),
			Payload: ptr(`{"a":1}`), Bits: ptr([]byte(strings.Repeat("\xff", 1000))), Long: ptr(strings.Repeat("x", 100000)),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.row
			if err := db.Table(table).Create(&want).Error; err != nil {
				t.Fatalf("Create: %v", err)
			}
			var got typeRow
			if err := open(t).Table(table).First(&got, want.ID).Error; err != nil {
				t.Fatalf("First: %v", err)
			}
			wantValue, gotValue := reflect.ValueOf(want), reflect.ValueOf(got)
			for i := 1; i < wantValue.NumField(); i++ {
				name := wantValue.Type().Field(i).Name
				if w, g := text(wantValue.Field(i)), text(gotValue.Field(i)); g != w {
					t.Errorf("%s: read %.80s (%d characters), want %.80s (%d characters)", name, g, len(g), w, len(w))
				}
				// nil in the struct is not enough: a driver that loses a value
				// gives nil too. So the server says whether the column is NULL.
				var nulls int64
				err := db.Table(table).Where("id = ?", want.ID).
					Where("`" + strings.ToLower(name) + "` IS NULL").Count(&nulls).Error
				if err != nil || (nulls == 1) != wantValue.Field(i).IsNil() {
					t.Errorf("%s: %d rows with NULL, error %v", name, nulls, err)
				}
			}
		})
	}
}

// text prints the value behind a pointer field.
func text(field reflect.Value) string {
	if field.IsNil() {
		return "NULL"
	}
	if when, ok := field.Elem().Interface().(time.Time); ok {
		return when.Format(time.RFC3339Nano)
	}
	return fmt.Sprintf("%#v", field.Elem().Interface())
}
