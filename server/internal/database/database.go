package database

import (
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"secret-santa/internal/config"
	"secret-santa/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// buildDSN builds a postgres:// URL so that special characters in the password (or any other
// field) are escaped correctly. statement_timeout/lock_timeout are sent as runtime parameters.
func buildDSN(cfg *config.Config) string {
	sslmode := "disable"
	if cfg.Env == "production" {
		sslmode = "require"
	}
	q := url.Values{}
	q.Set("sslmode", sslmode)
	q.Set("statement_timeout", "15000")
	q.Set("lock_timeout", "5000")
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.DBUser, cfg.DBPassword),
		Host:     net.JoinHostPort(cfg.DBHost, cfg.DBPort),
		Path:     "/" + cfg.DBName,
		RawQuery: q.Encode(),
	}
	return u.String()
}

func Connect(cfg *config.Config) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(buildDSN(cfg)), &gorm.Config{
		// Warn level + parameterized queries: personal data is never written to logs.
		Logger: logger.New(log.New(os.Stdout, "\r\n", log.LstdFlags), logger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			ParameterizedQueries:      true,
		}),
	})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	return db, nil
}

// Migrate brings the schema up to date. It first normalises legacy unique constraints (see
// normalizeLegacyUniqueConstraints) and then runs GORM AutoMigrate. Safe to run on every start.
func Migrate(db *gorm.DB) error {
	// Hold a session-level advisory lock on one connection for the whole migration so that
	// concurrently starting instances do not race inside AutoMigrate either. The transaction-level
	// lock taken by normalizeLegacyUniqueConstraints uses the same key and is re-entrant within
	// this session.
	return db.Connection(func(conn *gorm.DB) error {
		if err := conn.Exec(`SELECT pg_advisory_lock(?)`, migrationLockKey).Error; err != nil {
			return err
		}
		defer conn.Exec(`SELECT pg_advisory_unlock(?)`, migrationLockKey)
		if err := normalizeLegacyUniqueConstraints(conn); err != nil {
			return fmt.Errorf("normalize legacy unique constraints: %w", err)
		}
		return conn.AutoMigrate(migrationModels...)
	})
}

var migrationModels = []any{
	&models.User{},
	&models.UserProfile{},
	&models.Group{},
	&models.Member{},
	&models.Exclusion{},
	&models.Assignment{},
	&models.Message{},
}

// migrationLockKey is the pg_advisory_xact_lock key serialising the pre-migration step across
// concurrently starting instances.
const migrationLockKey int64 = 0x53414E5441_0001

// legacyNotNullColumns are columns of the users table that old versions of the model had as NOT NULL
// without a default. The model no longer has them, so inserts would fail with SQLSTATE 23502.
var legacyNotNullColumns = []string{"email", "password"}

// normalizeLegacyUniqueConstraints prepares databases created by older GORM (v1.25.x) for AutoMigrate.
//
// Old GORM, when it added a `uniqueIndex` column to an existing table, produced BOTH a unique index
// (idx_<table>_<col>) and a redundant single-column UNIQUE constraint named <table>_<col>_key.
// Newer GORM (>=1.30) sees that constraint, concludes the model field is not unique
// (field.Unique is false for uniqueIndex tags) and tries ALTER TABLE .. DROP CONSTRAINT
// uni_<table>_<col> - a name that does not exist - so AutoMigrate fails and the server exits.
//
// For every non-deferrable single-column UNIQUE constraint on a model table we make sure a valid,
// full (non-partial, non-expression, nulls-distinct) single-column unique index exists and only then
// drop the constraint. A constraint is never dropped without verified cover. If the constraint has a
// dependent (a foreign key bound to its index) we fail instead of dropping it. If an index named
// idx_<table>_<col> exists but is not a usable cover, CREATE UNIQUE INDEX fails on the name clash and
// the whole transaction rolls back.
//
// It also drops NOT NULL on the legacy users.email / users.password columns (see legacyNotNullColumns).
// No tables, columns or rows are removed or changed. The step is idempotent and serialised across
// instances with an advisory lock.
func normalizeLegacyUniqueConstraints(db *gorm.DB) error {
	tables := make([]string, 0, len(migrationModels))
	for _, m := range migrationModels {
		st := &gorm.Statement{DB: db}
		if err := st.Parse(m); err != nil {
			return err
		}
		tables = append(tables, st.Schema.Table)
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, migrationLockKey).Error; err != nil {
			return err
		}

		type legacy struct {
			Tbl     string
			Con     string
			Col     string
			Conindx int64  // oid of the index backing the constraint
			Dep     string // foreign keys bound to that index
		}
		var rows []legacy
		err := tx.Raw(`
SELECT t.relname AS tbl, c.conname AS con, a.attname AS col, c.conindid::bigint AS conindx,
       COALESCE((SELECT string_agg(f.conname, ', ' ORDER BY f.conname) FROM pg_constraint f
                 WHERE f.contype = 'f' AND f.confrelid = c.conrelid AND f.conindid = c.conindid), '') AS dep
FROM pg_constraint c
JOIN pg_class t ON t.oid = c.conrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = c.conkey[1]
WHERE c.contype = 'u' AND cardinality(c.conkey) = 1 AND NOT c.condeferrable
  AND n.nspname = current_schema() AND t.relname IN ?
ORDER BY t.relname, c.conname`, tables).Scan(&rows).Error
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Dep != "" {
				return fmt.Errorf("cannot drop legacy unique constraint %s.%s: foreign key %s depends on it",
					r.Tbl, r.Con, r.Dep)
			}
			covered, err := hasUniqueCover(tx, r.Tbl, r.Col, r.Conindx)
			if err != nil {
				return err
			}
			if !covered {
				q := fmt.Sprintf(`CREATE UNIQUE INDEX %s ON %s (%s)`,
					quoteIdent("idx_"+r.Tbl+"_"+r.Col), quoteIdent(r.Tbl), quoteIdent(r.Col))
				if err := tx.Exec(q).Error; err != nil {
					return fmt.Errorf("create unique index for %s.%s: %w", r.Tbl, r.Con, err)
				}
				covered, err = hasUniqueCover(tx, r.Tbl, r.Col, r.Conindx)
				if err != nil {
					return err
				}
				if !covered {
					return fmt.Errorf("no valid unique index covers %s.%s after creating it; refusing to drop constraint %s",
						r.Tbl, r.Col, r.Con)
				}
			}
			q := fmt.Sprintf(`ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s`, quoteIdent(r.Tbl), quoteIdent(r.Con))
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
			log.Printf("migrate: replaced legacy unique constraint %s.%s with unique index", r.Tbl, r.Con)
		}

		for _, col := range legacyNotNullColumns {
			var notNull bool
			if err := tx.Raw(`
SELECT EXISTS (
  SELECT 1 FROM pg_attribute a
  JOIN pg_class t ON t.oid = a.attrelid
  JOIN pg_namespace n ON n.oid = t.relnamespace
  WHERE n.nspname = current_schema() AND t.relname = 'users' AND a.attname = ?
    AND a.attnum > 0 AND NOT a.attisdropped AND a.attnotnull)`, col).Scan(&notNull).Error; err != nil {
				return err
			}
			if !notNull {
				continue
			}
			q := fmt.Sprintf(`ALTER TABLE %s ALTER COLUMN %s DROP NOT NULL`, quoteIdent("users"), quoteIdent(col))
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
			log.Printf("migrate: dropped NOT NULL on legacy column users.%s", col)
		}
		return nil
	})
}

// hasUniqueCover reports whether table.col has a valid, full, single-column, nulls-distinct unique
// index other than the one identified by excludeIdx (the index backing the constraint being replaced).
func hasUniqueCover(tx *gorm.DB, table, col string, excludeIdx int64) (bool, error) {
	var ok bool
	err := tx.Raw(`
SELECT EXISTS (
  SELECT 1 FROM pg_index i
  JOIN pg_class t ON t.oid = i.indrelid
  JOIN pg_namespace n ON n.oid = t.relnamespace
  JOIN pg_attribute a ON a.attrelid = t.oid AND a.attname = ?
  WHERE n.nspname = current_schema() AND t.relname = ?
    AND i.indisunique AND i.indisvalid AND i.indisready AND NOT i.indnullsnotdistinct
    AND NOT i.indisprimary AND i.indnatts = 1 AND i.indkey[0] = a.attnum
    AND i.indpred IS NULL AND i.indexprs IS NULL
    AND i.indexrelid <> ?::oid)`, col, table, excludeIdx).Scan(&ok).Error
	return ok, err
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
