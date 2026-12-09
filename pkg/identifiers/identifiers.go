// pkg/identifiers/identifiers.go
package identifiers

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Type represents the type of identifier.
type Type string

const (
	TypeISBN10    Type = "isbn_10"
	TypeISBN13    Type = "isbn_13"
	TypeASIN      Type = "asin"
	TypeUUID      Type = "uuid"
	TypeGoodreads Type = "goodreads"
	TypeGoogle    Type = "google"
	TypeOther     Type = "other"
	TypeUnknown   Type = ""
)

var (
	uuidRegex = regexp.MustCompile(`^(?:urn:uuid:)?[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	asinRegex = regexp.MustCompile(`^B0[A-Z0-9]{8}$`)
)

// DetectType determines the identifier type from a value and optional scheme.
// If the scheme is recognized, it takes precedence. Unknown or empty schemes
// fall through to value-based pattern matching so we still pick up identifiers
// emitted with vendor-specific scheme names (e.g. Calibre's "MOBI-ASIN", or
// arbitrary publisher tags) when the value itself is unambiguous.
func DetectType(value, scheme string) Type {
	value = strings.TrimSpace(value)
	scheme = strings.ToUpper(strings.TrimSpace(scheme))

	// Calibre emits ASINs under several scheme names: "ASIN", "MOBI-ASIN"
	// (typically on EPUBs converted from MOBI/AZW3), and "AMAZON" /
	// "AMAZON_<COUNTRY>" for storefront-scoped IDs. All carry the same
	// B0XXXXXXXX format.
	if scheme == "ASIN" || scheme == "MOBI-ASIN" || scheme == "AMAZON" || strings.HasPrefix(scheme, "AMAZON_") {
		return TypeASIN
	}

	switch scheme {
	case "ISBN":
		return detectISBNType(value)
	case "GOODREADS":
		return TypeGoodreads
	case "GOOGLE":
		return TypeGoogle
	case "UUID":
		return TypeUUID
	}

	// Empty or unrecognized scheme: fall through to value-based pattern matching.
	normalized := NormalizeISBN(value)
	if len(normalized) == 13 && ValidateISBN13(normalized) {
		return TypeISBN13
	}
	if len(normalized) == 10 && ValidateISBN10(normalized) {
		return TypeISBN10
	}
	if uuidRegex.MatchString(value) {
		return TypeUUID
	}
	if asinRegex.MatchString(strings.ToUpper(value)) {
		return TypeASIN
	}

	return TypeUnknown
}

// detectISBNType determines if an ISBN is ISBN-10 or ISBN-13.
func detectISBNType(value string) Type {
	normalized := NormalizeISBN(value)
	if len(normalized) == 13 && ValidateISBN13(normalized) {
		return TypeISBN13
	}
	if len(normalized) == 10 && ValidateISBN10(normalized) {
		return TypeISBN10
	}
	return TypeUnknown
}

// NormalizeValue returns a canonical form of an identifier value for storage,
// based on its type. ISBN-10/13 values are stripped of hyphens/spaces/prefixes;
// ASINs are uppercased; UUIDs are lowercased with any urn:uuid: prefix removed;
// all other types are returned with surrounding whitespace trimmed.
func NormalizeValue(identifierType, value string) string {
	value = strings.TrimSpace(value)
	switch Type(identifierType) {
	case TypeISBN10, TypeISBN13:
		return NormalizeISBN(value)
	case TypeASIN:
		return strings.ToUpper(value)
	case TypeUUID:
		lower := strings.ToLower(value)
		return strings.TrimPrefix(lower, "urn:uuid:")
	case TypeGoodreads, TypeGoogle, TypeOther, TypeUnknown:
		// Handled by the trim-only return below.
	}
	return value
}

// Key returns a stable comparison key for an identifier, using the canonical
// form of the value. Two identifiers with semantically identical values but
// cosmetic differences (hyphens, prefixes, case) produce the same Key, so
// diff-based code (e.g. scan reconciliation) can tell when a set has actually
// changed without treating "978-0-316-76948-8" and "9780316769488" as distinct.
func Key(identifierType, value string) string {
	return identifierType + ":" + NormalizeValue(identifierType, value)
}

// CandidateForms returns all plausible canonical forms of a user-provided
// identifier value for lookup purposes. Because the type is not known at query
// time (a user may search by ISBN, ASIN, or UUID without specifying which),
// this enumerates the normalized variants across the supported types so a
// single query can match legacy rows stored in any format. The raw input is
// always included as the first element. Duplicates are removed. Returns nil
// for an empty or whitespace-only input.
//
// Each candidate form is only added if the input plausibly represents that
// type. This prevents false positives like `"ref-9780316769488-v2"` — a vendor
// id whose digits happen to contain a valid ISBN substring — from matching
// real ISBN rows. Specifically:
//
//   - ISBN candidate is added only if the raw input consists exclusively of
//     digits/hyphens/spaces (with optional leading "ISBN"/"ISBN:") AND the
//     normalized form passes an ISBN-10 or ISBN-13 checksum. Its other form
//     follows it, so a lookup by either ISBN-10 or ISBN-13 finds the other:
//     every ISBN-10 has an ISBN-13, and a 978 ISBN-13 has an ISBN-10.
//   - Uppercased ASIN candidate is added only if the uppercased form matches
//     the ASIN pattern.
//   - Lowercased UUID candidate (with `urn:uuid:` prefix stripped) is added
//     only if the stripped form matches the UUID pattern.
func CandidateForms(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	seen := map[string]bool{value: true}
	out := []string{value}
	addIfNew := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}

	if looksLikeISBN(value) {
		normalized := NormalizeISBN(value)
		if isbn10, ok := ISBN13To10(normalized); ok {
			addIfNew(normalized)
			addIfNew(isbn10)
		} else if len(normalized) == 13 && ValidateISBN13(normalized) {
			addIfNew(normalized)
		} else if isbn13, ok := ISBN10To13(normalized); ok {
			addIfNew(normalized)
			addIfNew(isbn13)
		}
	}
	if upper := strings.ToUpper(value); asinRegex.MatchString(upper) {
		addIfNew(upper)
	}
	if stripped := strings.TrimPrefix(strings.ToLower(value), "urn:uuid:"); uuidRegex.MatchString(stripped) {
		addIfNew(stripped)
	}
	return out
}

// looksLikeISBN reports whether a value consists only of characters that can
// appear in an ISBN representation — digits, hyphens, spaces, X/x — after
// stripping a leading "ISBN"/"ISBN:" prefix. Values containing any other
// letters (e.g. a vendor id like "ref-9780316769488-v2") are rejected so
// extracting their digits does not yield a false-positive ISBN match.
func looksLikeISBN(value string) bool {
	trimmed := strings.ToUpper(strings.TrimSpace(value))
	trimmed = strings.TrimPrefix(trimmed, "ISBN:")
	trimmed = strings.TrimPrefix(trimmed, "ISBN")
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == "" {
		return false
	}
	for _, r := range trimmed {
		if !unicode.IsDigit(r) && r != '-' && r != ' ' && r != 'X' {
			return false
		}
	}
	return true
}

// NormalizeISBN removes hyphens, spaces, and common prefixes from an ISBN.
func NormalizeISBN(value string) string {
	// Remove common prefixes
	value = strings.TrimPrefix(strings.ToUpper(value), "ISBN:")
	value = strings.TrimPrefix(value, "ISBN")
	value = strings.TrimSpace(value)

	// Keep only digits and X (for ISBN-10 checksum)
	var result strings.Builder
	for _, r := range value {
		if unicode.IsDigit(r) || r == 'X' || r == 'x' {
			result.WriteRune(r)
		}
	}
	return strings.ToUpper(result.String())
}

// ISBN10To13 returns the ISBN-13 of isbn10, a normalized ISBN-10, and
// whether it is one.
func ISBN10To13(isbn10 string) (string, bool) {
	if !ValidateISBN10(isbn10) {
		return "", false
	}
	body := "978" + isbn10[:9]
	var sum int
	for i, r := range body {
		digit := int(r - '0')
		if i%2 == 0 {
			sum += digit
		} else {
			sum += digit * 3
		}
	}
	return body + strconv.Itoa((10-sum%10)%10), true
}

// ISBN13To10 returns the ISBN-10 of isbn13, a normalized ISBN-13, and
// whether it has one. Only a valid 978 ISBN-13 does: the 979 range has no
// ISBN-10.
func ISBN13To10(isbn13 string) (string, bool) {
	if !strings.HasPrefix(isbn13, "978") || !ValidateISBN13(isbn13) {
		return "", false
	}
	body := isbn13[3:12]
	var sum int
	for i, r := range body {
		sum += int(r-'0') * (10 - i)
	}
	check := (11 - sum%11) % 11
	if check == 10 {
		return body + "X", true
	}
	return body + strconv.Itoa(check), true
}

// ValidateISBN10 validates an ISBN-10 checksum.
// ISBN-10 uses modulo 11 with weights 10,9,8,7,6,5,4,3,2,1.
func ValidateISBN10(isbn string) bool {
	if len(isbn) != 10 {
		return false
	}

	var sum int
	for i, r := range isbn {
		var digit int
		if r == 'X' || r == 'x' {
			if i != 9 {
				return false // X only valid as last digit
			}
			digit = 10
		} else if unicode.IsDigit(r) {
			digit = int(r - '0')
		} else {
			return false
		}
		sum += digit * (10 - i)
	}
	return sum%11 == 0
}

// ValidateISBN13 validates an ISBN-13 checksum.
// ISBN-13 uses alternating weights of 1 and 3.
func ValidateISBN13(isbn string) bool {
	if len(isbn) != 13 {
		return false
	}

	var sum int
	for i, r := range isbn {
		if !unicode.IsDigit(r) {
			return false
		}
		digit := int(r - '0')
		if i%2 == 0 {
			sum += digit
		} else {
			sum += digit * 3
		}
	}
	return sum%10 == 0
}
