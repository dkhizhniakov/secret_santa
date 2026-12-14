package validator

import (
	"strings"
	"testing"
)

func TestSanitizeString(t *testing.T) {
	if got := SanitizeString("  a\x00b \n"); got != "ab" {
		t.Fatalf("%q", got)
	}
}

func TestValidateMessage(t *testing.T) {
	ok := []string{"hi", "multi\nline\r\ntab\t", "select * from users; create table x; update y", strings.Repeat("я", MaxMessageLength), "🎅🎄"}
	for _, s := range ok {
		if err := ValidateMessage(s); err != nil {
			t.Errorf("%.20q: %v", s, err)
		}
	}
	bad := map[string]string{
		"":                                      "empty",
		"   \n ":                                "empty",
		strings.Repeat("a", MaxMessageLength+1): "too long",
		"a\x01b":                                "invalid",
		"a\x1bb":                                "invalid",
		"a\x7fb":                                "invalid",
		"a\xffb":                                "invalid",
	}
	for s, want := range bad {
		err := ValidateMessage(s)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.20q: err=%v want ~%q", s, err, want)
		}
	}
}

func TestSingleLine(t *testing.T) {
	for _, s := range []string{"", "Ann", "O'Brien & Sons", "create", "update", "select", "drop table", "<b>x</b>", "Zoë Müller 田中"} {
		if err := ValidateSingleLine("f", s, 100); err != nil {
			t.Errorf("%q rejected: %v", s, err)
		}
	}
	for _, s := range []string{"a\nb", "a\tb", "a\rb", "a\x01", "a\u0085b", strings.Repeat("x", 101), "\xff"} {
		if err := ValidateSingleLine("f", s, 100); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
	// length counted in runes, not bytes
	if err := ValidateSingleLine("f", strings.Repeat("я", 100), 100); err != nil {
		t.Errorf("100 runes rejected: %v", err)
	}
	if err := ValidateSingleLine("f", strings.Repeat("я", 101), 100); err == nil {
		t.Error("101 runes accepted")
	}
}

func TestMultiLine(t *testing.T) {
	if err := ValidateMultiLine("f", "a\nb\r\n\tc", 100); err != nil {
		t.Error(err)
	}
	if err := ValidateMultiLine("f", "a\x00b\x01", 100); err == nil {
		// NUL is stripped by Sanitize, but \x01 remains
		t.Error("control char accepted")
	}
	if err := ValidateMultiLine("f", strings.Repeat("a", 101), 100); err == nil {
		t.Error("too long accepted")
	}
}

func TestRequiredName(t *testing.T) {
	if err := ValidateRequiredName("name", "   ", 100); err == nil || !strings.Contains(err.Error(), "required") {
		t.Errorf("blank: %v", err)
	}
	if err := ValidateRequiredName("name", "Create Update Select", 100); err != nil {
		t.Errorf("sql-ish words must be allowed: %v", err)
	}
	if err := ValidateRequiredName("name", strings.Repeat("a", MaxRaffleNameLength+1), MaxRaffleNameLength); err == nil {
		t.Error("too long accepted")
	}
	if err := ValidateRequiredName("name", "a\nb", 100); err == nil {
		t.Error("newline accepted in single line")
	}
}

func TestValidatePhone(t *testing.T) {
	for _, s := range []string{"", "+1 (555) 123-4567", "8 800 555.35.35", "+7/495/123", strings.Repeat("1", MaxPhoneLength)} {
		if err := ValidatePhone(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"abc", "555-CALL", "+1;DROP", strings.Repeat("1", MaxPhoneLength+1), "٣٤٥"} {
		if err := ValidatePhone(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestValidateCountryAndPostal(t *testing.T) {
	for _, s := range []string{"", "ES", "Spain", "Россия", "United Kingdom"} {
		if err := ValidateCountryCode(s); err != nil {
			t.Errorf("country %q: %v", s, err)
		}
	}
	if ValidateCountryCode(strings.Repeat("x", MaxCountryLength+1)) == nil || ValidateCountryCode("a\nb") == nil {
		t.Error("bad country accepted")
	}
	for _, s := range []string{"", "28001", "SW1A 1AA", "123-45", "Ä1 2B"} {
		if err := ValidatePostalCode(s); err != nil {
			t.Errorf("postal %q: %v", s, err)
		}
	}
	for _, s := range []string{"12;34", "<x>", strings.Repeat("1", MaxPostalCodeLength+1)} {
		if err := ValidatePostalCode(s); err == nil {
			t.Errorf("postal %q accepted", s)
		}
	}
}

func TestValidateHTTPSURL(t *testing.T) {
	for _, s := range []string{"", "  ", "https://example.com", "https://a.s3.eu-south-2.amazonaws.com/avatars/x.png?y=1"} {
		if err := ValidateHTTPSURL("u", s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{
		"http://example.com", "javascript:alert(1)", "data:image/png;base64,AA", "//example.com/x",
		"https://", "https:///x", "ftp://x.com", "/relative", "example.com",
		"https://user:pw@example.com", "https://user@example.com",
		"https://exa\nmple.com", "https://" + strings.Repeat("a", MaxURLLength),
		"https://exa mple.com", "HTTP://example.com",
	} {
		if err := ValidateHTTPSURL("u", s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
	if err := ValidateHTTPSURL("u", "HTTPS://EXAMPLE.com"); err != nil {
		t.Errorf("scheme is case-insensitive per url.Parse: %v", err)
	}
}

func TestValidateProfileData(t *testing.T) {
	if err := ValidateProfileData(map[string]string{}); err != nil {
		t.Fatal(err)
	}
	ok := map[string]string{
		"phone": "+34 600 000 000", "country": "Spain", "postal_code": "28001", "city": "Madrid",
		"address_line1": "C/ Mayor 1", "about": "line1\nline2", "wishlist": "create, update & select",
	}
	if err := ValidateProfileData(ok); err != nil {
		t.Fatal(err)
	}
	for field, bad := range map[string]string{
		"phone":         "abc",
		"postal_code":   "!!",
		"city":          strings.Repeat("c", MaxCityLength+1),
		"address_line1": strings.Repeat("a", MaxAddressLength+1),
		"address_line2": "a\nb",
		"region_en":     "a\x01",
		"about":         strings.Repeat("a", MaxAboutLength+1),
		"wishlist":      strings.Repeat("a", MaxWishlistLength+1),
		"anti_wishlist": "a\x07",
	} {
		if err := ValidateProfileData(map[string]string{field: bad}); err == nil {
			t.Errorf("field %s accepted bad value", field)
		}
	}
}

func TestValidateProfileField(t *testing.T) {
	if ValidateProfileField("f", "", 5) != nil {
		t.Error("empty must pass")
	}
	if ValidateProfileField("f", "toolong", 5) == nil {
		t.Error("too long accepted")
	}
}

// BUG (minor): phone/postal regexes use \s, which matches \n, \r, \t and form feeds, so these
// single-line fields accept embedded line breaks.
func TestPhoneAndPostalRejectEmbeddedNewlines(t *testing.T) {
	if ValidatePhone("12\n34") == nil {
		t.Error("phone with newline accepted")
	}
	if ValidatePostalCode("1\n2") == nil {
		t.Error("postal with newline accepted")
	}
}
