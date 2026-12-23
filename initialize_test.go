package cubrid

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"
)

// pingFailDriver is a database/sql driver whose connections open fine but
// fail every ping, and which counts how many of its connections were closed.
// A pool that was closed closes its idle connections, so the count tells
// whether Initialize released the pool it opened.
type pingFailDriver struct{ closed atomic.Int32 }

func (d *pingFailDriver) Open(string) (driver.Conn, error) { return &pingFailConn{d: d}, nil }

type pingFailConn struct{ d *pingFailDriver }

func (c *pingFailConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (c *pingFailConn) Begin() (driver.Tx, error)           { return nil, errors.New("not used") }
func (c *pingFailConn) Close() error                        { c.d.closed.Add(1); return nil }
func (c *pingFailConn) Ping(context.Context) error          { return errors.New("server unreachable") }

var pingFailDriverSeq atomic.Int32

func registerPingFailDriver(t *testing.T) (name string, d *pingFailDriver) {
	t.Helper()
	d = &pingFailDriver{}
	name = "cubrid_ping_fail_" + string(rune('a'+pingFailDriverSeq.Add(1)))
	sql.Register(name, d)
	return name, d
}

// newBareHandle returns a GORM handle that has not opened any pool, so a test
// can call Initialize on it directly. gorm.Open itself closes db.ConnPool when
// Initialize fails, which would hide whether Initialize cleaned up (and would
// close a caller's pool too); calling Initialize directly shows its own
// behavior, which is what other callers of the dialector see.
func newBareHandle(t *testing.T) *gorm.DB {
	t.Helper()
	name, _ := registerPingFailDriver(t)
	db, err := gorm.Open(New(Config{DriverName: name, DSN: "unused", SkipPing: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("gorm.Open: %v", err)
	}
	return db
}

// When Initialize opens the pool itself and the ping fails, it must close
// that pool, so a caller that retries Initialize while the server is down does
// not accumulate unreleased pools.
func TestInitialize_ClosesOwnPoolWhenPingFails(t *testing.T) {
	name, d := registerPingFailDriver(t)
	db := newBareHandle(t)
	err := Dialector{Config: &Config{DriverName: name, DSN: "unused"}}.Initialize(db)
	if err == nil {
		t.Fatal("Initialize error = nil, want the ping failure")
	}
	if got := d.closed.Load(); got != 1 {
		t.Fatalf("closed connections = %d, want 1: the pool Initialize opened was not closed", got)
	}
}

// A pool the caller passed in through Config.Conn belongs to the caller;
// Initialize must leave it open when the ping fails.
func TestInitialize_LeavesCallerPoolOpenWhenPingFails(t *testing.T) {
	name, d := registerPingFailDriver(t)
	callerDB, err := sql.Open(name, "unused")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer func() { _ = callerDB.Close() }()
	db := newBareHandle(t)
	if err := (Dialector{Config: &Config{Conn: callerDB}}).Initialize(db); err == nil {
		t.Fatal("Initialize error = nil, want the ping failure")
	}
	if got := d.closed.Load(); got != 0 {
		t.Fatalf("closed connections = %d, want 0: the caller's pool was closed", got)
	}
	if err := callerDB.Ping(); err == nil || err.Error() != "server unreachable" {
		t.Fatalf("caller's pool Ping = %v, want the driver's ping error (pool still usable)", err)
	}
}
