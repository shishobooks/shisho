package plugins

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"io"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var compressSample = bytes.Repeat([]byte("shisho compresses well. "), 200)

func TestCompress_RoundTrips(t *testing.T) {
	t.Parallel()
	pairs := map[string]string{"deflateRaw": "inflateRaw", "zlibCompress": "zlibDecompress"}
	for compress, decompress := range pairs {
		for _, options := range []string{"", ", { level: 0 }", ", { level: 9 }", ", { level: -1 }"} {
			t.Run(compress+options, func(t *testing.T) {
				t.Parallel()
				vm := newHostAPIVM(t)
				setBytes(t, vm, "data", compressSample)
				out := runBytes(t, vm, `shisho.compress.`+decompress+`(shisho.compress.`+compress+`(data`+options+`))`)
				assert.Equal(t, compressSample, out)
			})
		}
	}
}

func TestCompress_InteropWithGo(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	setBytes(t, vm, "data", compressSample)

	// JavaScript output is what Go's readers expect.
	raw := runBytes(t, vm, `shisho.compress.deflateRaw(data)`)
	assert.Less(t, len(raw), len(compressSample))
	got, err := io.ReadAll(flate.NewReader(bytes.NewReader(raw)))
	require.NoError(t, err)
	assert.Equal(t, compressSample, got)

	zl := runBytes(t, vm, `shisho.compress.zlibCompress(data)`)
	zr, err := zlib.NewReader(bytes.NewReader(zl))
	require.NoError(t, err)
	got, err = io.ReadAll(zr)
	require.NoError(t, err)
	assert.Equal(t, compressSample, got)

	// Go's writers' output is what JavaScript reads.
	var rawBuf, zlBuf bytes.Buffer
	fw, err := flate.NewWriter(&rawBuf, flate.BestCompression)
	require.NoError(t, err)
	_, err = fw.Write(compressSample)
	require.NoError(t, err)
	require.NoError(t, fw.Close())
	zw := zlib.NewWriter(&zlBuf)
	_, err = zw.Write(compressSample)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	setBytes(t, vm, "raw", rawBuf.Bytes())
	setBytes(t, vm, "zl", zlBuf.Bytes())
	assert.Equal(t, compressSample, runBytes(t, vm, `shisho.compress.inflateRaw(raw)`))
	assert.Equal(t, compressSample, runBytes(t, vm, `shisho.compress.zlibDecompress(zl)`))
}

func TestCompress_OutputSizeLimit(t *testing.T) {
	t.Parallel()
	size := strconv.Itoa(len(compressSample))
	under := strconv.Itoa(len(compressSample) - 1)
	for _, pair := range [][2]string{{"deflateRaw", "inflateRaw"}, {"zlibCompress", "zlibDecompress"}} {
		compress, decompress := pair[0], pair[1]
		t.Run(decompress, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setBytes(t, vm, "data", compressSample)
			_, err := vm.RunString(`var packed = shisho.compress.` + compress + `(data);`)
			require.NoError(t, err)

			// Exactly at the limit is fine.
			out := runBytes(t, vm, `shisho.compress.`+decompress+`(packed, { maxOutputSize: `+size+` })`)
			assert.Len(t, out, len(compressSample))

			// One byte past it throws.
			_, err = vm.RunString(`shisho.compress.` + decompress + `(packed, { maxOutputSize: ` + under + ` })`)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "shisho.compress."+decompress+": output is larger than maxOutputSize ("+under+" bytes)")
		})
	}
}

func TestCompress_DefaultOutputSizeLimit(t *testing.T) {
	t.Parallel()
	// 300 MiB of zeros, past the 256 MiB default. Compressing that much is
	// slow under -race, so compress 1 MiB once into a byte-aligned block
	// and repeat it, then end the stream with an empty final block.
	var chunk bytes.Buffer
	fw, err := flate.NewWriter(&chunk, flate.BestCompression)
	require.NoError(t, err)
	_, err = fw.Write(make([]byte, 1<<20))
	require.NoError(t, err)
	require.NoError(t, fw.Flush())
	var tail bytes.Buffer
	fw.Reset(&tail)
	require.NoError(t, fw.Close())
	bomb := append(bytes.Repeat(chunk.Bytes(), 300), tail.Bytes()...)

	vm := newHostAPIVM(t)
	setBytes(t, vm, "bomb", bomb)
	_, err = vm.RunString(`shisho.compress.inflateRaw(bomb)`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "output is larger than maxOutputSize (268435456 bytes)")

	// The same stream cut to 200 MiB fits under the default.
	setBytes(t, vm, "small", append(bytes.Repeat(chunk.Bytes(), 200), tail.Bytes()...))
	out := runBytes(t, vm, `shisho.compress.inflateRaw(small)`)
	assert.Len(t, out, 200<<20)
}

func TestCompress_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		script  string
		wantErr string
	}{
		{"corrupt raw deflate", `shisho.compress.inflateRaw(junk)`, "shisho.compress.inflateRaw: "},
		{"corrupt zlib", `shisho.compress.zlibDecompress(junk)`, "shisho.compress.zlibDecompress: "},
		{"truncated zlib", `shisho.compress.zlibDecompress(shisho.compress.zlibCompress(junk).slice(0, 4))`, "shisho.compress.zlibDecompress: "},
		{"bad level", `shisho.compress.deflateRaw(junk, { level: 10 })`, "shisho.compress.deflateRaw: level must be an integer from -1 to 9, got 10"},
		{"zero limit", `shisho.compress.inflateRaw(junk, { maxOutputSize: 0 })`, "shisho.compress.inflateRaw: maxOutputSize must be an integer from 1 to 1073741824"},
		{"limit past the ceiling", `shisho.compress.inflateRaw(junk, { maxOutputSize: 1073741825 })`, "shisho.compress.inflateRaw: maxOutputSize must be an integer from 1 to 1073741824"},
		{"limit past int64", `shisho.compress.inflateRaw(junk, { maxOutputSize: Math.pow(2, 63) })`, "shisho.compress.inflateRaw: maxOutputSize must be an integer from 1 to 1073741824"},
		{"string limit", `shisho.compress.inflateRaw(junk, { maxOutputSize: "100" })`, "shisho.compress.inflateRaw: maxOutputSize must be an integer from 1 to 1073741824"},
		{"not a buffer", `shisho.compress.zlibCompress("text")`, "shisho.compress.zlibCompress: data must be an ArrayBuffer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setBytes(t, vm, "junk", []byte("\xff\xfenot compressed data"))
			_, err := vm.RunString(tt.script)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}
