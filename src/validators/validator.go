package validators

import (
	"encoding/json"
	"fmt"
	"sort"
)

// ConditionalValidator applies validation rules only when a condition is met
type ConditionalValidator struct {
	ConditionField string
	ConditionValue interface{}
	TargetField    string
	Validator      *FieldValidator
}

// ConditionalValidatorBuilder helps build conditional validators with fluent API
type ConditionalValidatorBuilder struct {
	validator      *Validator
	conditionField string
	conditionValue interface{}
}

// Validator is a collection of field validators
type Validator struct {
	description           string
	fields                map[string]*FieldValidator
	conditionalValidators []*ConditionalValidator
}

// NewValidator creates a new validator
func NewValidator() *Validator {
	return &Validator{
		fields:                make(map[string]*FieldValidator),
		conditionalValidators: make([]*ConditionalValidator, 0),
	}
}

// Description adds human-readable documentation to generated JSON Schema.
func (v *Validator) Description(description string) *Validator {
	v.description = description
	return v
}

// Field adds a new field validator
func (v *Validator) Field(name string) *FieldValidator {
	fv := &FieldValidator{
		name:       name,
		rules:      make([]ValidationRule, 0),
		transforms: make([]func(interface{}) interface{}, 0),
	}
	v.fields[name] = fv
	return fv
}

// When starts a conditional validator - validates a target field only if a condition field has a specific value
// Usage: v.When("type", "A").Then("value").IPv4()
func (v *Validator) When(fieldName string, fieldValue interface{}) *ConditionalValidatorBuilder {
	return &ConditionalValidatorBuilder{
		validator:      v,
		conditionField: fieldName,
		conditionValue: fieldValue,
	}
}

// Then specifies which field to validate when the condition is met
func (b *ConditionalValidatorBuilder) Then(targetField string) *FieldValidator {
	fv := &FieldValidator{
		name:       targetField,
		rules:      make([]ValidationRule, 0),
		transforms: make([]func(interface{}) interface{}, 0),
	}
	b.validator.conditionalValidators = append(b.validator.conditionalValidators, &ConditionalValidator{
		ConditionField: b.conditionField,
		ConditionValue: b.conditionValue,
		TargetField:    targetField,
		Validator:      fv,
	})
	return fv
}

// Validate validates the provided data map
func (v *Validator) Validate(data map[string]interface{}) (map[string]interface{}, map[string]string) {
	result := make(map[string]interface{})
	errors := make(map[string]string)

	// Validate regular fields
	for fieldName, fieldValidator := range v.fields {
		value, exists := data[fieldName]
		if !exists {
			value = nil
		}

		if validatedValue, err := fieldValidator.validate(value); err == nil {
			result[fieldName] = validatedValue
		} else {
			errors[fieldName] = err.Error()
		}
	}

	// Validate conditional fields
	for _, condValidator := range v.conditionalValidators {
		// Check if the condition is met
		conditionValue, exists := data[condValidator.ConditionField]
		if !exists {
			continue
		}

		// If condition matches, validate the target field
		if conditionValue == condValidator.ConditionValue {
			targetValue, targetExists := data[condValidator.TargetField]
			if !targetExists {
				targetValue = nil
			}

			if validatedValue, err := condValidator.Validator.validate(targetValue); err == nil {
				result[condValidator.TargetField] = validatedValue
			} else {
				errors[condValidator.TargetField] = err.Error()
			}
		}
	}

	if len(errors) > 0 {
		return nil, errors
	}

	return result, nil
}

// ValidateWithWarnings validates known fields and returns non-fatal warnings
// for keys that have no validator. Validate keeps its original two-return
// signature for existing callers that do not need warnings.
func (v *Validator) ValidateWithWarnings(data map[string]interface{}) (map[string]interface{}, map[string]string, []string) {
	result, errors := v.Validate(data)
	return result, errors, v.unexpectedKeyWarnings(data, "")
}

func (v *Validator) unexpectedKeyWarnings(data map[string]interface{}, path string) []string {
	known := make(map[string]bool, len(v.fields)+len(v.conditionalValidators)*2)
	for name := range v.fields {
		known[name] = true
	}
	for _, conditional := range v.conditionalValidators {
		known[conditional.ConditionField] = true
		known[conditional.TargetField] = true
	}
	warnings := make([]string, 0)
	for key, value := range data {
		keyPath := key
		if path != "" {
			keyPath = path + "." + key
		}
		if !known[key] {
			warnings = append(warnings, fmt.Sprintf("found unexpected key %q", keyPath))
			continue
		}
		field := v.fields[key]
		if field == nil {
			continue
		}
		for _, rule := range field.rules {
			switch typedRule := rule.(type) {
			case ObjectRule:
				if object, ok := value.(map[string]interface{}); ok {
					warnings = append(warnings, typedRule.validator.unexpectedKeyWarnings(object, keyPath)...)
				}
			case ArrayRule:
				if typedRule.validator == nil {
					continue
				}
				if items, ok := value.([]interface{}); ok {
					for index, item := range items {
						if object, ok := item.(map[string]interface{}); ok {
							warnings = append(warnings, typedRule.validator.unexpectedKeyWarnings(object, fmt.Sprintf("%s[%d]", keyPath, index))...)
						}
					}
				}
			}
		}
	}
	sort.Strings(warnings)
	return warnings
}

// ValidateJSON validates a JSON byte array
func (v *Validator) ValidateJSON(jsonData []byte) (map[string]interface{}, map[string]string) {
	var data map[string]interface{}
	if err := json.Unmarshal(jsonData, &data); err != nil {
		return nil, map[string]string{"_error": "invalId JSON: " + err.Error()}
	}
	return v.Validate(data)
}

// ValidateRequest validates request body
// Returns (data, error)
// If validation errors exist, error contains formatted validation errors as a map
// If no errors, error is nil
func (v *Validator) ValidateRequest(request interface{ Body() ([]byte, error) }) (map[string]interface{}, error) {
	data := make(map[string]interface{})
	body, err := request.Body()
	if err != nil {
		return nil, fmt.Errorf("failed to read body: %w", err)
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	result, errors := v.Validate(data)
	if len(errors) > 0 {
		return nil, fmt.Errorf("validation errors: %v", errors)
	}
	return result, nil
}

// ToJSONSchema converts this validator to a JSON Schema draft 2020-12 object.
// Runtime-only Custom rules are omitted because they cannot be represented by
// portable JSON Schema keywords.
func (v *Validator) ToJSONSchema() map[string]interface{} {
	return v.toJSONSchema(true)
}

func (v *Validator) toJSONSchema(includeDialect bool) map[string]interface{} {
	properties := make(map[string]interface{}, len(v.fields))
	required := make([]string, 0)
	for name, field := range v.fields {
		properties[name] = field.toJSONSchema()
		if field.required {
			required = append(required, name)
		}
	}
	schema := map[string]interface{}{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": true,
	}
	if includeDialect {
		schema["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	}
	if v.description != "" {
		schema["description"] = v.description
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	if len(v.conditionalValidators) > 0 {
		allOf := make([]interface{}, 0, len(v.conditionalValidators))
		for _, conditional := range v.conditionalValidators {
			allOf = append(allOf, map[string]interface{}{
				"if": map[string]interface{}{
					"properties": map[string]interface{}{conditional.ConditionField: map[string]interface{}{"const": conditional.ConditionValue}},
					"required":   []string{conditional.ConditionField},
				},
				"then": map[string]interface{}{
					"properties": map[string]interface{}{conditional.TargetField: conditional.Validator.toJSONSchema()},
				},
			})
		}
		schema["allOf"] = allOf
	}
	return schema
}

// ToJsonSchema is a compatibility spelling for callers that use Json rather
// than JSON in method names.
func (v *Validator) ToJsonSchema() map[string]interface{} { return v.ToJSONSchema() }

// ToJSONSchemaJSON returns an indented .json document for writing to disk or
// emitting from a CLI command.
func (v *Validator) ToJSONSchemaJSON() ([]byte, error) {
	return json.MarshalIndent(v.ToJSONSchema(), "", "  ")
}
