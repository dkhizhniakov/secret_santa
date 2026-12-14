package database

import (
	"net/url"
	"testing"

	"secret-santa/internal/config"
)

func TestBuildDSN_SpecialCharsAndParams(t *testing.T) {
	cfg := &config.Config{Env: "production", DBHost: "db.example", DBPort: "5432", DBUser: "us er", DBPassword: `p@ss w'o:rd/#?\%`, DBName: "secret_santa"}
	u, err := url.Parse(buildDSN(cfg))
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()
	if u.User.Username() != "us er" || pw != cfg.DBPassword {
		t.Fatalf("credentials not round-tripped: %q %q", u.User.Username(), pw)
	}
	if u.Host != "db.example:5432" || u.Path != "/secret_santa" {
		t.Fatalf("host/path: %q %q", u.Host, u.Path)
	}
	q := u.Query()
	if q.Get("sslmode") != "require" || q.Get("statement_timeout") != "15000" || q.Get("lock_timeout") != "5000" {
		t.Fatalf("query: %v", q)
	}
	cfg.Env = "development"
	u, _ = url.Parse(buildDSN(cfg))
	if u.Query().Get("sslmode") != "disable" {
		t.Fatal("dev sslmode must be disable")
	}
}
