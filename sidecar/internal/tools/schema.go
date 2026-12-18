package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

// ValidateCall checks that a tool exists and its arguments satisfy the subset
// of JSON Schema used by our tool definitions. It performs no side effects and
// is used before queueing side-effect calls.
func (r *Registry) ValidateCall(call model.ToolCall) error {
	if r == nil {
		return fmt.Errorf("tools are not configured")
	}
	return r.ValidateCallWithOptions(call, r.options)
}

// ValidateCallWithOptions validates against the same schema wording/options
// that were advertised to the model for this session.
func (r *Registry) ValidateCallWithOptions(call model.ToolCall, opts DefinitionOptions) error {
	if r == nil {
		return fmt.Errorf("tools are not configured")
	}
	tool, ok := r.Get(call.Name)
	if !ok {
		return fmt.Errorf("unknown tool %q", call.Name)
	}
	input := bytes.TrimSpace(call.Input)
	if len(input) == 0 || string(input) == "null" {
		input = []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("invalid input JSON: %v", err)
	}
	schema := tool.InputSchema()
	if provider, ok := tool.(ToolOptionsProvider); ok && opts != (DefinitionOptions{}) {
		schema = provider.InputSchemaWithOptions(opts)
	}
	if err := validateValue(value, schema, ""); err != nil {
		if schemaType, _ := schema["type"].(string); schemaType == "object" {
			if _, isObject := value.(map[string]any); !isObject {
				return fmt.Errorf("%s (got %s)", err.Error(), jsonValueType(value))
			}
		}
		return err
	}
	return nil
}

func jsonValueType(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case json.Number:
		return "number"
	case float64:
		return "number"
	case bool:
		return "boolean"
	default:
		return "unknown"
	}
}

func validateValue(value any, schema map[string]any, path string) error {
	if schema == nil {
		return nil
	}
	if variants, ok := schema["anyOf"].([]any); ok && len(variants) > 0 {
		var lastErr error
		for _, variant := range variants {
			child, ok := variant.(map[string]any)
			if !ok {
				continue
			}
			if err := validateValue(value, child, path); err == nil {
				goto variantMatched
			} else {
				lastErr = err
			}
		}
		if lastErr == nil {
			return fieldError(path, "does not match any allowed form")
		}
		return lastErr
	}
variantMatched:
	if expected, ok := schema["type"].(string); ok && expected != "" {
		if !valueMatchesType(value, expected) {
			return fieldError(path, "expected %s", expected)
		}
	}
	if enum, ok := schema["enum"].([]string); ok && len(enum) > 0 {
		s, ok := value.(string)
		if !ok || !containsString(enum, s) {
			return fieldError(path, "must be one of %s", strings.Join(enum, ", "))
		}
	}
	switch typed := value.(type) {
	case string:
		if maxLen, ok := schemaNumber(schema["maxLength"]); ok && float64(len([]rune(typed))) > maxLen {
			return fieldError(path, "must be at most %.0f characters", maxLen)
		}
	case json.Number:
		n, err := typed.Float64()
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return fieldError(path, "must be a finite number")
		}
		if min, ok := schemaNumber(schema["minimum"]); ok && n < min {
			return fieldError(path, "must be >= %.0f", min)
		}
		if max, ok := schemaNumber(schema["maximum"]); ok && n > max {
			return fieldError(path, "must be <= %.0f", max)
		}
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return fieldError(path, "must be a finite number")
		}
		if min, ok := schemaNumber(schema["minimum"]); ok && typed < min {
			return fieldError(path, "must be >= %.0f", min)
		}
		if max, ok := schemaNumber(schema["maximum"]); ok && typed > max {
			return fieldError(path, "must be <= %.0f", max)
		}
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		if required, ok := schema["required"].([]string); ok {
			for _, key := range required {
				if _, present := typed[key]; !present {
					return fieldError(joinPath(path, key), "is required")
				}
			}
		}
		if additional, ok := schema["additionalProperties"].(bool); ok && !additional && props != nil {
			for key := range typed {
				if _, allowed := props[key]; !allowed {
					return fieldError(joinPath(path, key), "is not allowed")
				}
			}
		}
		for key, child := range typed {
			if childSchema, ok := props[key].(map[string]any); ok {
				if err := validateValue(child, childSchema, joinPath(path, key)); err != nil {
					return err
				}
			}
		}
	case []any:
		if min, ok := schemaNumber(schema["minItems"]); ok && float64(len(typed)) < min {
			return fieldError(path, "must contain at least %.0f items", min)
		}
		if max, ok := schemaNumber(schema["maxItems"]); ok && float64(len(typed)) > max {
			return fieldError(path, "must contain at most %.0f items", max)
		}
		if itemSchema, ok := schema["items"].(map[string]any); ok {
			for i, item := range typed {
				if err := validateValue(item, itemSchema, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	case bool:
		// valid JSON boolean
	case nil:
		// JSON null is allowed only when the schema has no concrete type.
		if _, hasType := schema["type"]; hasType {
			return fieldError(path, "must not be null")
		}
	}
	return nil
}

func valueMatchesType(value any, expected string) bool {
	switch expected {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		switch value.(type) {
		case json.Number, float64:
			return true
		default:
			return false
		}
	case "integer":
		switch v := value.(type) {
		case json.Number:
			n, err := v.Float64()
			return err == nil && math.Trunc(n) == n
		case float64:
			return math.Trunc(v) == v
		default:
			return false
		}
	case "boolean":
		_, ok := value.(bool)
		return ok
	default:
		return true
	}
}

func schemaNumber(value any) (float64, bool) {
	switch v := value.(type) {
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case float64:
		return v, true
	case uint:
		return float64(v), true
	case uint64:
		return float64(v), true
	case json.Number:
		n, err := v.Float64()
		return n, err == nil
	default:
		return 0, false
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func joinPath(base, key string) string {
	if base == "" {
		return key
	}
	return base + "." + key
}

func fieldError(path, format string, args ...any) error {
	message := fmt.Sprintf(format, args...)
	if path == "" {
		return fmt.Errorf("%s", message)
	}
	return fmt.Errorf("%s: %s", path, message)
}
