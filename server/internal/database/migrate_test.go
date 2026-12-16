package database_test

import (
	_ "embed"
	"strings"
	"sync"
	"testing"

	"secret-santa/internal/database"
	"secret-santa/internal/models"
	"secret-santa/internal/testutil"

	"gorm.io/gorm"
)

// An existing populated schema (without the new plain indexes) must migrate cleanly and gain them.
func TestMigrate_OnPopulatedSchemaAddsIndexes(t *testing.T) {
	db := testutil.NewDB(t)
	owner := testutil.CreateUser(t, db, "o")
	g, _ := testutil.CreateGroup(t, db, owner, "")
	u2 := testutil.CreateUser(t, db, "u2")
	testutil.AddMember(t, db, g, u2, true)

	idx := []string{"idx_members_group_id", "idx_members_user_id", "idx_members_giftee_id",
		"idx_exclusions_participant_a", "idx_exclusions_participant_b", "idx_assignments_group_giver", "idx_chat_pair"}
	for _, n := range idx {
		if err := db.Exec("DROP INDEX IF EXISTS " + n).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate populated: %v", err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate is not idempotent: %v", err)
	}
	for _, n := range idx {
		var c int64
		db.Raw("SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?", n).Scan(&c)
		if c != 1 {
			t.Errorf("index %s missing after migrate", n)
		}
	}
	var members int64
	db.Raw("SELECT count(*) FROM members").Scan(&members)
	if members != 2 {
		t.Fatalf("data lost: %d", members)
	}
}

//go:embed testdata/legacy_gorm_1_25_schema.sql
var legacySchemaSQL string

func countUniqueConstraints(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	db.Raw(`SELECT count(*) FROM pg_constraint c JOIN pg_class t ON t.oid=c.conrelid
		JOIN pg_namespace ns ON ns.oid=t.relnamespace
		WHERE c.contype='u' AND ns.nspname=current_schema()`).Scan(&n)
	return n
}

// Regression: production DB created by GORM 1.25 (pg_dump of a real legacy schema, which has
// redundant users_<col>_key UNIQUE constraints next to the idx_users_<col> unique indexes). GORM 1.31
// used to fail with: DROP CONSTRAINT "uni_users_vk_id" ... does not exist.
func TestMigrate_LegacyGorm125Schema(t *testing.T) {
	db := testutil.NewEmptyDB(t)
	if err := db.Exec(legacySchemaSQL).Error; err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	if countUniqueConstraints(t, db) == 0 {
		t.Fatal("fixture does not contain the legacy unique constraints")
	}
	if err := db.Exec(`INSERT INTO users (id, email, password, name, vk_id) VALUES
		(gen_random_uuid(), 'a@x', 'p', 'a', 'vk1'), (gen_random_uuid(), 'b@x', 'p', 'b', NULL),
		(gen_random_uuid(), 'c@x', 'p', 'c', NULL)`).Error; err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := database.Migrate(db); err != nil {
			t.Fatalf("migrate run %d: %v", i+1, err)
		}
	}

	var users int64
	db.Raw("SELECT count(*) FROM users").Scan(&users)
	if users != 3 {
		t.Fatalf("data lost: %d users", users)
	}
	if n := countUniqueConstraints(t, db); n != 0 {
		t.Errorf("%d legacy unique constraints remain", n)
	}
	for _, n := range []string{"idx_users_google_id", "idx_users_telegram_id", "idx_users_vk_id",
		"idx_users_yandex_id", "idx_user_profiles_user_id", "idx_groups_invite_code"} {
		var def string
		db.Raw("SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?", n).Scan(&def)
		if !strings.Contains(def, "CREATE UNIQUE INDEX") {
			t.Errorf("%s is not a unique index: %q", n, def)
		}
	}
	for _, n := range []string{"idx_members_group_id", "idx_chat_pair", "idx_assignments_group_giver"} {
		var c int64
		db.Raw("SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?", n).Scan(&c)
		if c != 1 {
			t.Errorf("index %s missing", n)
		}
	}
	if err := db.Exec(`INSERT INTO users (id, email, password, name, vk_id) VALUES (gen_random_uuid(), 'd@x', 'p', 'd', 'vk1')`).Error; err == nil {
		t.Error("duplicate vk_id accepted")
	}
	if err := db.Exec(`INSERT INTO users (id, email, password, name) VALUES (gen_random_uuid(), 'e@x', 'p', 'e')`).Error; err != nil {
		t.Errorf("second NULL vk_id rejected: %v", err)
	}
}

func newLegacyDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := testutil.NewEmptyDB(t)
	if err := db.Exec(legacySchemaSQL).Error; err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	return db
}

func constraintExists(db *gorm.DB, name string) bool {
	var n int64
	db.Raw(`SELECT count(*) FROM pg_constraint c JOIN pg_namespace ns ON ns.oid=c.connamespace
		WHERE c.conname=? AND ns.nspname=current_schema()`, name).Scan(&n)
	return n == 1
}

func insertVK(db *gorm.DB, vk string) error {
	return db.Exec(`INSERT INTO users (id, email, password, name, vk_id) VALUES
		(gen_random_uuid(), gen_random_uuid()::text, 'p', 'n', ?)`, vk).Error
}

func TestMigrate_LegacyNotNullColumnsAllowGormCreate(t *testing.T) {
	db := newLegacyDB(t)
	if err := db.Exec(`INSERT INTO users (id, email, password, name) VALUES (gen_random_uuid(), 'a@x', 'p', 'a')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate second run: %v", err)
	}
	vk := "vk-new"
	if err := db.Create(&models.User{Name: "new", VKID: &vk}).Error; err != nil {
		t.Fatalf("create user without email/password: %v", err)
	}
	var kept int64
	db.Raw(`SELECT count(*) FROM users WHERE email = 'a@x' AND password = 'p'`).Scan(&kept)
	if kept != 1 {
		t.Errorf("legacy row data changed")
	}
	var cols int64
	db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema()
		AND table_name = 'users' AND column_name IN ('email','password')`).Scan(&cols)
	if cols != 2 {
		t.Errorf("legacy columns must not be dropped, found %d", cols)
	}
}

// A same-named but non-unique index must not be treated as cover, and the constraint must survive.
func TestMigrate_NameClashWithNonUniqueIndexFails(t *testing.T) {
	db := newLegacyDB(t)
	if err := db.Exec(`DROP INDEX idx_users_vk_id; CREATE INDEX idx_users_vk_id ON users (vk_id)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err == nil {
		t.Fatal("expected migrate to fail on index name clash")
	}
	if !constraintExists(db, "users_vk_id_key") {
		t.Fatal("constraint users_vk_id_key was dropped")
	}
	if err := insertVK(db, "dup"); err != nil {
		t.Fatal(err)
	}
	if err := insertVK(db, "dup"); err == nil {
		t.Error("duplicate vk_id accepted")
	}
}

func TestMigrate_ConstraintWithoutIndexGetsUniqueIndex(t *testing.T) {
	db := newLegacyDB(t)
	if err := db.Exec(`DROP INDEX idx_users_vk_id`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if constraintExists(db, "users_vk_id_key") {
		t.Error("constraint not dropped")
	}
	var def string
	db.Raw("SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'idx_users_vk_id'").Scan(&def)
	if !strings.Contains(def, "CREATE UNIQUE INDEX") {
		t.Errorf("idx_users_vk_id is not unique: %q", def)
	}
	if err := insertVK(db, "dup"); err != nil {
		t.Fatal(err)
	}
	if err := insertVK(db, "dup"); err == nil {
		t.Error("duplicate vk_id accepted")
	}
}

func TestMigrate_PartialUniqueIndexIsNotCover(t *testing.T) {
	db := newLegacyDB(t)
	if err := db.Exec(`DROP INDEX idx_users_vk_id;
		CREATE UNIQUE INDEX users_vk_partial ON users (vk_id) WHERE name <> 'skip'`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var def string
	db.Raw("SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'idx_users_vk_id'").Scan(&def)
	if !strings.Contains(def, "CREATE UNIQUE INDEX") || strings.Contains(def, "WHERE") {
		t.Errorf("expected full unique index, got %q", def)
	}
	if err := db.Exec(`INSERT INTO users (id, email, password, name, vk_id) VALUES (gen_random_uuid(), 'x1', 'p', 'skip', 'dup')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO users (id, email, password, name, vk_id) VALUES (gen_random_uuid(), 'x2', 'p', 'skip', 'dup')`).Error; err == nil {
		t.Error("duplicate vk_id accepted despite partial-only index")
	}
}

func TestMigrate_ForeignKeyDependencyFailsClosed(t *testing.T) {
	db := newLegacyDB(t)
	if err := db.Exec(`CREATE TABLE vk_refs (id serial PRIMARY KEY, vk text REFERENCES users(vk_id))`).Error; err != nil {
		t.Fatal(err)
	}
	err := database.Migrate(db)
	if err == nil {
		t.Fatal("expected migrate to fail with FK dependency")
	}
	if !strings.Contains(err.Error(), "users_vk_id_key") || !strings.Contains(err.Error(), "vk_refs_vk_fkey") {
		t.Errorf("error should name constraint and dependent: %v", err)
	}
	if !constraintExists(db, "users_vk_id_key") {
		t.Fatal("constraint was dropped")
	}
}

func TestMigrate_ConcurrentOnLegacySchema(t *testing.T) {
	db := newLegacyDB(t)
	const workers = 2
	errs := make([]error, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = database.Migrate(db)
		}()
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("concurrent migrate %d: %v", i, err)
		}
	}
	if n := countUniqueConstraints(t, db); n != 0 {
		t.Errorf("%d legacy unique constraints remain", n)
	}
}

// Legacy groups table (no is_local) must gain is_local boolean NOT NULL DEFAULT false, existing rows false.
func TestMigrate_LegacyGroupsGainIsLocalDefaultFalse(t *testing.T) {
	db := newLegacyDB(t)
	var has int64
	db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema()
		AND table_name = 'groups' AND column_name = 'is_local'`).Scan(&has)
	if has != 0 {
		t.Fatal("fixture unexpectedly already has is_local")
	}
	if err := db.Exec(`INSERT INTO users (id, email, password, name) VALUES (gen_random_uuid(), 'o@x', 'p', 'o')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO groups (id, name, invite_code, owner_id)
		SELECT gen_random_uuid(), 'old', 'oldcode', id FROM users WHERE email = 'o@x'`).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := database.Migrate(db); err != nil {
			t.Fatalf("migrate run %d: %v", i+1, err)
		}
	}
	var col struct {
		DataType   string
		IsNullable string
		Default    *string
	}
	db.Raw(`SELECT data_type, is_nullable, column_default AS "default" FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'groups' AND column_name = 'is_local'`).Scan(&col)
	if col.DataType != "boolean" || col.IsNullable != "NO" || col.Default == nil || *col.Default != "false" {
		t.Fatalf("is_local column wrong: %+v", col)
	}
	var g models.Group
	if err := db.First(&g, "invite_code = ?", "oldcode").Error; err != nil {
		t.Fatalf("load legacy group: %v", err)
	}
	if g.IsLocal {
		t.Fatal("existing row must have is_local=false")
	}
	owner := models.User{}
	db.First(&owner, "email = ?", "o@x")
	ng := models.Group{Name: "new", InviteCode: "newcode", OwnerID: owner.ID, IsLocal: true}
	if err := db.Create(&ng).Error; err != nil {
		t.Fatal(err)
	}
	var back models.Group
	db.First(&back, "invite_code = ?", "newcode")
	if !back.IsLocal {
		t.Fatal("is_local=true not persisted")
	}
}
