package database_test

import (
	"testing"

	"secret-santa/internal/database"
	"secret-santa/internal/testutil"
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
