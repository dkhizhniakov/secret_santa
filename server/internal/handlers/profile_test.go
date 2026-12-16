package handlers

import (
	"testing"

	"secret-santa/internal/models"
)

func TestDB_UpdateProfile_AbsentKeepsNullAndEmptyClear(t *testing.T) {
	e := newEnv(t)
	u := e.user("u")
	e.seedGlobalProfile(u)

	get := func() models.UserProfile {
		var p models.UserProfile
		if err := e.db.First(&p, "user_id = ?", u.ID).Error; err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Absent phone/address keys are left unchanged.
	if w := e.do(&u, "PUT", "/api/profile", map[string]any{"wishlist": "books", "about": "new about"}); w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	p := get()
	if p.Phone == nil || *p.Phone != "+34600111222" || p.City == nil || *p.City != "Madrid" || p.AddressLine1En == nil {
		t.Fatalf("omitted fields must be kept: %+v", p)
	}
	if p.Wishlist == nil || *p.Wishlist != "books" || *p.About != "new about" {
		t.Fatalf("sent fields must be updated: %+v", p)
	}
	if p.AntiWishlist == nil || *p.AntiWishlist != "candles" {
		t.Fatalf("omitted anti_wishlist must be kept")
	}

	// Explicit empty string and explicit null both clear (as before).
	if w := e.do(&u, "PUT", "/api/profile", map[string]any{"phone": "", "city": nil}); w.Code != 200 {
		t.Fatalf("put clear: %d %s", w.Code, w.Body)
	}
	p = get()
	if p.Phone == nil || *p.Phone != "" {
		t.Fatalf("empty string should clear phone: %+v", p.Phone)
	}
	if p.City != nil {
		t.Fatalf("null should clear city: %+v", p.City)
	}
	if p.AddressLine1 == nil || *p.AddressLine1 != "Main st 1" {
		t.Fatalf("untouched address_line1 must stay")
	}
}
