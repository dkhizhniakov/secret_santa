package handlers

import (
	"encoding/json"
	"strings"
	"testing"

	"secret-santa/internal/models"
	"secret-santa/internal/testutil"
)

func strp(s string) *string { return &s }

func TestIsProfileFilled(t *testing.T) {
	fullAddr := func(m *models.Member) {
		m.AddressLine1, m.City, m.Country = strp("Main st 1"), strp("Madrid"), strp("ES")
	}
	wish := func(m *models.Member) { m.Wishlist = strp("socks") }
	partialAddr := func(m *models.Member) { m.AddressLine1, m.City = strp("Main st 1"), strp("Madrid") }
	emptyStrings := func(m *models.Member) {
		m.AddressLine1, m.City, m.Country, m.Wishlist = strp(""), strp(""), strp(""), strp("")
	}
	both := func(m *models.Member) { fullAddr(m); wish(m) }

	cases := []struct {
		name    string
		fill    func(*models.Member)
		isLocal bool
		want    bool
	}{
		{"non-local address", fullAddr, false, true},
		{"non-local wishlist", wish, false, true},
		{"non-local both", both, false, true},
		{"non-local empty", nil, false, false},
		{"non-local empty strings", emptyStrings, false, false},
		{"non-local partial address", partialAddr, false, false},
		{"local address", fullAddr, true, true},
		{"local wishlist", wish, true, true},
		{"local empty", nil, true, true},
		{"local empty strings", emptyStrings, true, true},
		{"local partial address", partialAddr, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var m models.Member
			if tc.fill != nil {
				tc.fill(&m)
			}
			if got := isProfileFilled(m, tc.isLocal); got != tc.want {
				t.Fatalf("isProfileFilled(local=%v) = %v, want %v", tc.isLocal, got, tc.want)
			}
		})
	}
}

func TestDB_CreateRaffle_IsLocal(t *testing.T) {
	e := newEnv(t)
	u := e.user("u")

	create := func(body map[string]any) RaffleResponse {
		t.Helper()
		w := e.do(&u, "POST", "/api/raffles", body)
		if w.Code != 201 {
			t.Fatalf("create %v: %d %s", body, w.Code, w.Body)
		}
		var r RaffleResponse
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}

	local := create(map[string]any{"name": "local", "isLocal": true})
	if !local.IsLocal {
		t.Fatal("create response: isLocal should be true")
	}
	def := create(map[string]any{"name": "default"})
	if def.IsLocal {
		t.Fatal("create response: isLocal should default to false")
	}
	explicit := create(map[string]any{"name": "explicit", "isLocal": false})
	if explicit.IsLocal {
		t.Fatal("create response: isLocal=false must stay false")
	}

	// persisted and returned by GET /raffles/:id and the list
	for id, want := range map[string]bool{local.ID: true, def.ID: false} {
		var g models.Group
		if err := e.db.First(&g, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		if g.IsLocal != want {
			t.Fatalf("db is_local for %s = %v, want %v", id, g.IsLocal, want)
		}
		w := e.do(&u, "GET", "/api/raffles/"+id, nil)
		var r RaffleResponse
		json.Unmarshal(w.Body.Bytes(), &r)
		if w.Code != 200 || r.IsLocal != want {
			t.Fatalf("GET %s: %d isLocal=%v want %v", id, w.Code, r.IsLocal, want)
		}
	}
	w := e.do(&u, "GET", "/api/raffles", nil)
	var list []RaffleResponse
	json.Unmarshal(w.Body.Bytes(), &list)
	seen := map[string]bool{}
	for _, r := range list {
		seen[r.ID] = r.IsLocal
	}
	if len(list) != 3 || !seen[local.ID] || seen[def.ID] {
		t.Fatalf("list isLocal flags wrong: %v", seen)
	}
	if !strings.Contains(e.do(&u, "GET", "/api/raffles/"+local.ID, nil).Body.String(), `"isLocal":true`) {
		t.Fatal("JSON key isLocal missing")
	}
}

// addEmptyMembers adds n members with empty profiles to g.
func (e *itEnv) addEmptyMembers(g models.Group, n int) {
	for i := 0; i < n; i++ {
		testutil.AddMember(e.t, e.db, g, e.user("empty"), false)
	}
}

func (e *itEnv) createRaffleVia(owner *models.User, isLocal bool) models.Group {
	e.t.Helper()
	w := e.do(owner, "POST", "/api/raffles", map[string]any{"name": "r", "isLocal": isLocal})
	if w.Code != 201 {
		e.t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var r RaffleResponse
	json.Unmarshal(w.Body.Bytes(), &r)
	var g models.Group
	if err := e.db.First(&g, "id = ?", r.ID).Error; err != nil {
		e.t.Fatal(err)
	}
	return g
}

func TestDB_DrawNames_LocalRaffleIgnoresEmptyProfiles(t *testing.T) {
	e := newEnv(t)
	owner := e.user("owner")
	g := e.createRaffleVia(&owner, true)
	e.addEmptyMembers(g, 2) // owner (created by handler, empty profile) + 2 empty = 3
	path := "/api/raffles/" + g.ID.String() + "/draw"

	w := e.do(&owner, "POST", path, nil)
	if w.Code != 200 {
		t.Fatalf("local draw with empty profiles: %d %s", w.Code, w.Body)
	}
	var gr models.Group
	e.db.First(&gr, g.ID)
	if !gr.IsDrawn {
		t.Fatal("group should be drawn")
	}
	if n := e.count(&models.Member{}, "group_id = ? AND giftee_id IS NOT NULL", g.ID); n != 3 {
		t.Fatalf("members with giftee = %d, want 3", n)
	}
}

func TestDB_DrawNames_NonLocalEmptyProfilesRejected(t *testing.T) {
	e := newEnv(t)
	owner := e.user("owner")
	g := e.createRaffleVia(&owner, false)
	e.addEmptyMembers(g, 2)
	path := "/api/raffles/" + g.ID.String() + "/draw"

	w := e.do(&owner, "POST", path, nil)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "All participants must fill their profiles before drawing") {
		t.Fatalf("non-local empty profiles: %d %s", w.Code, w.Body)
	}
	var gr models.Group
	e.db.First(&gr, g.ID)
	if gr.IsDrawn {
		t.Fatal("rejected draw must not set IsDrawn")
	}
}

func TestDB_DrawNames_LocalStillNeedsThreeMembers(t *testing.T) {
	e := newEnv(t)
	owner := e.user("owner")
	g := e.createRaffleVia(&owner, true)
	e.addEmptyMembers(g, 1) // 2 members total
	path := "/api/raffles/" + g.ID.String() + "/draw"

	w := e.do(&owner, "POST", path, nil)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "at least 3") {
		t.Fatalf("local with 2 members: %d %s", w.Code, w.Body)
	}
}

func TestDB_RaffleResponse_LocalMembersReportFilled(t *testing.T) {
	e := newEnv(t)
	owner := e.user("owner")
	local := e.createRaffleVia(&owner, true)
	normal := e.createRaffleVia(&owner, false)
	for g, want := range map[string]bool{local.ID.String(): true, normal.ID.String(): false} {
		w := e.do(&owner, "GET", "/api/raffles/"+g, nil)
		var r RaffleResponse
		json.Unmarshal(w.Body.Bytes(), &r)
		if len(r.Members) != 1 || r.Members[0].IsProfileFilled != want {
			t.Fatalf("raffle %s: members=%+v want isProfileFilled=%v", g, r.Members, want)
		}
	}
}

func (e *itEnv) seedGlobalProfile(u models.User) {
	e.t.Helper()
	p := models.UserProfile{
		UserID: u.ID, Phone: strp("+34600111222"), About: strp("about"),
		AddressLine1: strp("Main st 1"), AddressLine2: strp("2B"), City: strp("Madrid"),
		Region: strp("MD"), PostalCode: strp("28001"), Country: strp("ES"),
		AddressLine1En: strp("Main st 1"), AddressLine2En: strp("2B"), CityEn: strp("Madrid"), RegionEn: strp("MD"),
		Wishlist: strp("socks"), AntiWishlist: strp("candles"),
	}
	if err := e.db.Create(&p).Error; err != nil {
		e.t.Fatal(err)
	}
}

func assertNoContact(t *testing.T, label string, m models.Member) {
	t.Helper()
	for name, v := range map[string]*string{
		"phone": m.Phone, "address_line1": m.AddressLine1, "address_line2": m.AddressLine2, "city": m.City,
		"region": m.Region, "postal_code": m.PostalCode, "country": m.Country,
		"address_line1_en": m.AddressLine1En, "address_line2_en": m.AddressLine2En,
		"city_en": m.CityEn, "region_en": m.RegionEn,
	} {
		if v != nil {
			t.Fatalf("%s: %s should be nil, got %q", label, name, *v)
		}
	}
}

func TestDB_JoinRaffle_LocalDoesNotCopyContactDetails(t *testing.T) {
	e := newEnv(t)
	owner := e.user("owner")
	joiner := e.user("joiner")
	e.seedGlobalProfile(joiner)

	local := e.createRaffleVia(&owner, true)
	if w := e.do(&joiner, "POST", "/api/raffles/"+local.ID.String()+"/join", nil); w.Code != 200 {
		t.Fatalf("join local: %d %s", w.Code, w.Body)
	}
	var m models.Member
	if err := e.db.First(&m, "group_id = ? AND user_id = ?", local.ID, joiner.ID).Error; err != nil {
		t.Fatal(err)
	}
	assertNoContact(t, "local join", m)
	if m.Wishlist == nil || *m.Wishlist != "socks" || m.AntiWishlist == nil || *m.AntiWishlist != "candles" || m.About == nil || *m.About != "about" {
		t.Fatalf("local join should keep about/wishlist/anti: %+v", m)
	}

	normal := e.createRaffleVia(&owner, false)
	if w := e.do(&joiner, "POST", "/api/raffles/"+normal.ID.String()+"/join", nil); w.Code != 200 {
		t.Fatalf("join normal: %d %s", w.Code, w.Body)
	}
	var n models.Member
	e.db.First(&n, "group_id = ? AND user_id = ?", normal.ID, joiner.ID)
	if n.Phone == nil || *n.Phone != "+34600111222" || n.City == nil || *n.City != "Madrid" || n.CityEn == nil || n.PostalCode == nil {
		t.Fatalf("non-local join must copy contact details: %+v", n)
	}
}

func TestDB_UpdateMyProfile_LocalStoresNoContactDetails(t *testing.T) {
	e := newEnv(t)
	owner := e.user("owner")
	local := e.createRaffleVia(&owner, true)
	normal := e.createRaffleVia(&owner, false)
	body := map[string]any{
		"phone": "+34600111222", "address_line1": "Main st 1", "address_line2": "2B", "city": "Madrid",
		"region": "MD", "postal_code": "28001", "country": "ES",
		"address_line1_en": "Main st 1", "city_en": "Madrid", "region_en": "MD", "address_line2_en": "2B",
		"wishlist": "socks",
	}
	// pre-existing leaked data gets cleared on next save
	e.db.Model(&models.Member{}).Where("group_id = ?", local.ID).Update("phone", "+1")

	if w := e.do(&owner, "PUT", "/api/raffles/"+local.ID.String()+"/my-profile", body); w.Code != 200 {
		t.Fatalf("update local: %d %s", w.Code, w.Body)
	}
	var m models.Member
	e.db.First(&m, "group_id = ? AND user_id = ?", local.ID, owner.ID)
	assertNoContact(t, "local update", m)
	if m.Wishlist == nil || *m.Wishlist != "socks" {
		t.Fatalf("wishlist lost: %+v", m.Wishlist)
	}

	if w := e.do(&owner, "PUT", "/api/raffles/"+normal.ID.String()+"/my-profile", body); w.Code != 200 {
		t.Fatalf("update normal: %d %s", w.Code, w.Body)
	}
	var n models.Member
	e.db.First(&n, "group_id = ? AND user_id = ?", normal.ID, owner.ID)
	if n.Phone == nil || *n.Phone != "+34600111222" || n.City == nil || *n.City != "Madrid" {
		t.Fatalf("non-local update must store contact details: %+v", n)
	}
}

func TestDB_GetMyGiftee_LocalHidesContactDetails(t *testing.T) {
	e := newEnv(t)
	for _, isLocal := range []bool{true, false} {
		owner := e.user("owner")
		giftee := e.user("giftee")
		g := e.createRaffleVia(&owner, isLocal)
		gm := testutil.AddMember(t, e.db, g, giftee, false)
		e.db.Model(&gm).Updates(map[string]any{
			"phone": "+34600111222", "address_line1": "Main st 1", "city": "Madrid", "country": "ES",
			"city_en": "Madrid", "postal_code": "28001", "wishlist": "socks",
		})
		var om models.Member
		e.db.First(&om, "group_id = ? AND user_id = ?", g.ID, owner.ID)
		e.db.Model(&om).Update("giftee_id", gm.ID)
		e.db.Model(&models.Group{}).Where("id = ?", g.ID).Update("is_drawn", true)

		w := e.do(&owner, "GET", "/api/raffles/"+g.ID.String()+"/my-giftee", nil)
		if w.Code != 200 {
			t.Fatalf("local=%v: %d %s", isLocal, w.Code, w.Body)
		}
		var r GifteeResponse
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if r.IsLocal != isLocal {
			t.Fatalf("isLocal = %v, want %v", r.IsLocal, isLocal)
		}
		if r.Wishlist == nil || *r.Wishlist != "socks" {
			t.Fatalf("wishlist missing: %s", w.Body)
		}
		if isLocal {
			if r.Phone != nil || r.AddressLine1 != nil || r.City != nil || r.Country != nil || r.CityEn != nil || r.PostalCode != nil {
				t.Fatalf("local giftee leaked contact details: %s", w.Body)
			}
		} else if r.Phone == nil || r.City == nil || r.AddressLine1 == nil {
			t.Fatalf("non-local giftee must include contact details: %s", w.Body)
		}
	}
}
