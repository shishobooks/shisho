package plugins

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncodingBase64_KnownAnswers(t *testing.T) {
	t.Parallel()
	// RFC 4648 vectors, plus bytes that differ between the alphabets.
	tests := []struct {
		name    string
		data    string
		options string
		want    string
	}{
		{"standard", "foobar", "", "Zm9vYmFy"},
		{"standard padded", "fo", "", "Zm8="},
		{"standard unpadded", "fo", "{ padding: false }", "Zm8"},
		{"standard alphabet", "\xfb\xff", "", "+/8="},
		{"url-safe", "\xfb\xff", "{ urlSafe: true }", "-_8="},
		{"url-safe unpadded", "\xfb\xff", "{ urlSafe: true, padding: false }", "-_8"},
		{"empty", "", "", ""},
		{"shisho", "shisho", "", "c2hpc2hv"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setBytes(t, vm, "data", []byte(tt.data))
			options := tt.options
			if options == "" {
				options = "undefined"
			}
			val, err := vm.RunString(`shisho.encoding.base64Encode(data, ` + options + `)`)
			require.NoError(t, err)
			assert.Equal(t, tt.want, val.String())
			assert.Equal(t, tt.data, string(runBytes(t, vm, `shisho.encoding.base64Decode("`+tt.want+`", `+options+`)`)))
		})
	}
}

func TestEncodingBase64_DecodeAcceptsEitherPadding(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	assert.Equal(t, "fo", string(runBytes(t, vm, `shisho.encoding.base64Decode("Zm8=")`)))
	assert.Equal(t, "fo", string(runBytes(t, vm, `shisho.encoding.base64Decode("Zm8")`)))
	assert.Equal(t, "\xfb\xff", string(runBytes(t, vm, `shisho.encoding.base64Decode("-_8", { urlSafe: true })`)))
	assert.Equal(t, "\xfb\xff", string(runBytes(t, vm, `shisho.encoding.base64Decode("-_8=", { urlSafe: true, padding: false })`)))
	// Values read from files and headers often end in a line break.
	assert.Equal(t, "fo", string(runBytes(t, vm, `shisho.encoding.base64Decode("Zm8=\n")`)))
	assert.Equal(t, "fo", string(runBytes(t, vm, `shisho.encoding.base64Decode("Zm8=\r\n")`)))
	assert.Equal(t, "fo", string(runBytes(t, vm, `shisho.encoding.base64Decode("Zm8\n")`)))
}

func TestEncodingHex(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	setBytes(t, vm, "data", []byte("shisho"))
	val, err := vm.RunString(`shisho.encoding.hexEncode(data)`)
	require.NoError(t, err)
	assert.Equal(t, "73686973686f", val.String())
	assert.Equal(t, "shisho", string(runBytes(t, vm, `shisho.encoding.hexDecode("73686973686f")`)))
	assert.Equal(t, "\xab\xcd", string(runBytes(t, vm, `shisho.encoding.hexDecode("ABcd")`)))
}

func TestEncodingUTF8(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	assert.Equal(t, "shisho 書庫 📚", string(runBytes(t, vm, `shisho.encoding.utf8Encode("shisho 書庫 📚")`)))
	val, err := vm.RunString(`shisho.encoding.utf8Decode(shisho.encoding.utf8Encode("shisho 書庫 📚"))`)
	require.NoError(t, err)
	assert.Equal(t, "shisho 書庫 📚", val.String())

	setBytes(t, vm, "invalid", []byte("a\xffb"))
	val, err = vm.RunString(`shisho.encoding.utf8Decode(invalid)`)
	require.NoError(t, err)
	assert.Equal(t, "a�b", val.String())
}

func TestEncoding_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		script  string
		wantErr string
	}{
		{"bad base64", `shisho.encoding.base64Decode("not base64!")`, "shisho.encoding.base64Decode: "},
		{"wrong alphabet", `shisho.encoding.base64Decode("-_8=")`, "shisho.encoding.base64Decode: "},
		{"odd hex", `shisho.encoding.hexDecode("abc")`, "shisho.encoding.hexDecode: "},
		{"non-hex", `shisho.encoding.hexDecode("zz")`, "shisho.encoding.hexDecode: "},
		{"encode a string", `shisho.encoding.base64Encode("text")`, "shisho.encoding.base64Encode: data must be an ArrayBuffer"},
		{"hex a string", `shisho.encoding.hexEncode("text")`, "shisho.encoding.hexEncode: data must be an ArrayBuffer"},
		{"decode a string", `shisho.encoding.utf8Decode("text")`, "shisho.encoding.utf8Decode: data must be an ArrayBuffer"},
		{"wrong padding", `shisho.encoding.base64Decode("Zg=")`, "shisho.encoding.base64Decode: "},
		{"hex of a number", `shisho.encoding.hexDecode(12)`, "shisho.encoding.hexDecode: str must be a string"},
		{"base64 of a number", `shisho.encoding.base64Decode(12)`, "shisho.encoding.base64Decode: str must be a string"},
		{"utf8 of a number", `shisho.encoding.utf8Encode(12)`, "shisho.encoding.utf8Encode: str must be a string"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			_, err := vm.RunString(tt.script)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}
