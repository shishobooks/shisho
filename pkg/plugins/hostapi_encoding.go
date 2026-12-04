package plugins

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/dop251/goja"
)

// injectEncodingNamespace sets up shisho.encoding, which converts between
// ArrayBuffer and base64, hex, and UTF-8 strings.
func injectEncodingNamespace(vm *goja.Runtime, shishoObj *goja.Object) error {
	encodingObj := vm.NewObject()
	if err := shishoObj.Set("encoding", encodingObj); err != nil {
		return fmt.Errorf("failed to set shisho.encoding: %w", err)
	}

	encodingObj.Set("base64Encode", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.encoding.base64Encode"
		data := bytesArg(vm, call, 0, api, "data")
		enc := base64Encoding(vm, call, 1)
		if padding := option(vm, call, 1, "padding"); padding != nil && !padding.ToBoolean() {
			enc = enc.WithPadding(base64.NoPadding)
		}
		return vm.ToValue(enc.EncodeToString(data))
	})

	encodingObj.Set("base64Decode", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.encoding.base64Decode"
		str := stringArg(vm, call, 0, api, "str")
		enc := base64Encoding(vm, call, 1)
		// Accept padded and unpadded input alike, whatever options.padding
		// says, since which one a provider sends is rarely documented. The
		// decoder skips line breaks, so look past a trailing one.
		if !strings.HasSuffix(strings.TrimRight(str, "\r\n"), "=") {
			enc = enc.WithPadding(base64.NoPadding)
		}
		data, err := enc.DecodeString(str)
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		return vm.ToValue(vm.NewArrayBuffer(data))
	})

	encodingObj.Set("hexEncode", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		data := bytesArg(vm, call, 0, "shisho.encoding.hexEncode", "data")
		return vm.ToValue(hex.EncodeToString(data))
	})

	encodingObj.Set("hexDecode", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.encoding.hexDecode"
		data, err := hex.DecodeString(stringArg(vm, call, 0, api, "str"))
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		return vm.ToValue(vm.NewArrayBuffer(data))
	})

	encodingObj.Set("utf8Encode", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		str := stringArg(vm, call, 0, "shisho.encoding.utf8Encode", "str")
		return vm.ToValue(vm.NewArrayBuffer([]byte(str)))
	})

	encodingObj.Set("utf8Decode", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		data := bytesArg(vm, call, 0, "shisho.encoding.utf8Decode", "data")
		return vm.ToValue(strings.ToValidUTF8(string(data), "�"))
	})

	return nil
}

// base64Encoding returns the padded alphabet that the options object in
// argument i asks for.
func base64Encoding(vm *goja.Runtime, call goja.FunctionCall, i int) *base64.Encoding {
	if urlSafe := option(vm, call, i, "urlSafe"); urlSafe != nil && urlSafe.ToBoolean() {
		return base64.URLEncoding
	}
	return base64.StdEncoding
}
