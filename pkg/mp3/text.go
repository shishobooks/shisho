package mp3

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// ID3v2 text encodings, the first byte of every text-bearing frame.
const (
	encodingLatin1  = 0 // ISO-8859-1
	encodingUTF16   = 1 // UTF-16 with a byte order mark
	encodingUTF16BE = 2 // UTF-16 big endian, no byte order mark (v2.4)
	encodingUTF8    = 3 // UTF-8 (v2.4)
)

// isWideEncoding reports whether enc terminates strings with two NUL bytes.
func isWideEncoding(enc byte) bool {
	return enc == encodingUTF16 || enc == encodingUTF16BE
}

// splitTerminated splits b at the first string terminator for enc, returning
// the string's bytes and whatever follows the terminator. Without a
// terminator the whole of b is the string.
func splitTerminated(enc byte, b []byte) (str, rest []byte) {
	if isWideEncoding(enc) {
		for i := 0; i+1 < len(b); i += 2 {
			if b[i] == 0 && b[i+1] == 0 {
				return b[:i], b[i+2:]
			}
		}
		return b, nil
	}
	for i, c := range b {
		if c == 0 {
			return b[:i], b[i+1:]
		}
	}
	return b, nil
}

// decodeString decodes one string in enc. A UTF-16 string without a byte
// order mark is read little endian, as most taggers that omit it write.
func decodeString(enc byte, b []byte) string {
	switch enc {
	case encodingUTF16:
		s, _ := decodeUTF16(b, binary.LittleEndian)
		return s
	case encodingUTF16BE:
		s, _ := decodeUTF16(b, binary.BigEndian)
		return s
	case encodingUTF8:
		b = trimUTF8BOM(b)
		if utf8.Valid(b) {
			return string(b)
		}
		return strings.ToValidUTF8(string(b), "\uFFFD")
	default:
		return decodeLatin1(b)
	}
}

func trimUTF8BOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

func decodeLatin1(b []byte) string {
	runes := make([]rune, len(b))
	for i, c := range b {
		runes[i] = rune(c)
	}
	return string(runes)
}

// decodeUTF16 decodes UTF-16 text, honoring a byte order mark when there is
// one and reading it with order otherwise. It returns the order it used.
func decodeUTF16(b []byte, order binary.ByteOrder) (string, binary.ByteOrder) {
	if len(b) >= 2 {
		switch {
		case b[0] == 0xFF && b[1] == 0xFE:
			order = binary.LittleEndian
			b = b[2:]
		case b[0] == 0xFE && b[1] == 0xFF:
			order = binary.BigEndian
			b = b[2:]
		}
	}
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		units = append(units, order.Uint16(b[i:]))
	}
	return string(utf16.Decode(units)), order
}

// decodeTextValues decodes the body of a text frame (after its encoding
// byte) into its values. ID3v2.4 separates several values with a NUL; a
// trailing terminator leaves no empty value behind. Values are trimmed, and
// empty ones dropped. A UTF-16 value without its own byte order mark is read
// in the order of the value before it.
func decodeTextValues(enc byte, b []byte) []string {
	var values []string
	var order binary.ByteOrder = binary.LittleEndian
	if enc == encodingUTF16BE {
		order = binary.BigEndian
	}
	for len(b) > 0 {
		var str []byte
		str, b = splitTerminated(enc, b)
		var v string
		if isWideEncoding(enc) {
			v, order = decodeUTF16(str, order)
		} else {
			v = decodeString(enc, str)
		}
		if v = strings.TrimSpace(v); v != "" {
			values = append(values, v)
		}
	}
	return values
}
