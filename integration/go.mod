// Live tests against a CUBRID server. A separate module so the driver is a
// test dependency only and does not reach users of the dialector.
module github.com/cubrid-lab/gorm-cubrid/integration

go 1.21

require (
	github.com/cubrid-lab/cubrid-go v0.3.0
	github.com/cubrid-lab/gorm-cubrid v0.0.0
	gorm.io/gorm v1.31.2
)

require (
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	golang.org/x/text v0.20.0 // indirect
)

replace github.com/cubrid-lab/gorm-cubrid => ../
