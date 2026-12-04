package plugins

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"fmt"
	"io"

	"github.com/dop251/goja"
)

const (
	// defaultMaxDecompressedSize caps decompression output when the plugin
	// doesn't pass maxOutputSize, so a small hostile input can't exhaust
	// memory.
	defaultMaxDecompressedSize = 256 << 20
	// maxDecompressedSize is the most a plugin may raise maxOutputSize to:
	// the whole output is held in memory, and one plugin shouldn't be able
	// to take all of the server's.
	maxDecompressedSize = 1 << 30
)

// injectCompressNamespace sets up shisho.compress with raw deflate (RFC 1951)
// and zlib (RFC 1950), both ways.
func injectCompressNamespace(vm *goja.Runtime, shishoObj *goja.Object) error {
	compressObj := vm.NewObject()
	if err := shishoObj.Set("compress", compressObj); err != nil {
		return fmt.Errorf("failed to set shisho.compress: %w", err)
	}

	compressObj.Set("deflateRaw", compressFunc(vm, "shisho.compress.deflateRaw", func(w io.Writer, level int) (io.WriteCloser, error) { //nolint:errcheck
		return flate.NewWriter(w, level)
	}))
	compressObj.Set("zlibCompress", compressFunc(vm, "shisho.compress.zlibCompress", func(w io.Writer, level int) (io.WriteCloser, error) { //nolint:errcheck
		return zlib.NewWriterLevel(w, level)
	}))
	compressObj.Set("inflateRaw", decompressFunc(vm, "shisho.compress.inflateRaw", func(r io.Reader) (io.ReadCloser, error) { //nolint:errcheck
		return flate.NewReader(r), nil
	}))
	compressObj.Set("zlibDecompress", decompressFunc(vm, "shisho.compress.zlibDecompress", zlib.NewReader)) //nolint:errcheck

	return nil
}

func compressFunc(vm *goja.Runtime, api string, newWriter func(io.Writer, int) (io.WriteCloser, error)) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		data := bytesArg(vm, call, 0, api, "data")
		level := flate.DefaultCompression
		if val := option(vm, call, 1, "level"); val != nil {
			var ok bool
			level, ok = intValue(val, flate.DefaultCompression, flate.BestCompression)
			if !ok {
				throwf(vm, api, "level must be an integer from -1 to 9, got %s", val.String())
			}
		}
		var buf bytes.Buffer
		w, err := newWriter(&buf, level)
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		if _, err := w.Write(data); err != nil {
			throwf(vm, api, "%v", err)
		}
		if err := w.Close(); err != nil {
			throwf(vm, api, "%v", err)
		}
		return vm.ToValue(vm.NewArrayBuffer(buf.Bytes()))
	}
}

func decompressFunc(vm *goja.Runtime, api string, newReader func(io.Reader) (io.ReadCloser, error)) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		data := bytesArg(vm, call, 0, api, "data")
		limit := defaultMaxDecompressedSize
		if val := option(vm, call, 1, "maxOutputSize"); val != nil {
			var ok bool
			limit, ok = intValue(val, 1, maxDecompressedSize)
			if !ok {
				throwf(vm, api, "maxOutputSize must be an integer from 1 to %d, got %s", maxDecompressedSize, val.String())
			}
		}
		r, err := newReader(bytes.NewReader(data))
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		defer r.Close()
		// Read one byte past the limit to tell "exactly the limit" from "more".
		out, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		if len(out) > limit {
			throwf(vm, api, "output is larger than maxOutputSize (%d bytes)", limit)
		}
		return vm.ToValue(vm.NewArrayBuffer(out))
	}
}
