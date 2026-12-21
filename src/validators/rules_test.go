package validators

import (
	"errors"
	"strings"
	"testing"
)

func TestStringValidator(t *testing.T) {
	v := NewValidator()
	v.Field("name").Required().String()

	result, errors := v.Validate(map[string]interface{}{
		"name": "John",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["name"] != "John" {
		t.Errorf("Expected 'John', got %v", result["name"])
	}
}

func TestNumberValidator(t *testing.T) {
	v := NewValidator()
	v.Field("age").Required().Number().Min(0).Max(120)

	result, errors := v.Validate(map[string]interface{}{
		"age": 25,
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["age"] != 25 {
		t.Errorf("Expected 25, got %v", result["age"])
	}
}

func TestNumberValidatorFailsOnMinimum(t *testing.T) {
	v := NewValidator()
	v.Field("age").Required().Number().Min(18)

	_, errors := v.Validate(map[string]interface{}{
		"age": 10,
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for age < 18")
	}
}

func TestIntegerAndRangeValidator(t *testing.T) {
	v := NewValidator()
	v.Field("port").Required().Integer().Range(1, 65535)

	if _, errors := v.Validate(map[string]interface{}{"port": float64(443)}); len(errors) != 0 {
		t.Fatalf("expected integer in range to validate, got %v", errors)
	}
	for _, value := range []interface{}{float64(443.5), "443", float64(70000)} {
		if _, errors := v.Validate(map[string]interface{}{"port": value}); len(errors) == 0 {
			t.Errorf("expected %v to fail integer/range validation", value)
		}
	}
}

func TestEmailValidator(t *testing.T) {
	v := NewValidator()
	v.Field("email").Required().Email()

	result, errors := v.Validate(map[string]interface{}{
		"email": "test@example.com",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["email"] != "test@example.com" {
		t.Errorf("Expected 'test@example.com', got %v", result["email"])
	}
}

func TestEmailValidatorFailsOnInvalid(t *testing.T) {
	v := NewValidator()
	v.Field("email").Required().Email()

	_, errors := v.Validate(map[string]interface{}{
		"email": "invalid-email",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for invalid email")
	}
}

func TestBoolValidator(t *testing.T) {
	tests := []struct {
		name  string
		input interface{}
		valid bool
	}{
		{"bool true", true, true},
		{"bool false", false, true},
		{"float64 1", float64(1), true},
		{"float64 0", float64(0), true},
		{"string true", "true", true},
		{"string false", "false", true},
		{"string yes", "yes", true},
		{"string no", "no", true},
		{"string 1", "1", true},
		{"string 0", "0", true},
		{"invalid float", float64(2), false},
		{"invalid string", "maybe", false},
	}

	for _, tt := range tests {
		v := NewValidator()
		v.Field("enabled").Required().Bool()

		_, errors := v.Validate(map[string]interface{}{
			"enabled": tt.input,
		})

		hasError := len(errors) > 0
		if hasError != !tt.valid {
			t.Errorf("%s: expected valid=%v, got hasError=%v", tt.name, tt.valid, hasError)
		}
	}
}

func TestIPv4Validator(t *testing.T) {
	v := NewValidator()
	v.Field("ip").Required().IPv4()

	result, errors := v.Validate(map[string]interface{}{
		"ip": "192.168.1.1",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["ip"] != "192.168.1.1" {
		t.Errorf("Expected '192.168.1.1', got %v", result["ip"])
	}
}

func TestIPv4ValidatorFailsOnIPv6(t *testing.T) {
	v := NewValidator()
	v.Field("ip").Required().IPv4()

	_, errors := v.Validate(map[string]interface{}{
		"ip": "2001:db8::1",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for IPv6 address with IPv4 validator")
	}
}

func TestIPv6Validator(t *testing.T) {
	v := NewValidator()
	v.Field("ip").Required().IPv6()

	result, errors := v.Validate(map[string]interface{}{
		"ip": "2001:db8::1",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["ip"] != "2001:db8::1" {
		t.Errorf("Expected '2001:db8::1', got %v", result["ip"])
	}
}

func TestIPValidator(t *testing.T) {
	v := NewValidator()
	v.Field("ip").Required().IP()

	// Test IPv4
	_, errors := v.Validate(map[string]interface{}{
		"ip": "192.168.1.1",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for IPv4, got %v", errors)
	}

	// Test IPv6
	_, errors = v.Validate(map[string]interface{}{
		"ip": "2001:db8::1",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for IPv6, got %v", errors)
	}
}

func TestEnumValidator(t *testing.T) {
	v := NewValidator()
	v.Field("status").Required().String().Enum("active", "inactive", "pending")

	result, errors := v.Validate(map[string]interface{}{
		"status": "active",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["status"] != "active" {
		t.Errorf("Expected 'active', got %v", result["status"])
	}
}

func TestEnumValidatorFailsOnInvalid(t *testing.T) {
	v := NewValidator()
	v.Field("status").Required().String().Enum("active", "inactive")

	_, errors := v.Validate(map[string]interface{}{
		"status": "unknown",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for invalid enum value")
	}
}

func TestNotEnumValidator(t *testing.T) {
	v := NewValidator()
	v.Field("status").Required().String().NotEnum("deleted", "archived")

	result, errors := v.Validate(map[string]interface{}{
		"status": "active",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["status"] != "active" {
		t.Errorf("Expected 'active', got %v", result["status"])
	}
}

func TestNotEnumValidatorFailsOnDisallowed(t *testing.T) {
	v := NewValidator()
	v.Field("status").Required().String().NotEnum("deleted", "archived")

	_, errors := v.Validate(map[string]interface{}{
		"status": "deleted",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for disallowed enum value")
	}
}

func TestDateValidator(t *testing.T) {
	v := NewValidator()
	v.Field("birthdate").Required().Date()

	result, errors := v.Validate(map[string]interface{}{
		"birthdate": "1990-05-15",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["birthdate"] != "1990-05-15" {
		t.Errorf("Expected '1990-05-15', got %v", result["birthdate"])
	}
}

func TestDateValidatorFailsOnInvalid(t *testing.T) {
	v := NewValidator()
	v.Field("birthdate").Required().Date()

	_, errors := v.Validate(map[string]interface{}{
		"birthdate": "05/15/1990",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for invalid date format")
	}
}

func TestDateTimeValidator(t *testing.T) {
	v := NewValidator()
	v.Field("timestamp").Required().DateTime()

	result, errors := v.Validate(map[string]interface{}{
		"timestamp": "2023-05-15T10:30:00Z",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["timestamp"] != "2023-05-15T10:30:00Z" {
		t.Errorf("Expected '2023-05-15T10:30:00Z', got %v", result["timestamp"])
	}
}

func TestURLValidator(t *testing.T) {
	v := NewValidator()
	v.Field("website").Required().URL()

	result, errors := v.Validate(map[string]interface{}{
		"website": "https://example.com",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["website"] != "https://example.com" {
		t.Errorf("Expected 'https://example.com', got %v", result["website"])
	}
}

func TestURLValidatorFailsOnInvalid(t *testing.T) {
	v := NewValidator()
	v.Field("website").Required().URL()

	_, errors := v.Validate(map[string]interface{}{
		"website": "not a url",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for invalid URL")
	}
}

func TestUUIDValidator(t *testing.T) {
	v := NewValidator()
	v.Field("id").Required().UUID()

	result, errors := v.Validate(map[string]interface{}{
		"id": "550e8400-e29b-41d4-a716-446655440000",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["id"] != "550e8400-e29b-41d4-a716-446655440000" {
		t.Errorf("Expected UUID, got %v", result["id"])
	}
}

func TestUUIDValidatorFailsOnInvalid(t *testing.T) {
	v := NewValidator()
	v.Field("id").Required().UUID()

	_, errors := v.Validate(map[string]interface{}{
		"id": "not-a-uuid",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for invalid UUID")
	}
}

func TestNotStringValidator(t *testing.T) {
	v := NewValidator()
	v.Field("value").Required().NotString()

	result, errors := v.Validate(map[string]interface{}{
		"value": 42,
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for non-string, got %v", errors)
	}

	if result["value"] != 42 {
		t.Errorf("Expected 42, got %v", result["value"])
	}
}

func TestNotStringValidatorFailsOnString(t *testing.T) {
	v := NewValidator()
	v.Field("value").Required().NotString()

	_, errors := v.Validate(map[string]interface{}{
		"value": "a string",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for string value")
	}
}

func TestNotNumberValidator(t *testing.T) {
	v := NewValidator()
	v.Field("value").Required().NotNumber()

	result, errors := v.Validate(map[string]interface{}{
		"value": "hello",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for non-number string, got %v", errors)
	}

	if result["value"] != "hello" {
		t.Errorf("Expected 'hello', got %v", result["value"])
	}
}

func TestNotNumberValidatorFailsOnNumber(t *testing.T) {
	v := NewValidator()
	v.Field("value").Required().NotNumber()

	_, errors := v.Validate(map[string]interface{}{
		"value": 42,
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for numeric value")
	}
}

func TestNotNumberValidatorFailsOnNumericString(t *testing.T) {
	v := NewValidator()
	v.Field("value").Required().NotNumber()

	_, errors := v.Validate(map[string]interface{}{
		"value": "42",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for numeric string")
	}
}

func TestMinMaxLength(t *testing.T) {
	v := NewValidator()
	v.Field("code").Required().String().MinLength(3).MaxLength(5)

	// Valid
	_, errors := v.Validate(map[string]interface{}{
		"code": "ABC",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for valid length, got %v", errors)
	}

	// Too short
	_, errors = v.Validate(map[string]interface{}{
		"code": "AB",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for string too short")
	}

	// Too long
	_, errors = v.Validate(map[string]interface{}{
		"code": "ABCDEF",
	})

	if len(errors) == 0 {
		t.Errorf("Expected validation error for string too long")
	}
}

func TestRulesAcceptAndRejectValues(t *testing.T) {
	for name, tc := range map[string]struct {
		build   func(*FieldValidator) *FieldValidator
		value   interface{}
		wantErr string // substring; empty means the value must be accepted
	}{
		"regex match":              {func(f *FieldValidator) *FieldValidator { return f.Required().Regex(`^[a-z]+$`) }, "abc", ""},
		"regex mismatch":           {func(f *FieldValidator) *FieldValidator { return f.Required().Regex(`^[a-z]+$`) }, "ABC", "required format"},
		"regex not a string":       {func(f *FieldValidator) *FieldValidator { return f.Required().Regex(`x`) }, 5, "must be a string"},
		"no-regex ok":              {func(f *FieldValidator) *FieldValidator { return f.Required().NoRegex(`\s`) }, "abc", ""},
		"no-regex hit":             {func(f *FieldValidator) *FieldValidator { return f.Required().NoRegex(`\s`) }, "a b", "must not match"},
		"no-regex not a string":    {func(f *FieldValidator) *FieldValidator { return f.Required().NoRegex(`x`) }, 5, "must be a string"},
		"decimal ok":               {func(f *FieldValidator) *FieldValidator { return f.Required().Decimal(2) }, 1.25, ""},
		"decimal integer":          {func(f *FieldValidator) *FieldValidator { return f.Required().Decimal(2) }, 7, ""},
		"decimal int64":            {func(f *FieldValidator) *FieldValidator { return f.Required().Decimal(0) }, int64(7), ""},
		"decimal too many places":  {func(f *FieldValidator) *FieldValidator { return f.Required().Decimal(2) }, 1.255, "at most 2 decimal"},
		"decimal string":           {func(f *FieldValidator) *FieldValidator { return f.Required().Decimal(1) }, "1.5", ""},
		"decimal bad string":       {func(f *FieldValidator) *FieldValidator { return f.Required().Decimal(1) }, "abc", "must be a number"},
		"decimal two dots":         {func(f *FieldValidator) *FieldValidator { return f.Required().Decimal(1) }, "1.2.3", "must be a number"},
		"decimal wrong type":       {func(f *FieldValidator) *FieldValidator { return f.Required().Decimal(1) }, true, "must be a number"},
		"min int":                  {func(f *FieldValidator) *FieldValidator { return f.Required().Min(5) }, 4, "at least 5"},
		"min int64":                {func(f *FieldValidator) *FieldValidator { return f.Required().Min(5) }, int64(5), ""},
		"min string":               {func(f *FieldValidator) *FieldValidator { return f.Required().Min(5) }, "6", ""},
		"min bad string":           {func(f *FieldValidator) *FieldValidator { return f.Required().Min(5) }, "x", "must be a number"},
		"min wrong type":           {func(f *FieldValidator) *FieldValidator { return f.Required().Min(5) }, []int{}, "must be a number"},
		"max int":                  {func(f *FieldValidator) *FieldValidator { return f.Required().Max(5) }, 6, "at most 5"},
		"max int64":                {func(f *FieldValidator) *FieldValidator { return f.Required().Max(5) }, int64(5), ""},
		"max string":               {func(f *FieldValidator) *FieldValidator { return f.Required().Max(5) }, "4", ""},
		"max bad string":           {func(f *FieldValidator) *FieldValidator { return f.Required().Max(5) }, "x", "must be a number"},
		"max wrong type":           {func(f *FieldValidator) *FieldValidator { return f.Required().Max(5) }, true, "must be a number"},
		"integer whole float":      {func(f *FieldValidator) *FieldValidator { return f.Required().Integer() }, float64(3), ""},
		"integer fraction":         {func(f *FieldValidator) *FieldValidator { return f.Required().Integer() }, 3.5, "must be an integer"},
		"integer int64":            {func(f *FieldValidator) *FieldValidator { return f.Required().Integer() }, int64(3), ""},
		"integer huge float":       {func(f *FieldValidator) *FieldValidator { return f.Required().Integer() }, 1e30, "must be an integer"},
		"integer string":           {func(f *FieldValidator) *FieldValidator { return f.Required().Integer() }, "3", "must be an integer"},
		"number int":               {func(f *FieldValidator) *FieldValidator { return f.Required().Number() }, 3, ""},
		"number string":            {func(f *FieldValidator) *FieldValidator { return f.Required().Number() }, "x", "invalid syntax"},
		"domain ok":                {func(f *FieldValidator) *FieldValidator { return f.Required().Domain() }, "example.com", ""},
		"domain bad":               {func(f *FieldValidator) *FieldValidator { return f.Required().Domain() }, "not a domain", "domain"},
		"domain not a string":      {func(f *FieldValidator) *FieldValidator { return f.Required().Domain() }, 4, "string"},
		"max length not a string":  {func(f *FieldValidator) *FieldValidator { return f.Required().MaxLength(3) }, 1234, "must be a string"},
		"max length too long":      {func(f *FieldValidator) *FieldValidator { return f.Required().MaxLength(3) }, "abcd", "at most 3"},
		"min length too short":     {func(f *FieldValidator) *FieldValidator { return f.Required().MinLength(3) }, "ab", "at least 3"},
		"ipv4 not a string":        {func(f *FieldValidator) *FieldValidator { return f.Required().IPv4() }, 4, "string"},
		"ipv4 garbage":             {func(f *FieldValidator) *FieldValidator { return f.Required().IPv4() }, "999.1.1.1", "IPv4"},
		"ipv6 not a string":        {func(f *FieldValidator) *FieldValidator { return f.Required().IPv6() }, 4, "string"},
		"ipv6 garbage":             {func(f *FieldValidator) *FieldValidator { return f.Required().IPv6() }, "zzz", "IPv6"},
		"ipv6 given ipv4":          {func(f *FieldValidator) *FieldValidator { return f.Required().IPv6() }, "1.2.3.4", "IPv6"},
		"ip not a string":          {func(f *FieldValidator) *FieldValidator { return f.Required().IP() }, 4, "string"},
		"ip garbage":               {func(f *FieldValidator) *FieldValidator { return f.Required().IP() }, "nope", "IPv4 or IPv6"},
		"url not a string":         {func(f *FieldValidator) *FieldValidator { return f.Required().URL() }, 4, "string"},
		"url without a host":       {func(f *FieldValidator) *FieldValidator { return f.Required().URL() }, "https://", "scheme and host"},
		"url unparsable":           {func(f *FieldValidator) *FieldValidator { return f.Required().URL() }, "http://[::1", "valid URL"},
		"not-number wrong kind ok": {func(f *FieldValidator) *FieldValidator { return f.Required().NotNumber() }, true, ""},
		"not-number float":         {func(f *FieldValidator) *FieldValidator { return f.Required().NotNumber() }, 1.5, "must not be a number"},
		"date not a string":        {func(f *FieldValidator) *FieldValidator { return f.Required().Date() }, 5, "must be a string"},
		"required blank string":    {func(f *FieldValidator) *FieldValidator { return f.Required() }, "   ", "required"},
		"custom ok": {func(f *FieldValidator) *FieldValidator {
			return f.Required().Custom(func(interface{}) error { return nil })
		}, "x", ""},
		"custom fails": {func(f *FieldValidator) *FieldValidator {
			return f.Required().Custom(func(interface{}) error { return errors.New("nope") })
		}, "x", "nope"},
	} {
		t.Run(name, func(t *testing.T) {
			got := check(tc.build, tc.value)
			if tc.wantErr == "" && got != "" {
				t.Fatalf("value %v must be accepted, got %q", tc.value, got)
			}
			if tc.wantErr != "" && !strings.Contains(got, tc.wantErr) {
				t.Fatalf("error for %v = %q, want it to contain %q", tc.value, got, tc.wantErr)
			}
		})
	}
}

func TestRuleNamesAndOptionalEmptyValues(t *testing.T) {
	if (FuncRule{}).String() != "custom" {
		t.Fatal("custom rules are named custom")
	}
	if (BaseRule{name: "x"}).String() != "x" {
		t.Fatal("a rule reports its name")
	}
	v := NewValidator()
	v.Field("opt").Optional().MinLength(5)
	if got, errs := v.Validate(map[string]interface{}{"opt": ""}); len(errs) != 0 || got["opt"] != "" {
		t.Fatalf("an empty optional value skips the rules: %v %v", got, errs)
	}
	if got, errs := v.Validate(map[string]interface{}{}); len(errs) != 0 || got["opt"] != nil {
		t.Fatalf("a missing optional value is fine: %v %v", got, errs)
	}
}
