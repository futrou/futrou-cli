package validators

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestMultipleFields(t *testing.T) {
	v := NewValidator()
	v.Field("email").Required().Email()
	v.Field("age").Required().Number().Min(18).Max(100)
	v.Field("status").Optional().String().Enum("active", "inactive")

	result, errors := v.Validate(map[string]interface{}{
		"email":  "test@example.com",
		"age":    25,
		"status": "active",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["email"] != "test@example.com" {
		t.Errorf("Expected email 'test@example.com'")
	}

	if result["age"] != 25 {
		t.Errorf("Expected age 25")
	}
}

func TestConditionalValidation(t *testing.T) {
	// DNS record validator: if type is A, value must be IPv4; if AAAA, must be IPv6
	v := NewValidator()
	v.Field("type").Required().String().Enum("A", "AAAA", "MX", "TXT")
	v.Field("value").Required().String()

	// Add conditional validators
	v.When("type", "A").Then("value").IPv4()
	v.When("type", "AAAA").Then("value").IPv6()
	v.When("type", "MX").Then("value").Domain()
	v.When("type", "TXT").Then("value").String()

	// Test A record with valid IPv4
	_, errors := v.Validate(map[string]interface{}{
		"type":  "A",
		"value": "192.168.1.1",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid A record, got %v", errors)
	}

	// Test A record with invalid IPv4 (should fail)
	_, errors = v.Validate(map[string]interface{}{
		"type":  "A",
		"value": "not-an-ip",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for invalid IPv4 in A record")
	}

	// Test AAAA record with valid IPv6
	_, errors = v.Validate(map[string]interface{}{
		"type":  "AAAA",
		"value": "2001:db8::1",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid AAAA record, got %v", errors)
	}

	// Test AAAA record with IPv4 (should fail)
	_, errors = v.Validate(map[string]interface{}{
		"type":  "AAAA",
		"value": "192.168.1.1",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for IPv4 in AAAA record")
	}

	// Test MX record with valid domain
	_, errors = v.Validate(map[string]interface{}{
		"type":  "MX",
		"value": "mail.example.com",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid MX record, got %v", errors)
	}

	// Test TXT record (just needs to be a string)
	_, errors = v.Validate(map[string]interface{}{
		"type":  "TXT",
		"value": "v=spf1 include:example.com ~all",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid TXT record, got %v", errors)
	}
}

func TestConditionalValidationNoConditionMatch(t *testing.T) {
	v := NewValidator()
	v.Field("status").Required().String().Enum("active", "inactive")
	v.Field("reason").Required().String()

	// If status is inactive, reason is required; but if active, reason shouldn't be validated
	v.When("status", "inactive").Then("reason").MinLength(5)

	// Status is active, so conditional validation should not apply
	_, errors := v.Validate(map[string]interface{}{
		"status": "active",
		"reason": "ok", // Short reason is OK because condition doesn't match
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors when condition doesn't match, got %v", errors)
	}

	// Status is inactive, so conditional validation should apply
	_, errors = v.Validate(map[string]interface{}{
		"status": "inactive",
		"reason": "ok", // Now short reason fails because MinLength(5)
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error when condition matches and rule fails")
	}
}

func TestArrayValidator(t *testing.T) {
	v := NewValidator()
	v.Field("items").Required().Array()

	// Valid array
	_, errors := v.Validate(map[string]interface{}{
		"items": []interface{}{1, 2, 3},
	})
	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid array, got %v", errors)
	}

	// Valid empty array
	_, errors = v.Validate(map[string]interface{}{
		"items": []interface{}{},
	})
	if len(errors) > 0 {
		t.Errorf("Expected no errors for empty array, got %v", errors)
	}

	// Invalid: not an array (should fail)
	_, errors = v.Validate(map[string]interface{}{
		"items": "not-an-array",
	})
	if len(errors) == 0 {
		t.Errorf("Expected validation error for non-array value")
	}

	// Invalid: missing required array
	_, errors = v.Validate(map[string]interface{}{})
	if len(errors) == 0 {
		t.Errorf("Expected validation error for missing required array")
	}
}

func TestObjectValidator(t *testing.T) {
	// Create nested validator for object structure
	nestedValidator := NewValidator()
	nestedValidator.Field("name").Required().String()
	nestedValidator.Field("age").Required().Number().Min(0).Max(150)

	v := NewValidator()
	v.Field("user").Required().Object(nestedValidator)

	// Valid object
	_, errors := v.Validate(map[string]interface{}{
		"user": map[string]interface{}{
			"name": "John",
			"age":  30,
		},
	})
	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid object, got %v", errors)
	}

	// Invalid: missing required field in nested object
	_, errors = v.Validate(map[string]interface{}{
		"user": map[string]interface{}{
			"age": 30,
		},
	})
	if len(errors) == 0 {
		t.Errorf("Expected validation error for missing required nested field")
	}

	// Invalid: invalid field type in nested object
	_, errors = v.Validate(map[string]interface{}{
		"user": map[string]interface{}{
			"name": "John",
			"age":  "not-a-number",
		},
	})
	if len(errors) == 0 {
		t.Errorf("Expected validation error for invalid nested field type")
	}

	// Invalid: not an object (should fail)
	_, errors = v.Validate(map[string]interface{}{
		"user": "not-an-object",
	})
	if len(errors) == 0 {
		t.Errorf("Expected validation error for non-object value")
	}

	// Invalid: missing required object
	_, errors = v.Validate(map[string]interface{}{})
	if len(errors) == 0 {
		t.Errorf("Expected validation error for missing required object")
	}
}

func TestNestedObjectValidator(t *testing.T) {
	// Create validator for address object
	addressValidator := NewValidator()
	addressValidator.Field("street").Required().String()
	addressValidator.Field("city").Required().String()
	addressValidator.Field("zipcode").Required().String()

	// Create validator for user object with nested address
	userValidator := NewValidator()
	userValidator.Field("name").Required().String()
	userValidator.Field("email").Required().Email()
	userValidator.Field("address").Required().Object(addressValidator)

	// Main validator
	v := NewValidator()
	v.Field("users").Required().Array()
	v.Field("primaryUser").Required().Object(userValidator)

	// Valid nested structure
	_, errors := v.Validate(map[string]interface{}{
		"users": []interface{}{
			map[string]interface{}{
				"name": "John",
			},
		},
		"primaryUser": map[string]interface{}{
			"name":  "Alice",
			"email": "alice@example.com",
			"address": map[string]interface{}{
				"street":  "123 Main St",
				"city":    "Springfield",
				"zipcode": "12345",
			},
		},
	})
	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid nested structure, got %v", errors)
	}

	// Invalid: missing required nested address field
	_, errors = v.Validate(map[string]interface{}{
		"users": []interface{}{},
		"primaryUser": map[string]interface{}{
			"name":  "Alice",
			"email": "alice@example.com",
			"address": map[string]interface{}{
				"street": "123 Main St",
				"city":   "Springfield",
				// Missing zipcode
			},
		},
	})
	if len(errors) == 0 {
		t.Errorf("Expected validation error for missing nested address field")
	}
}

func TestOptionalArrayValidator(t *testing.T) {
	v := NewValidator()
	v.Field("tags").Optional().Array()

	// Valid: omitted optional array
	_, errors := v.Validate(map[string]interface{}{})
	if len(errors) > 0 {
		t.Errorf("Expected no errors when optional array is omitted, got %v", errors)
	}

	// Valid: array present
	_, errors = v.Validate(map[string]interface{}{
		"tags": []interface{}{"a", "b", "c"},
	})
	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid array, got %v", errors)
	}
}

func TestOptionalObjectValidator(t *testing.T) {
	nestedValidator := NewValidator()
	nestedValidator.Field("name").Required().String()

	v := NewValidator()
	v.Field("metadata").Optional().Object(nestedValidator)

	// Valid: omitted optional object
	_, errors := v.Validate(map[string]interface{}{})
	if len(errors) > 0 {
		t.Errorf("Expected no errors when optional object is omitted, got %v", errors)
	}

	// Valid: object present
	_, errors = v.Validate(map[string]interface{}{
		"metadata": map[string]interface{}{
			"name": "test",
		},
	})
	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid object, got %v", errors)
	}
}

func TestToJSONSchema(t *testing.T) {
	v := NewValidator()
	v.Description("Example validator.")
	item := NewValidator()
	item.Field("port").Required().Number().Min(1).Max(65535)
	v.Field("name").Required().String().MinLength(1).MaxLength(255)
	v.Field("ports").Optional().Array(item)

	schema := v.ToJSONSchema()
	if schema["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Fatalf("unexpected draft: %v", schema["$schema"])
	}
	if schema["description"] != "Example validator." {
		t.Fatalf("unexpected root description: %#v", schema)
	}
	properties := schema["properties"].(map[string]interface{})
	name := properties["name"].(map[string]interface{})
	if name["type"] != "string" || name["minLength"] != 1 {
		t.Fatalf("unexpected name schema: %#v", name)
	}
	ports := properties["ports"].(map[string]interface{})
	items := ports["items"].(map[string]interface{})
	if _, ok := items["$schema"]; ok {
		t.Fatalf("nested schema must not repeat $schema: %#v", items)
	}
	itemProperties := items["properties"].(map[string]interface{})
	if itemProperties["port"].(map[string]interface{})["maximum"] != float64(65535) {
		t.Fatalf("unexpected item schema: %#v", items)
	}

	data, err := v.ToJSONSchemaJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(data) {
		t.Fatalf("schema is not JSON: %s", data)
	}
}

func TestArrayValidatorAppliesItemValidator(t *testing.T) {
	itemValidator := NewValidator()
	itemValidator.Field("port").Required().Number().Min(1).Max(65535)
	v := NewValidator()
	v.Field("targets").Required().Array(itemValidator)

	if _, errors := v.Validate(map[string]interface{}{"targets": []interface{}{map[string]interface{}{"port": float64(443)}}}); len(errors) != 0 {
		t.Fatalf("expected valid array items, got %v", errors)
	}
	if _, errors := v.Validate(map[string]interface{}{"targets": []interface{}{map[string]interface{}{"port": float64(0)}}}); len(errors) == 0 {
		t.Fatal("expected invalid nested item to fail")
	}
}

func TestValidateWithWarningsReportsUnexpectedKeysWithoutFailing(t *testing.T) {
	itemValidator := NewValidator()
	itemValidator.Field("name").Required().String()
	v := NewValidator()
	v.Field("items").Required().Array(itemValidator)

	_, errors, warnings := v.ValidateWithWarnings(map[string]interface{}{
		"items":   []interface{}{map[string]interface{}{"name": "api", "extra": true}},
		"unknown": true,
	})
	if len(errors) != 0 {
		t.Fatalf("unexpected validation errors: %v", errors)
	}
	if len(warnings) != 2 {
		t.Fatalf("expected two warnings, got %v", warnings)
	}
	if warnings[0] != `found unexpected key "items[0].extra"` && warnings[1] != `found unexpected key "items[0].extra"` {
		t.Fatalf("missing nested warning: %v", warnings)
	}
}

// check runs a single-field validator and returns the field's error message.
func check(build func(*FieldValidator) *FieldValidator, value interface{}) string {
	v := NewValidator()
	build(v.Field("f"))
	_, errs := v.Validate(map[string]interface{}{"f": value})
	return errs["f"]
}

type fakeRequest struct {
	body string
	err  error
}

func (f fakeRequest) Body() ([]byte, error) { return []byte(f.body), f.err }

func TestValidateJSONAndValidateRequest(t *testing.T) {
	v := NewValidator()
	v.Field("name").Required().String()
	v.Field("port").Optional().Integer()

	if got, errs := v.ValidateJSON([]byte(`{"name":"web","port":80}`)); len(errs) != 0 || got["name"] != "web" {
		t.Fatalf("valid JSON: %v %v", got, errs)
	}
	if _, errs := v.ValidateJSON([]byte(`{"port":1.5}`)); errs["name"] == "" || errs["port"] == "" {
		t.Fatalf("every field error is reported: %v", errs)
	}
	if _, errs := v.ValidateJSON([]byte(`{nope`)); !strings.Contains(errs["_error"], "JSON") {
		t.Fatalf("malformed JSON: %v", errs)
	}

	if got, err := v.ValidateRequest(fakeRequest{body: `{"name":"web"}`}); err != nil || got["name"] != "web" {
		t.Fatalf("valid request: %v %v", got, err)
	}
	if _, err := v.ValidateRequest(fakeRequest{body: `{"name":"web"`}); err == nil || !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("malformed body: %v", err)
	}
	if _, err := v.ValidateRequest(fakeRequest{body: `{}`}); err == nil || !strings.Contains(err.Error(), "validation errors") {
		t.Fatalf("invalid body: %v", err)
	}
	if _, err := v.ValidateRequest(fakeRequest{err: errors.New("closed")}); err == nil || !strings.Contains(err.Error(), "failed to read body") {
		t.Fatalf("unreadable body: %v", err)
	}
}

func TestJSONSchemaGeneration(t *testing.T) {
	inner := NewValidator()
	inner.Field("id").Required().Integer().Min(1).Max(9)
	v := NewValidator().Description("A thing.")
	v.Field("name").Description("Its name.").Required().String().MinLength(2).MaxLength(8).Regex(`^[a-z]+$`)
	v.Field("price").Optional().Number().Decimal(2)
	v.Field("kind").Optional().Enum("a", "b")
	v.Field("other").Optional().NotEnum("x")
	v.Field("email").Optional().Email()
	v.Field("day").Optional().Date()
	v.Field("at").Optional().DateTime()
	v.Field("link").Optional().URL()
	v.Field("uid").Optional().UUID()
	v.Field("v4").Optional().IPv4()
	v.Field("v6").Optional().IPv6()
	v.Field("addr").Optional().IP()
	v.Field("host").Optional().Domain()
	v.Field("flag").Optional().Bool()
	v.Field("notstr").Optional().NotString()
	v.Field("notnum").Optional().NotNumber()
	v.Field("items").Optional().Array(inner)
	v.Field("obj").Optional().Object(inner)

	schema := v.ToJSONSchema()
	if schema["$schema"] == nil || schema["description"] != "A thing." {
		t.Fatalf("schema header = %v", schema)
	}
	props := schema["properties"].(map[string]interface{})
	name := props["name"].(map[string]interface{})
	if name["type"] != "string" || name["minLength"] != 2 || name["maxLength"] != 8 || name["pattern"] != "^[a-z]+$" || name["description"] != "Its name." {
		t.Fatalf("name = %v", name)
	}
	for field, format := range map[string]string{"email": "email", "day": "date", "at": "date-time", "link": "uri", "uid": "uuid", "v4": "ipv4", "v6": "ipv6", "addr": "ip", "host": "hostname"} {
		if got := props[field].(map[string]interface{}); got["type"] != "string" || got["format"] != format {
			t.Errorf("%s = %v, want format %s", field, got, format)
		}
	}
	if got := props["price"].(map[string]interface{}); got["type"] != "number" || got["multipleOf"] != 0.01 {
		t.Errorf("price = %v", got)
	}
	if got := props["flag"].(map[string]interface{}); got["type"] != "boolean" {
		t.Errorf("flag = %v", got)
	}
	if got := props["kind"].(map[string]interface{}); got["enum"] == nil {
		t.Errorf("kind = %v", got)
	}
	if got := props["other"].(map[string]interface{}); got["not"] == nil {
		t.Errorf("other = %v", got)
	}
	if got := props["notstr"].(map[string]interface{}); got["not"].(map[string]interface{})["type"] != "string" {
		t.Errorf("notstr = %v", got)
	}
	if got := props["notnum"].(map[string]interface{}); got["not"].(map[string]interface{})["type"] != "number" {
		t.Errorf("notnum = %v", got)
	}
	items := props["items"].(map[string]interface{})
	if items["type"] != "array" || items["items"].(map[string]interface{})["properties"] == nil {
		t.Errorf("items = %v", items)
	}
	if got := props["obj"].(map[string]interface{}); got["properties"] == nil {
		t.Errorf("an object field inlines its properties: %v", got)
	}
	id := items["items"].(map[string]interface{})["properties"].(map[string]interface{})["id"].(map[string]interface{})
	if id["type"] != "integer" || id["minimum"] != float64(1) || id["maximum"] != float64(9) {
		t.Errorf("id = %v", id)
	}
	if required, _ := schema["required"].([]string); len(required) != 1 || required[0] != "name" {
		t.Errorf("required = %v", schema["required"])
	}
	if _, ok := items["items"].(map[string]interface{})["$schema"]; ok {
		t.Error("nested schemas must not repeat the dialect")
	}

	data, err := v.ToJSONSchemaJSON()
	if err != nil || !json.Valid(data) {
		t.Fatalf("schema JSON: %v", err)
	}
	if !reflect.DeepEqual(v.ToJsonSchema(), v.ToJSONSchema()) {
		t.Fatal("ToJsonSchema is an alias of ToJSONSchema")
	}
	if decimalMultiple(0) != 1 || decimalMultiple(3) != 0.001 {
		t.Fatal("decimalMultiple")
	}
}

func TestConditionalValidatorEdgeCases(t *testing.T) {
	v := NewValidator()
	v.Field("type").Required().String()
	v.When("type", "http").Then("url").Required().URL()
	// the condition field is absent: the conditional rule is skipped
	w := NewValidator()
	w.When("type", "http").Then("url").Required()
	if _, errs := w.Validate(map[string]interface{}{}); len(errs) != 0 {
		t.Fatalf("no condition field, no rule: %v", errs)
	}
	if _, errs := v.Validate(map[string]interface{}{"type": "http"}); errs["url"] == "" {
		t.Fatalf("a matching condition makes the field required: %v", errs)
	}
	if got, errs := v.Validate(map[string]interface{}{"type": "http", "url": "https://a.com"}); len(errs) != 0 || got["url"] != "https://a.com" {
		t.Fatalf("valid conditional value: %v %v", got, errs)
	}
	if _, errs := v.Validate(map[string]interface{}{"type": "tcp"}); len(errs) != 0 {
		t.Fatalf("another condition value skips the rule: %v", errs)
	}
}
