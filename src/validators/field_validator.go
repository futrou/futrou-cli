package validators

import (
	"fmt"
	"regexp"
	"strings"
)

// FieldValidator represents a single field valIdator
type FieldValidator struct {
	name        string
	description string
	rules       []ValidationRule
	required    bool
	errorMsg    string
	transforms  []func(interface{}) interface{}
	schemaExtra map[string]interface{}
}

// Required makes the field mandatory.
func (f *FieldValidator) Required() *FieldValidator {
	f.required = true
	f.rules = append(f.rules, RequiredRule{BaseRule{"required", ""}})
	return f
}

func (f *FieldValidator) Optional() *FieldValidator {
	f.required = false
	return f
}

func (f *FieldValidator) String() *FieldValidator {
	f.rules = append(f.rules, StringRule{BaseRule{"string", ""}})
	return f
}

func (f *FieldValidator) NotString() *FieldValidator {
	f.rules = append(f.rules, NotStringRule{BaseRule{"notString", ""}})
	return f
}

func (f *FieldValidator) Number() *FieldValidator {
	f.rules = append(f.rules, NumberRule{BaseRule{"number", ""}})
	return f
}

// Integer requires a whole number. It accepts the float64 values produced by
// encoding/json only when they have no fractional component.
func (f *FieldValidator) Integer() *FieldValidator {
	f.rules = append(f.rules, IntegerRule{BaseRule{"integer", ""}})
	return f
}

func (f *FieldValidator) NotNumber() *FieldValidator {
	f.rules = append(f.rules, NotNumberRule{BaseRule{"notNumber", ""}})
	return f
}

func (f *FieldValidator) Email() *FieldValidator {
	f.rules = append(f.rules, EmailRule{BaseRule{"email", ""}})
	return f
}

func (f *FieldValidator) Domain() *FieldValidator {
	f.rules = append(f.rules, DomainRule{BaseRule{"domain", ""}})
	return f
}

func (f *FieldValidator) MinLength(length int) *FieldValidator {
	f.rules = append(f.rules, MinLengthRule{BaseRule{"minLength", ""}, length})
	return f
}

func (f *FieldValidator) MaxLength(length int) *FieldValidator {
	f.rules = append(f.rules, MaxLengthRule{BaseRule{"maxLength", ""}, length})
	return f
}

func (f *FieldValidator) Min(value float64) *FieldValidator {
	f.rules = append(f.rules, MinRule{BaseRule{"min", ""}, value})
	return f
}

func (f *FieldValidator) Max(value float64) *FieldValidator {
	f.rules = append(f.rules, MaxRule{BaseRule{"max", ""}, value})
	return f
}

// Range applies inclusive numeric minimum and maximum constraints.
func (f *FieldValidator) Range(min, max float64) *FieldValidator {
	return f.Min(min).Max(max)
}

func (f *FieldValidator) Regex(pattern string) *FieldValidator {
	re := regexp.MustCompile(pattern)
	f.rules = append(f.rules, RegexRule{BaseRule{"regex", ""}, re})
	return f
}

func (f *FieldValidator) NoRegex(pattern string) *FieldValidator {
	re := regexp.MustCompile(pattern)
	f.rules = append(f.rules, NoRegexRule{BaseRule{"noRegex", ""}, re})
	return f
}

func (f *FieldValidator) Decimal(decimalPlaces int) *FieldValidator {
	f.rules = append(f.rules, DecimalRule{BaseRule{"decimal", ""}, decimalPlaces})
	return f
}

func (f *FieldValidator) Enum(values ...interface{}) *FieldValidator {
	f.rules = append(f.rules, EnumRule{BaseRule{"enum", ""}, values})
	return f
}

func (f *FieldValidator) NotEnum(values ...interface{}) *FieldValidator {
	f.rules = append(f.rules, NotEnumRule{BaseRule{"notEnum", ""}, values})
	return f
}

func (f *FieldValidator) Date() *FieldValidator {
	f.rules = append(f.rules, DateRule{BaseRule{"date", ""}})
	return f
}

func (f *FieldValidator) DateTime() *FieldValidator {
	f.rules = append(f.rules, DateTimeRule{BaseRule{"datetime", ""}})
	return f
}

func (f *FieldValidator) Bool() *FieldValidator {
	f.rules = append(f.rules, BoolRule{BaseRule{"bool", ""}})
	return f
}

func (f *FieldValidator) IPv4() *FieldValidator {
	f.rules = append(f.rules, IPv4Rule{BaseRule{"ipv4", ""}})
	return f
}

func (f *FieldValidator) IPv6() *FieldValidator {
	f.rules = append(f.rules, IPv6Rule{BaseRule{"ipv6", ""}})
	return f
}

func (f *FieldValidator) IP() *FieldValidator {
	f.rules = append(f.rules, IPRule{BaseRule{"ip", ""}})
	return f
}

func (f *FieldValidator) URL() *FieldValidator {
	f.rules = append(f.rules, URLRule{BaseRule{"url", ""}})
	return f
}

func (f *FieldValidator) UUID() *FieldValidator {
	f.rules = append(f.rules, UUIDRule{BaseRule{"uuid", ""}})
	return f
}

// Array validates an array and, when given an item validator, applies that
// validator to every object in the array. Array() remains valid for arrays of
// primitive values or callers that only need an array type check.
func (f *FieldValidator) Array(validator ...*Validator) *FieldValidator {
	var itemValidator *Validator
	if len(validator) > 0 {
		itemValidator = validator[0]
	}
	f.rules = append(f.rules, ArrayRule{BaseRule: BaseRule{"array", ""}, validator: itemValidator})
	return f
}

func (f *FieldValidator) Object(validator *Validator) *FieldValidator {
	f.rules = append(f.rules, ObjectRule{BaseRule{"object", ""}, validator})
	return f
}

// Custom adds an application-specific validation function to the field.
func (f *FieldValidator) Custom(fn func(interface{}) error) *FieldValidator {
	f.rules = append(f.rules, FuncRule{fn: fn})
	return f
}

// SchemaExtra adds keywords to the field's JSON Schema, for what a custom rule checks (such as several types).
func (f *FieldValidator) SchemaExtra(extra map[string]interface{}) *FieldValidator {
	f.schemaExtra = extra
	return f
}

func (f *FieldValidator) Trim() *FieldValidator {
	f.transforms = append(f.transforms, func(v interface{}) interface{} {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
		return v
	})
	return f
}

func (f *FieldValidator) ToLower() *FieldValidator {
	f.transforms = append(f.transforms, func(v interface{}) interface{} {
		if s, ok := v.(string); ok {
			return strings.ToLower(s)
		}
		return v
	})
	return f
}

func (f *FieldValidator) ToUpper() *FieldValidator {
	f.transforms = append(f.transforms, func(v interface{}) interface{} {
		if s, ok := v.(string); ok {
			return strings.ToUpper(s)
		}
		return v
	})
	return f
}

func (f *FieldValidator) ToCamelCase() *FieldValidator {
	f.transforms = append(f.transforms, func(v interface{}) interface{} {
		if s, ok := v.(string); ok {
			return toCamelCase(s)
		}
		return v
	})
	return f
}

func (f *FieldValidator) ToSnakeCase() *FieldValidator {
	f.transforms = append(f.transforms, func(v interface{}) interface{} {
		if s, ok := v.(string); ok {
			return toSnakeCase(s)
		}
		return v
	})
	return f
}

func (f *FieldValidator) ToPascalCase() *FieldValidator {
	f.transforms = append(f.transforms, func(v interface{}) interface{} {
		if s, ok := v.(string); ok {
			return toPascalCase(s)
		}
		return v
	})
	return f
}

func (f *FieldValidator) Transform(fn func(interface{}) interface{}) *FieldValidator {
	f.transforms = append(f.transforms, fn)
	return f
}

func (f *FieldValidator) ErrorMessage(msg string) *FieldValidator {
	f.errorMsg = msg
	return f
}

// Description adds human-readable documentation to this field's JSON Schema.
func (f *FieldValidator) Description(description string) *FieldValidator {
	f.description = description
	return f
}

func (f *FieldValidator) validate(value interface{}) (interface{}, error) {
	// Check if required
	if f.required && (value == nil || (value == "")) {
		if f.errorMsg != "" {
			return nil, fmt.Errorf("%s", f.errorMsg)
		}
		return nil, fmt.Errorf("%s is required", f.name)
	}

	// If optional and empty, skip valIdation
	if !f.required && (value == nil || value == "") {
		return value, nil
	}

	// Apply transformations
	for _, transform := range f.transforms {
		value = transform(value)
	}

	// Run valIdation rules
	for _, rule := range f.rules {
		if err := rule.Validate(value); err != nil {
			if f.errorMsg != "" {
				return nil, fmt.Errorf("%s", f.errorMsg)
			}
			return nil, fmt.Errorf("%s: %s", f.name, err.Error())
		}
	}

	return value, nil
}

// Helper functions for case conversion
func toCamelCase(s string) string {
	if s == "" {
		return s
	}
	// Replace spaces, underscores, and hyphens with spaces first
	s = strings.NewReplacer("_", " ", "-", " ").Replace(s)
	// Split by spaces
	parts := strings.Fields(s)
	if len(parts) == 0 {
		return s
	}
	// First part lowercase, rest capitalized
	result := strings.ToLower(parts[0])
	for _, part := range parts[1:] {
		if len(part) > 0 {
			result += strings.ToUpper(string(part[0])) + strings.ToLower(part[1:])
		}
	}
	return result
}

func toSnakeCase(s string) string {
	if s == "" {
		return s
	}
	// Replace hyphens with underscores
	s = strings.ReplaceAll(s, "-", "_")
	// Insert underscore before uppercase letters
	var result strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' && s[i-1] != '_' && s[i-1] != ' ' {
			result.WriteRune('_')
		}
		if r == ' ' {
			result.WriteRune('_')
		} else {
			result.WriteRune(r)
		}
	}
	return strings.ToLower(result.String())
}

func toPascalCase(s string) string {
	if s == "" {
		return s
	}
	// Replace spaces, underscores, and hyphens with spaces first
	s = strings.NewReplacer("_", " ", "-", " ").Replace(s)
	// Split by spaces
	parts := strings.Fields(s)
	// Capitalize each part
	var result strings.Builder
	for _, part := range parts {
		if len(part) > 0 {
			result.WriteString(strings.ToUpper(string(part[0])) + strings.ToLower(part[1:]))
		}
	}
	return result.String()
}

func (f *FieldValidator) toJSONSchema() map[string]interface{} {
	schema := make(map[string]interface{})
	if f.description != "" {
		schema["description"] = f.description
	}
	for _, rule := range f.rules {
		switch r := rule.(type) {
		case StringRule:
			schema["type"] = "string"
		case NumberRule:
			schema["type"] = "number"
		case IntegerRule:
			schema["type"] = "integer"
		case BoolRule:
			schema["type"] = "boolean"
		case MinLengthRule:
			schema["minLength"] = r.length
		case MaxLengthRule:
			schema["maxLength"] = r.length
		case MinRule:
			schema["minimum"] = r.value
		case MaxRule:
			schema["maximum"] = r.value
		case RegexRule:
			schema["pattern"] = r.pattern.String()
		case DecimalRule:
			schema["multipleOf"] = decimalMultiple(r.decimalPlaces)
		case EnumRule:
			schema["enum"] = r.allowedValues
		case NotEnumRule:
			schema["not"] = map[string]interface{}{"enum": r.disallowedValues}
		case EmailRule:
			schema["type"], schema["format"] = "string", "email"
		case DateRule:
			schema["type"], schema["format"] = "string", "date"
		case DateTimeRule:
			schema["type"], schema["format"] = "string", "date-time"
		case URLRule:
			schema["type"], schema["format"] = "string", "uri"
		case UUIDRule:
			schema["type"], schema["format"] = "string", "uuid"
		case IPv4Rule:
			schema["type"], schema["format"] = "string", "ipv4"
		case IPv6Rule:
			schema["type"], schema["format"] = "string", "ipv6"
		case IPRule:
			schema["type"], schema["format"] = "string", "ip"
		case DomainRule:
			schema["type"], schema["format"] = "string", "hostname"
		case ArrayRule:
			schema["type"] = "array"
			if r.validator != nil {
				schema["items"] = r.validator.toJSONSchema(false)
			}
		case ObjectRule:
			for key, value := range r.validator.toJSONSchema(false) {
				schema[key] = value
			}
		case NotStringRule:
			schema["not"] = map[string]interface{}{"type": "string"}
		case NotNumberRule:
			schema["not"] = map[string]interface{}{"type": "number"}
		}
	}
	for key, value := range f.schemaExtra {
		schema[key] = value
	}
	return schema
}
