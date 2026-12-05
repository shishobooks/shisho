package plugins

import (
	"fmt"

	"github.com/dop251/goja"
	"github.com/pkg/errors"
	"gopkg.in/yaml.v3"
)

// injectYAMLNamespace sets up shisho.yaml with parse and stringify.
// No file access or capability required — operates on in-memory strings.
//
// Parsing uses gopkg.in/yaml.v3, which does not support arbitrary object
// instantiation via custom tags (unlike PyYAML's full loader or Ruby's
// Psych), so parsing untrusted YAML cannot execute code. Residual DoS risk
// from oversized or deeply-nested inputs is bounded by plugin hook
// timeouts — same risk profile as shisho.xml, shisho.html, and resp.json().
func injectYAMLNamespace(vm *goja.Runtime, shishoObj *goja.Object) error {
	yamlObj := vm.NewObject()
	if err := shishoObj.Set("yaml", yamlObj); err != nil {
		return fmt.Errorf("failed to set shisho.yaml: %w", err)
	}

	yamlObj.Set("parse", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		if len(call.Arguments) < 1 {
			throwError(vm, "shisho.yaml.parse: content argument is required")
		}
		content := call.Argument(0).String()

		var parsed interface{}
		if err := yaml.Unmarshal([]byte(content), &parsed); err != nil {
			throwError(vm, "shisho.yaml.parse: "+err.Error())
		}

		return vm.ToValue(normalizeYAMLValue(parsed))
	})

	yamlObj.Set("stringify", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		if len(call.Arguments) < 1 {
			throwError(vm, "shisho.yaml.stringify: value argument is required")
		}
		out, err := marshalYAML(call.Argument(0).Export())
		if err != nil {
			throwError(vm, "shisho.yaml.stringify: "+err.Error())
		}
		return vm.ToValue(string(out))
	})

	return nil
}

// marshalYAML marshals val, turning the panic yaml.Marshal raises for a
// value it can't represent, such as a function, into an error.
func marshalYAML(val any) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.Errorf("%v", r)
		}
	}()
	return yaml.Marshal(val)
}

// normalizeYAMLValue recursively converts yaml.v3's map[interface{}]interface{}
// into map[string]interface{} so goja exposes plain JS objects. yaml.v3 actually
// decodes maps as map[string]interface{} by default when the target is
// interface{}, but non-string keys can still produce map[interface{}]interface{}
// — this walk handles both shapes and also recurses into slices.
//
// Non-string keys are coerced via fmt.Sprintf("%v", ...). This means a YAML
// document with e.g. both `1: a` and `"1": b` would collapse to a single
// string key "1"; callers that need to preserve non-string key semantics
// should decode into typed Go structs instead (not exposed via the JS API).
func normalizeYAMLValue(v interface{}) interface{} {
	switch val := v.(type) {
	case map[interface{}]interface{}:
		out := make(map[string]interface{}, len(val))
		for k, inner := range val {
			out[fmt.Sprintf("%v", k)] = normalizeYAMLValue(inner)
		}
		return out
	case map[string]interface{}:
		out := make(map[string]interface{}, len(val))
		for k, inner := range val {
			out[k] = normalizeYAMLValue(inner)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(val))
		for i, inner := range val {
			out[i] = normalizeYAMLValue(inner)
		}
		return out
	default:
		return v
	}
}
