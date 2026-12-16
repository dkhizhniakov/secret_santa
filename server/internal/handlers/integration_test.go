package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"secret-santa/internal/config"
	"secret-santa/internal/middleware"
	"secret-santa/internal/models"
	"secret-santa/internal/testutil"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// These tests need Postgres: set TEST_DATABASE_URL (they are skipped otherwise).

const itJWTSecret = "integration-test-secret-0123456789abcdef"

type itEnv struct {
	t   *testing.T
	db  *gorm.DB
	h   *Handler
	hub *Hub
	r   *gin.Engine
}

func newEnv(t *testing.T) *itEnv {
	t.Helper()
	db := testutil.NewDB(t)
	cfg := &config.Config{Env: "development", S3Bucket: "bkt", AWSRegion: "eu-south-2", JWTSecret: itJWTSecret, EncryptionKey: bytes32(), CorsOrigins: []string{"http://localhost:3000"}}
	hub := NewHub(db, cfg.EncryptionKey)
	go hub.Run()
	h := New(db, cfg, nil, hub)

	r := gin.New()
	api := r.Group("/api")
	p := api.Group("")
	p.Use(middleware.Auth(cfg.JWTSecret))
	p.GET("/raffles", h.GetRaffles)
	p.POST("/raffles", h.CreateRaffle)
	p.GET("/raffles/:id", h.GetRaffle)
	p.DELETE("/raffles/:id", h.DeleteRaffle)
	p.POST("/raffles/:id/join", h.JoinRaffle)
	p.POST("/raffles/:id/draw", h.DrawNames)
	p.GET("/raffles/:id/my-assignment", h.GetMyAssignment)
	p.GET("/raffles/:id/my-giftee", h.GetMyGiftee)
	p.PUT("/raffles/:id/my-profile", h.UpdateMyProfile)
	p.GET("/profile", h.GetProfile)
	p.PUT("/profile", h.UpdateProfile)
	p.DELETE("/raffles/:id/members/:memberId", h.RemoveMember)
	api.GET("/raffles/:id/chat/ws", h.HandleWebSocket)
	return &itEnv{t: t, db: db, h: h, hub: hub, r: r}
}

func bytes32() []byte { return bytes.Repeat([]byte{3}, 32) }

func (e *itEnv) user(name string) models.User { return testutil.CreateUser(e.t, e.db, name) }

func (e *itEnv) token(u models.User) string {
	tok, err := e.h.generateToken(&u)
	if err != nil {
		e.t.Fatal(err)
	}
	return tok
}

func (e *itEnv) do(u *models.User, method, path string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	if u != nil {
		req.Header.Set("Authorization", "Bearer "+e.token(*u))
	}
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	return w
}

// raffleWithMembers creates an owner + n-1 additional filled members.
func (e *itEnv) raffleWithMembers(n int) (models.Group, []models.User, []models.Member) {
	owner := e.user("owner")
	g, om := testutil.CreateGroup(e.t, e.db, owner, "")
	users := []models.User{owner}
	members := []models.Member{om}
	for i := 1; i < n; i++ {
		u := e.user(fmt.Sprintf("user%d", i))
		users = append(users, u)
		members = append(members, testutil.AddMember(e.t, e.db, g, u, true))
	}
	return g, users, members
}

func (e *itEnv) count(model any, where string, args ...any) int64 {
	var n int64
	if err := e.db.Model(model).Where(where, args...).Count(&n).Error; err != nil {
		e.t.Fatal(err)
	}
	return n
}

// ---------------- DrawNames ----------------

func TestDB_DrawNames_OwnerOnlyAndPreconditions(t *testing.T) {
	e := newEnv(t)
	g, users, _ := e.raffleWithMembers(4)
	path := "/api/raffles/" + g.ID.String() + "/draw"

	if w := e.do(&users[1], "POST", path, nil); w.Code != 403 {
		t.Fatalf("non-owner member: %d %s", w.Code, w.Body)
	}
	outsider := e.user("outsider")
	if w := e.do(&outsider, "POST", path, nil); w.Code != 403 {
		t.Fatalf("outsider: %d", w.Code)
	}
	if w := e.do(nil, "POST", path, nil); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	if w := e.do(&users[0], "POST", "/api/raffles/"+uuid.NewString()+"/draw", nil); w.Code != 404 {
		t.Fatalf("unknown raffle: %d", w.Code)
	}
	if w := e.do(&users[0], "POST", "/api/raffles/not-a-uuid/draw", nil); w.Code != 400 {
		t.Fatalf("bad id: %d", w.Code)
	}
	var gr models.Group
	e.db.First(&gr, g.ID)
	if gr.IsDrawn {
		t.Fatal("failed attempts must not set IsDrawn")
	}
}

func TestDB_DrawNames_MinMembersAndProfiles(t *testing.T) {
	e := newEnv(t)
	g, users, _ := e.raffleWithMembers(2)
	path := "/api/raffles/" + g.ID.String() + "/draw"
	if w := e.do(&users[0], "POST", path, nil); w.Code != 400 || !strings.Contains(w.Body.String(), "at least 3") {
		t.Fatalf("2 members: %d %s", w.Code, w.Body)
	}
	// third member without a filled profile
	u3 := e.user("empty")
	testutil.AddMember(t, e.db, g, u3, false)
	if w := e.do(&users[0], "POST", path, nil); w.Code != 400 || !strings.Contains(w.Body.String(), "profiles") {
		t.Fatalf("unfilled profile: %d %s", w.Code, w.Body)
	}
}

func TestDB_DrawNames_SuccessConsistentAndRespectsExclusions(t *testing.T) {
	e := newEnv(t)
	g, users, members := e.raffleWithMembers(6)
	// pairs 0-1, 2-3, 4-5 may not give to each other
	for i := 0; i < 6; i += 2 {
		if err := e.db.Create(&models.Exclusion{GroupID: g.ID, ParticipantA: members[i].ID, ParticipantB: members[i+1].ID}).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := e.do(&users[0], "POST", "/api/raffles/"+g.ID.String()+"/draw", nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	e.assertDrawConsistent(g.ID, 6, members, users)

	// excluded pairs respected in both directions
	var ms []models.Member
	e.db.Where("group_id = ?", g.ID).Find(&ms)
	giftee := map[uuid.UUID]uuid.UUID{}
	for _, m := range ms {
		giftee[m.ID] = *m.GifteeID
	}
	for i := 0; i < 6; i += 2 {
		a, b := members[i].ID, members[i+1].ID
		if giftee[a] == b || giftee[b] == a {
			t.Fatalf("exclusion violated between %s and %s", a, b)
		}
	}

	// second draw refused, assignments untouched
	before := giftee
	if w := e.do(&users[0], "POST", "/api/raffles/"+g.ID.String()+"/draw", nil); w.Code != 400 {
		t.Fatalf("redraw: %d", w.Code)
	}
	var after []models.Member
	e.db.Where("group_id = ?", g.ID).Find(&after)
	for _, m := range after {
		if before[m.ID] != *m.GifteeID {
			t.Fatal("redraw changed assignments")
		}
	}
}

func (e *itEnv) assertDrawConsistent(gid uuid.UUID, n int, members []models.Member, users []models.User) {
	e.t.Helper()
	var g models.Group
	e.db.First(&g, gid)
	if !g.IsDrawn {
		e.t.Fatal("IsDrawn not set")
	}
	var ms []models.Member
	e.db.Where("group_id = ?", gid).Find(&ms)
	var as []models.Assignment
	e.db.Where("group_id = ?", gid).Find(&as)
	if len(ms) != n || len(as) != n {
		e.t.Fatalf("members=%d assignments=%d want %d", len(ms), len(as), n)
	}
	userOf := map[uuid.UUID]uuid.UUID{}
	for _, m := range ms {
		userOf[m.ID] = m.UserID
	}
	asByGiver := map[uuid.UUID]uuid.UUID{}
	receivers := map[uuid.UUID]int{}
	for _, a := range as {
		if _, dup := asByGiver[a.GiverID]; dup {
			e.t.Fatalf("giver %s has two assignment rows", a.GiverID)
		}
		asByGiver[a.GiverID] = a.ReceiverID
		receivers[a.ReceiverID]++
		if a.GiverID == a.ReceiverID {
			e.t.Fatal("self assignment row")
		}
	}
	seenGiftee := map[uuid.UUID]int{}
	for _, m := range ms {
		if m.GifteeID == nil {
			e.t.Fatalf("member %s has no giftee", m.ID)
		}
		if *m.GifteeID == m.ID {
			e.t.Fatal("member is own giftee")
		}
		seenGiftee[*m.GifteeID]++
		if asByGiver[m.UserID] != userOf[*m.GifteeID] {
			e.t.Fatalf("Member.GifteeID and Assignment disagree for %s", m.ID)
		}
	}
	for _, m := range ms {
		if seenGiftee[m.ID] != 1 || receivers[m.UserID] != 1 {
			e.t.Fatalf("member %s receives %d (members) / %d (assignments)", m.ID, seenGiftee[m.ID], receivers[m.UserID])
		}
	}
}

func TestDB_DrawNames_ImpossibleExclusions(t *testing.T) {
	e := newEnv(t)
	g, users, members := e.raffleWithMembers(3)
	// triangle fully excluded
	for _, p := range [][2]int{{0, 1}, {1, 2}, {0, 2}} {
		e.db.Create(&models.Exclusion{GroupID: g.ID, ParticipantA: members[p[0]].ID, ParticipantB: members[p[1]].ID})
	}
	w := e.do(&users[0], "POST", "/api/raffles/"+g.ID.String()+"/draw", nil)
	if w.Code != 400 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var gr models.Group
	e.db.First(&gr, g.ID)
	if gr.IsDrawn || e.count(&models.Assignment{}, "group_id = ?", g.ID) != 0 || e.count(&models.Member{}, "group_id = ? AND giftee_id IS NOT NULL", g.ID) != 0 {
		t.Fatal("failed draw left partial state")
	}
}

func TestDB_DrawNames_ConcurrentDoubleDraw(t *testing.T) {
	e := newEnv(t)
	for round := 0; round < 8; round++ {
		g, users, members := e.raffleWithMembers(8)
		path := "/api/raffles/" + g.ID.String() + "/draw"

		start := make(chan struct{})
		codes := make([]int, 4)
		var wg sync.WaitGroup
		for i := range codes {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				codes[i] = e.do(&users[0], "POST", path, nil).Code
			}(i)
		}
		close(start)
		wg.Wait()

		ok, bad := 0, 0
		for _, c := range codes {
			switch c {
			case 200:
				ok++
			case 400:
				bad++
			default:
				t.Fatalf("round %d unexpected status %d (codes %v)", round, c, codes)
			}
		}
		if ok != 1 || bad != len(codes)-1 {
			t.Fatalf("round %d: want exactly one success, got %v", round, codes)
		}
		e.assertDrawConsistent(g.ID, 8, members, users)
	}
}

// ---------------- JoinRaffle ----------------

func TestDB_Join_ConcurrentDoubleJoin(t *testing.T) {
	e := newEnv(t)
	owner := e.user("owner")
	g, _ := testutil.CreateGroup(t, e.db, owner, "")
	joiner := e.user("joiner")
	path := "/api/raffles/" + g.InviteCode + "/join"

	start := make(chan struct{})
	codes := make([]int, 8)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			codes[i] = e.do(&joiner, "POST", path, nil).Code
		}(i)
	}
	close(start)
	wg.Wait()
	ok, conflict := 0, 0
	for _, c := range codes {
		if c == 200 {
			ok++
		} else if c == 409 {
			conflict++
		} else {
			t.Fatalf("unexpected status in %v", codes)
		}
	}
	if ok != 1 || conflict != len(codes)-1 {
		t.Fatalf("codes %v", codes)
	}
	if n := e.count(&models.Member{}, "group_id = ? AND user_id = ?", g.ID, joiner.ID); n != 1 {
		t.Fatalf("%d memberships", n)
	}
}

func TestDB_Join_CodesAndErrors(t *testing.T) {
	e := newEnv(t)
	owner := e.user("owner")

	// create via API: new 24-char hex code, owner becomes a member
	w := e.do(&owner, "POST", "/api/raffles", map[string]any{"name": "Office party", "budget": "20", "eventDate": "2030-12-24"})
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var created RaffleResponse
	json.Unmarshal(w.Body.Bytes(), &created)
	if len(created.InviteCode) != 24 || len(created.Members) != 1 || !created.IsOwner {
		t.Fatalf("bad create response: %+v", created)
	}
	a, b := e.user("a"), e.user("b")
	if w := e.do(&a, "POST", "/api/raffles/"+created.InviteCode+"/join", nil); w.Code != 200 {
		t.Fatalf("join by new code: %d %s", w.Code, w.Body)
	}
	if w := e.do(&b, "POST", "/api/raffles/"+created.ID+"/join", nil); w.Code != 200 {
		t.Fatalf("join by uuid: %d %s", w.Code, w.Body)
	}

	// legacy 8-char code
	legacy, _ := testutil.CreateGroup(t, e.db, owner, "deadbeef")
	c := e.user("c")
	if w := e.do(&c, "POST", "/api/raffles/deadbeef/join", nil); w.Code != 200 {
		t.Fatalf("legacy code: %d %s", w.Code, w.Body)
	}
	if e.count(&models.Member{}, "group_id = ?", legacy.ID) != 2 {
		t.Fatal("legacy join did not add member")
	}
	// rejoin => 409
	if w := e.do(&c, "POST", "/api/raffles/deadbeef/join", nil); w.Code != 409 {
		t.Fatalf("rejoin: %d", w.Code)
	}
	// unknown / overlong
	if w := e.do(&c, "POST", "/api/raffles/nosuchcode/join", nil); w.Code != 404 {
		t.Fatalf("unknown: %d", w.Code)
	}
	if w := e.do(&c, "POST", "/api/raffles/"+strings.Repeat("a", 65)+"/join", nil); w.Code != 404 {
		t.Fatalf("overlong: %d", w.Code)
	}
	// SQL-ish junk is just an unknown code
	if w := e.do(&c, "POST", "/api/raffles/"+"x'%20OR%201=1--/join", nil); w.Code != 404 {
		t.Fatalf("junk: %d", w.Code)
	}
}

func TestDB_Join_AfterDrawRejected(t *testing.T) {
	e := newEnv(t)
	g, users, _ := e.raffleWithMembers(3)
	if w := e.do(&users[0], "POST", "/api/raffles/"+g.ID.String()+"/draw", nil); w.Code != 200 {
		t.Fatalf("draw: %d %s", w.Code, w.Body)
	}
	late := e.user("late")
	if w := e.do(&late, "POST", "/api/raffles/"+g.InviteCode+"/join", nil); w.Code != 400 {
		t.Fatalf("late join: %d", w.Code)
	}
}

func TestDB_Join_ConcurrentJoinAndDraw(t *testing.T) {
	// A join racing with a draw must never produce a drawn raffle with a member left out: either the
	// join lands first (the newcomer has no profile, so the draw is refused and nothing is drawn) or
	// the draw commits first (and the join is refused).
	e := newEnv(t)
	for round := 0; round < 8; round++ {
		g, users, _ := e.raffleWithMembers(4)
		late := e.user("late")
		start := make(chan struct{})
		var wg sync.WaitGroup
		var joinCode, drawCode int
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			drawCode = e.do(&users[0], "POST", "/api/raffles/"+g.ID.String()+"/draw", nil).Code
		}()
		go func() {
			defer wg.Done()
			<-start
			joinCode = e.do(&late, "POST", "/api/raffles/"+g.InviteCode+"/join", nil).Code
		}()
		close(start)
		wg.Wait()

		var gr models.Group
		e.db.First(&gr, g.ID)
		var ms []models.Member
		e.db.Where("group_id = ?", g.ID).Find(&ms)
		nAssign := e.count(&models.Assignment{}, "group_id = ?", g.ID)
		if gr.IsDrawn {
			if drawCode != 200 || joinCode != 400 || len(ms) != 4 || int(nAssign) != 4 {
				t.Fatalf("round %d: drawn but draw=%d join=%d members=%d assignments=%d", round, drawCode, joinCode, len(ms), nAssign)
			}
		} else {
			if drawCode != 400 || joinCode != 200 || nAssign != 0 {
				t.Fatalf("round %d: not drawn but draw=%d join=%d assignments=%d", round, drawCode, joinCode, nAssign)
			}
		}
	}
}

// ---------------- RemoveMember / DeleteRaffle ----------------

func TestDB_RemoveMember(t *testing.T) {
	e := newEnv(t)
	g, users, members := e.raffleWithMembers(5)
	// exclusions involving member 3
	e.db.Create(&models.Exclusion{GroupID: g.ID, ParticipantA: members[3].ID, ParticipantB: members[1].ID})
	e.db.Create(&models.Exclusion{GroupID: g.ID, ParticipantA: members[2].ID, ParticipantB: members[3].ID})
	e.db.Create(&models.Exclusion{GroupID: g.ID, ParticipantA: members[1].ID, ParticipantB: members[2].ID})
	p := func(m models.Member) string { return "/api/raffles/" + g.ID.String() + "/members/" + m.ID.String() }

	if w := e.do(&users[1], "DELETE", p(members[3]), nil); w.Code != 403 {
		t.Fatalf("non-owner: %d", w.Code)
	}
	if w := e.do(&users[3], "DELETE", p(members[3]), nil); w.Code != 403 {
		t.Fatalf("self removal by member is not allowed via this endpoint: %d", w.Code)
	}
	if w := e.do(&users[0], "DELETE", p(members[0]), nil); w.Code != 400 {
		t.Fatalf("owner removal: %d", w.Code)
	}
	if w := e.do(&users[0], "DELETE", "/api/raffles/"+g.ID.String()+"/members/"+uuid.NewString(), nil); w.Code != 404 {
		t.Fatalf("unknown member: %d", w.Code)
	}
	// member of another raffle cannot be removed through this one
	g2, _, m2 := e.raffleWithMembers(2)
	_ = g2
	if w := e.do(&users[0], "DELETE", p(m2[1]), nil); w.Code != 404 {
		t.Fatalf("cross-group removal: %d", w.Code)
	}
	if e.count(&models.Member{}, "id = ?", m2[1].ID) != 1 {
		t.Fatal("cross-group member was deleted")
	}

	if w := e.do(&users[0], "DELETE", p(members[3]), nil); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if e.count(&models.Member{}, "id = ?", members[3].ID) != 0 {
		t.Fatal("member still present")
	}
	if n := e.count(&models.Exclusion{}, "group_id = ?", g.ID); n != 1 {
		t.Fatalf("exclusions left: %d (want only the unrelated one)", n)
	}

	// blocked after draw
	if w := e.do(&users[0], "POST", "/api/raffles/"+g.ID.String()+"/draw", nil); w.Code != 200 {
		t.Fatalf("draw: %d %s", w.Code, w.Body)
	}
	if w := e.do(&users[0], "DELETE", p(members[4]), nil); w.Code != 400 {
		t.Fatalf("after draw: %d", w.Code)
	}
	if e.count(&models.Member{}, "id = ?", members[4].ID) != 1 {
		t.Fatal("member removed after draw")
	}
}

func TestDB_DeleteRaffle(t *testing.T) {
	e := newEnv(t)
	g, users, members := e.raffleWithMembers(4)
	e.db.Create(&models.Exclusion{GroupID: g.ID, ParticipantA: members[1].ID, ParticipantB: members[2].ID})
	if w := e.do(&users[0], "POST", "/api/raffles/"+g.ID.String()+"/draw", nil); w.Code != 200 {
		t.Fatalf("draw: %d %s", w.Code, w.Body)
	}
	e.db.Create(&models.Message{GroupID: g.ID, SantaID: members[0].ID, GifteeID: members[1].ID, FromSanta: true, Content: "enc"})

	// untouched second raffle
	g2, _, _ := e.raffleWithMembers(3)

	path := "/api/raffles/" + g.ID.String()
	if w := e.do(&users[1], "DELETE", path, nil); w.Code != 403 {
		t.Fatalf("non-owner: %d", w.Code)
	}
	if e.count(&models.Group{}, "id = ?", g.ID) != 1 {
		t.Fatal("non-owner delete removed the group")
	}
	if w := e.do(&users[0], "DELETE", path, nil); w.Code != 200 {
		t.Fatalf("owner delete: %d %s", w.Code, w.Body)
	}
	for name, model := range map[string]any{"messages": &models.Message{}, "exclusions": &models.Exclusion{}, "assignments": &models.Assignment{}, "members": &models.Member{}} {
		if n := e.count(model, "group_id = ?", g.ID); n != 0 {
			t.Fatalf("%s left behind: %d", name, n)
		}
	}
	if e.count(&models.Group{}, "id = ?", g.ID) != 0 {
		t.Fatal("group left behind")
	}
	if e.count(&models.Member{}, "group_id = ?", g2.ID) != 3 {
		t.Fatal("other raffle damaged")
	}
	if w := e.do(&users[0], "DELETE", path, nil); w.Code != 404 {
		t.Fatalf("second delete: %d", w.Code)
	}
	if w := e.do(&users[0], "DELETE", "/api/raffles/bad", nil); w.Code != 400 {
		t.Fatalf("bad id: %d", w.Code)
	}
}

// ---------------- Privacy ----------------

func TestDB_AssignmentPrivacy(t *testing.T) {
	e := newEnv(t)
	g, users, members := e.raffleWithMembers(5)
	base := "/api/raffles/" + g.ID.String()

	// before draw
	if w := e.do(&users[1], "GET", base+"/my-assignment", nil); w.Code != 404 {
		t.Fatalf("my-assignment pre-draw: %d", w.Code)
	}
	if w := e.do(&users[1], "GET", base+"/my-giftee", nil); w.Code != 400 {
		t.Fatalf("my-giftee pre-draw: %d", w.Code)
	}
	if w := e.do(&users[0], "POST", base+"/draw", nil); w.Code != 200 {
		t.Fatalf("draw: %d", w.Code)
	}

	var ms []models.Member
	e.db.Where("group_id = ?", g.ID).Find(&ms)
	gifteeOf := map[uuid.UUID]uuid.UUID{} // user -> giftee user
	memberUser := map[uuid.UUID]uuid.UUID{}
	for _, m := range ms {
		memberUser[m.ID] = m.UserID
	}
	for _, m := range ms {
		gifteeOf[m.UserID] = memberUser[*m.GifteeID]
	}

	for i, u := range users {
		w := e.do(&u, "GET", base+"/my-assignment", nil)
		if w.Code != 200 {
			t.Fatalf("user %d my-assignment: %d", i, w.Code)
		}
		var a AssignmentResponse
		json.Unmarshal(w.Body.Bytes(), &a)
		if a.ReceiverID != gifteeOf[u.ID].String() {
			t.Fatalf("user %d sees someone else's giftee", i)
		}
		w = e.do(&u, "GET", base+"/my-giftee", nil)
		if w.Code != 200 {
			t.Fatalf("user %d my-giftee: %d", i, w.Code)
		}
		var gf GifteeResponse
		json.Unmarshal(w.Body.Bytes(), &gf)
		wantMember := uuid.Nil
		for _, m := range ms {
			if m.UserID == u.ID {
				wantMember = *m.GifteeID
			}
		}
		if gf.ID != wantMember.String() {
			t.Fatalf("user %d my-giftee returned another member", i)
		}

		// the generic raffle view must not leak anybody's assignment
		w = e.do(&u, "GET", base, nil)
		if w.Code != 200 {
			t.Fatalf("GetRaffle: %d", w.Code)
		}
		low := strings.ToLower(w.Body.String())
		if strings.Contains(low, "giftee") || strings.Contains(low, "assign") || strings.Contains(low, "receiver") {
			t.Fatalf("raffle response leaks assignment data: %s", w.Body)
		}
	}

	// outsider cannot see anything
	out := e.user("outsider")
	for _, ep := range []string{"/my-assignment", "/my-giftee", ""} {
		w := e.do(&out, "GET", base+ep, nil)
		if w.Code == 200 {
			t.Fatalf("outsider got 200 on %q: %s", ep, w.Body)
		}
	}
	_ = members
}

func TestDB_GetRaffle_MembersOnly(t *testing.T) {
	e := newEnv(t)
	g, users, _ := e.raffleWithMembers(3)
	out := e.user("outsider")
	if w := e.do(&out, "GET", "/api/raffles/"+g.ID.String(), nil); w.Code != 403 {
		t.Fatalf("outsider: %d", w.Code)
	}
	if w := e.do(&users[2], "GET", "/api/raffles/"+g.ID.String(), nil); w.Code != 200 {
		t.Fatalf("member: %d", w.Code)
	}
	// list only shows own raffles
	w := e.do(&out, "GET", "/api/raffles", nil)
	var list []RaffleResponse
	json.Unmarshal(w.Body.Bytes(), &list)
	if w.Code != 200 || len(list) != 0 {
		t.Fatalf("outsider list: %d %v", w.Code, list)
	}
}

func TestDB_CreateRaffle_Validation(t *testing.T) {
	e := newEnv(t)
	u := e.user("u")
	bad := []map[string]any{
		{},
		{"name": "   "},
		{"name": strings.Repeat("n", 101)},
		{"name": "ok", "avatarUrl": "http://insecure.example/x.png"},
		{"name": "ok", "avatarUrl": "javascript:alert(1)"},
		{"name": "ok", "avatarUrl": "https://evil.example/avatars/a.png"},
		{"name": "ok", "avatarUrl": "https://bkt.s3.eu-south-2.amazonaws.com/other/a.png"},
		{"name": "ok", "avatarUrl": "https://bkt.s3.eu-south-2.amazonaws.com/avatars/../a.png"},
		{"name": "ok", "avatarUrl": "https://bkt.s3.eu-south-2.amazonaws.com/avatars/a.png?x=1"},
		{"name": "ok", "eventDate": "24/12/2030"},
		{"name": "ok", "budget": "a\nb"},
		{"name": "ok", "description": strings.Repeat("d", 2001)},
	}
	for i, b := range bad {
		if w := e.do(&u, "POST", "/api/raffles", b); w.Code != 400 {
			t.Fatalf("case %d (%v): %d %s", i, b, w.Code, w.Body)
		}
	}
	for _, name := range []string{"Create the update", "Select & drop", "O'Brien"} {
		if w := e.do(&u, "POST", "/api/raffles", map[string]any{"name": name, "avatarUrl": "https://bkt.s3.eu-south-2.amazonaws.com/avatars/a-1.png", "eventDate": "2030-01-02T10:00:00Z"}); w.Code != 201 {
			t.Fatalf("%q: %d %s", name, w.Code, w.Body)
		}
	}
	if n := e.count(&models.Group{}, "owner_id = ?", u.ID); n != 3 {
		t.Fatalf("groups=%d", n)
	}
	if n := e.count(&models.Member{}, "user_id = ?", u.ID); n != 3 {
		t.Fatalf("owner memberships=%d (group+member must be atomic)", n)
	}
}
