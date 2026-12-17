package sqliteconn

import (
	"fmt"

	"github.com/uptrace/bun/driver/sqliteshim"
	"modernc.org/sqlite"
)

// UintCollation names the collation that sorts text the way people read
// numbers in it: "Saga v2" before "Saga v10". It is SQLite's own UINT
// collation (ext/misc/uint.c). A title sort uses it rather than padding the
// numbers in sort titles, and the apps register the same collation, under
// the same name, for their copies of the catalog.
const UintCollation = "uint"

// The server runs on modernc's SQLite: sqliteshim picks it on every platform
// Shisho is built for, and the release builds with CGO_ENABLED=0. A
// collation registers on the driver instance, and sqliteshim opens through
// its own rather than the one modernc registers as "sqlite", so the
// package-level sqlite.RegisterCollationUtf8 wouldn't reach its connections.
func init() {
	drv, ok := sqliteshim.Driver().(*sqlite.Driver)
	if !ok {
		panic(fmt.Sprintf("sqliteconn: the %s collation needs modernc's SQLite driver, not %T", UintCollation, sqliteshim.Driver()))
	}
	drv.MustRegisterCollationUtf8(UintCollation, CompareUint)
}

// CompareUint compares a and b byte by byte, except that runs of ASCII digits
// compare by their value, whatever their length or leading zeros: "v1" and
// "v001" are equal, and "v2" sorts before "v10". It is a port of uintCollFunc
// in SQLite's ext/misc/uint.c, which the Android app ships, so the server and
// the apps order titles alike. Like uint.c, it reads a fraction's digits as a
// whole number, so "v1.25" sorts after "v1.5".
func CompareUint(a, b string) int {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		x := int(a[i]) - int(b[j])
		switch {
		case isDigit(a[i]):
			if !isDigit(b[j]) {
				return x
			}
			for i < len(a) && a[i] == '0' {
				i++
			}
			for j < len(b) && b[j] == '0' {
				j++
			}
			k := 0
			for i+k < len(a) && isDigit(a[i+k]) && j+k < len(b) && isDigit(b[j+k]) {
				k++
			}
			switch {
			case i+k < len(a) && isDigit(a[i+k]):
				return 1
			case j+k < len(b) && isDigit(b[j+k]):
				return -1
			}
			for n := range k {
				if d := int(a[i+n]) - int(b[j+n]); d != 0 {
					return d
				}
			}
			i += k
			j += k
		case x != 0:
			return x
		default:
			i++
			j++
		}
	}
	return (len(a) - i) - (len(b) - j)
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
