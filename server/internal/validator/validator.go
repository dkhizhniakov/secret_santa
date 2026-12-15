package validator

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Максимальные длины полей
const (
	MaxMessageLength     = 10000
	MaxNameLength        = 100
	MaxPhoneLength       = 30
	MaxAddressLength     = 200
	MaxCityLength        = 100
	MaxRegionLength      = 100
	MaxPostalCodeLength  = 20
	MaxCountryLength     = 100
	MaxCountryCodeLength = 2
	MaxWishlistLength    = 10000
	MaxAboutLength       = 10000

	MaxRaffleNameLength        = 100
	MaxRaffleDescriptionLength = 2000
	MaxBudgetLength            = 100
	MaxURLLength               = 2048
)

var (
	phoneRegex      = regexp.MustCompile(`^[\d +\-().\/]+$`)
	postalCodeRegex = regexp.MustCompile(`^[\p{L}\p{N} \-]+$`)
)

// SanitizeString убирает null-байты и крайние пробелы.
func SanitizeString(s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.TrimSpace(s)
}

// hasControlChars reports whether s contains control characters. When allowNewlines is
// true, \n, \r and \t are permitted (multi-line fields).
func hasControlChars(s string, allowNewlines bool) bool {
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			if allowNewlines {
				continue
			}
			return true
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func checkText(fieldName, value string, maxLength int, allowNewlines bool) error {
	if !utf8.ValidString(value) {
		return errors.New(fieldName + " contains invalid characters")
	}
	if utf8.RuneCountInString(value) > maxLength {
		return errors.New(fieldName + " is too long")
	}
	if hasControlChars(value, allowNewlines) {
		return errors.New(fieldName + " contains invalid characters")
	}
	return nil
}

// ValidateMessage проверяет сообщение чата (многострочный текст).
func ValidateMessage(content string) error {
	content = SanitizeString(content)
	if content == "" {
		return errors.New("message cannot be empty")
	}
	if err := checkText("message", content, MaxMessageLength, true); err != nil {
		if strings.HasSuffix(err.Error(), "too long") {
			return errors.New("message too long")
		}
		return errors.New("message contains invalid characters")
	}
	return nil
}

// ValidateSingleLine проверяет однострочное поле (пустое допустимо).
func ValidateSingleLine(fieldName, value string, maxLength int) error {
	return checkText(fieldName, SanitizeString(value), maxLength, false)
}

// ValidateMultiLine проверяет многострочное поле (пустое допустимо).
func ValidateMultiLine(fieldName, value string, maxLength int) error {
	return checkText(fieldName, SanitizeString(value), maxLength, true)
}

// ValidateRequiredName проверяет обязательное однострочное поле (после trim не пустое).
func ValidateRequiredName(fieldName, value string, maxLength int) error {
	value = SanitizeString(value)
	if value == "" {
		return errors.New(fieldName + " is required")
	}
	return checkText(fieldName, value, maxLength, false)
}

// ValidateProfileField проверяет отдельное поле профиля (многострочное).
// Оставлено для обратной совместимости: пустые значения допустимы.
func ValidateProfileField(fieldName, value string, maxLength int) error {
	if value == "" {
		return nil
	}
	return checkText(fieldName, SanitizeString(value), maxLength, true)
}

// ValidatePhone проверяет формат телефона (мягко: цифры и + - ( ) . / пробелы).
func ValidatePhone(phone string) error {
	phone = SanitizeString(phone)
	if phone == "" {
		return nil
	}
	if len(phone) > MaxPhoneLength {
		return errors.New("phone number is too long")
	}
	if !phoneRegex.MatchString(phone) {
		return errors.New("phone number contains invalid characters")
	}
	return nil
}

// ValidateCountryCode проверяет страну. Принимаются как ISO-коды, так и названия
// (мягкая проверка: однострочный текст до MaxCountryLength символов).
func ValidateCountryCode(code string) error {
	code = SanitizeString(code)
	if code == "" {
		return nil
	}
	return checkText("country", code, MaxCountryLength, false)
}

// ValidatePostalCode проверяет почтовый индекс
func ValidatePostalCode(code string) error {
	code = SanitizeString(code)
	if code == "" {
		return nil
	}
	if utf8.RuneCountInString(code) > MaxPostalCodeLength {
		return errors.New("postal code is too long")
	}
	if !postalCodeRegex.MatchString(code) {
		return errors.New("postal code contains invalid characters")
	}
	return nil
}

// ValidateHTTPSURL проверяет, что значение - абсолютный https URL (пустое допустимо).
func ValidateHTTPSURL(fieldName, value string) error {
	value = SanitizeString(value)
	if value == "" {
		return nil
	}
	if len(value) > MaxURLLength || hasControlChars(value, false) {
		return errors.New(fieldName + " is not a valid URL")
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New(fieldName + " must be a valid https URL")
	}
	return nil
}

var singleLineProfileFields = map[string]int{
	"address_line1":    MaxAddressLength,
	"address_line2":    MaxAddressLength,
	"address_line1_en": MaxAddressLength,
	"address_line2_en": MaxAddressLength,
	"city":             MaxCityLength,
	"city_en":          MaxCityLength,
	"region":           MaxRegionLength,
	"region_en":        MaxRegionLength,
}

var multiLineProfileFields = map[string]int{
	"about":         MaxAboutLength,
	"wishlist":      MaxWishlistLength,
	"anti_wishlist": MaxWishlistLength,
}

// ValidateProfileData проверяет все данные профиля (ключи - имена JSON-полей).
func ValidateProfileData(data map[string]string) error {
	if err := ValidatePhone(data["phone"]); err != nil {
		return err
	}
	if err := ValidateCountryCode(data["country"]); err != nil {
		return err
	}
	if err := ValidatePostalCode(data["postal_code"]); err != nil {
		return err
	}
	for field, maxLen := range singleLineProfileFields {
		if err := ValidateSingleLine(field, data[field], maxLen); err != nil {
			return err
		}
	}
	for field, maxLen := range multiLineProfileFields {
		if err := ValidateMultiLine(field, data[field], maxLen); err != nil {
			return err
		}
	}
	return nil
}
