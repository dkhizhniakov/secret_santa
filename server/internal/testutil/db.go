// Package testutil holds helpers shared by DB-backed tests. It must not import
// internal/handlers (handlers' internal tests import this package).
package testutil

import (
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"secret-santa/internal/database"
	"secret-santa/internal/models"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var schemaCounter atomic.Int64

// NewDB returns a *gorm.DB bound to a fresh, isolated Postgres schema that has been migrated with
// the real database.Migrate. The test is skipped when TEST_DATABASE_URL is not set.
// TEST_DATABASE_URL is a libpq URL, e.g. postgres://postgres:test@ss-pg:5432/secret_santa_test?sslmode=disable
func NewDB(t testing.TB) *gorm.DB {
	t.Helper()
	return newDB(t, true)
}

// NewEmptyDB is like NewDB but leaves the isolated schema empty (no migration), so a test can
// build a legacy schema first.
func NewEmptyDB(t testing.TB) *gorm.DB {
	t.Helper()
	return newDB(t, false)
}

func newDB(t testing.TB, migrate bool) *gorm.DB {
	t.Helper()
	base := getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping DB-backed test")
	}

	admin, err := gorm.Open(postgres.Open(base), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	schema := fmt.Sprintf("t_%d_%d", time.Now().UnixNano(), schemaCounter.Add(1))
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create schema: %v", err)
	}

	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(30)
	if migrate {
		if err := database.Migrate(db); err != nil {
			t.Fatalf("migrate: %v", err)
		}
	}

	t.Cleanup(func() {
		sqlDB.Close()
		admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		if a, err := admin.DB(); err == nil {
			a.Close()
		}
	})
	return db
}

// CreateUser inserts a user with a unique name.
func CreateUser(t testing.TB, db *gorm.DB, name string) models.User {
	t.Helper()
	u := models.User{Name: name}
	if err := db.Create(&u).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}

// CreateGroup inserts a group owned by owner plus the owner's member row.
func CreateGroup(t testing.TB, db *gorm.DB, owner models.User, inviteCode string) (models.Group, models.Member) {
	t.Helper()
	if inviteCode == "" {
		inviteCode = strings.ReplaceAll(uuid.NewString(), "-", "")[:24]
	}
	g := models.Group{Name: "Test raffle", InviteCode: inviteCode, OwnerID: owner.ID}
	if err := db.Create(&g).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	m := AddMember(t, db, g, owner, true)
	return g, m
}

// AddMember adds a user to a group; filled=true gives the member a wishlist so that it
// counts as a filled profile (required by DrawNames).
func AddMember(t testing.TB, db *gorm.DB, g models.Group, u models.User, filled bool) models.Member {
	t.Helper()
	m := models.Member{GroupID: g.ID, UserID: u.ID}
	if filled {
		w := "socks"
		m.Wishlist = &w
	}
	if err := db.Create(&m).Error; err != nil {
		t.Fatalf("create member: %v", err)
	}
	return m
}
