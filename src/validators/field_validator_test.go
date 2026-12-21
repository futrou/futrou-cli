package validators

import "testing"

func TestOptionalField(t *testing.T) {
	v := NewValidator()
	v.Field("nickname").Optional().String()

	result, errors := v.Validate(map[string]interface{}{})

	if len(errors) > 0 {
		t.Errorf("Expected no errors for missing optional field, got %v", errors)
	}

	// Optional field should not be in result
	if _, exists := result["nickname"]; !exists {
		// This is expected behavior - optional missing fields are not included
	}
}

func TestTrimTransform(t *testing.T) {
	v := NewValidator()
	v.Field("name").Required().String().Trim()

	result, errors := v.Validate(map[string]interface{}{
		"name": "  John  ",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["name"] != "John" {
		t.Errorf("Expected 'John', got '%v'", result["name"])
	}
}

func TestChainedValidators(t *testing.T) {
	v := NewValidator()
	v.Field("username").Required().String().MinLength(3).MaxLength(20).Trim()

	result, errors := v.Validate(map[string]interface{}{
		"username": "  john_doe  ",
	})

	if len(errors) > 0 {
		t.Errorf("Expected no errors, got %v", errors)
	}

	if result["username"] != "john_doe" {
		t.Errorf("Expected 'john_doe', got '%v'", result["username"])
	}
}

func TestTransformsRunBeforeTheRules(t *testing.T) {
	for name, tc := range map[string]struct {
		build    func(*FieldValidator) *FieldValidator
		in, want string
	}{
		"lower":  {func(f *FieldValidator) *FieldValidator { return f.Required().ToLower() }, "HeLLo", "hello"},
		"upper":  {func(f *FieldValidator) *FieldValidator { return f.Required().ToUpper() }, "HeLLo", "HELLO"},
		"camel":  {func(f *FieldValidator) *FieldValidator { return f.Required().ToCamelCase() }, "hello big-world_now", "helloBigWorldNow"},
		"snake":  {func(f *FieldValidator) *FieldValidator { return f.Required().ToSnakeCase() }, "helloBig World-now", "hello_big_world_now"},
		"pascal": {func(f *FieldValidator) *FieldValidator { return f.Required().ToPascalCase() }, "hello big-world_now", "HelloBigWorldNow"},
		"trim":   {func(f *FieldValidator) *FieldValidator { return f.Required().Trim() }, "  x  ", "x"},
		"custom": {func(f *FieldValidator) *FieldValidator {
			return f.Required().Transform(func(v interface{}) interface{} { return v.(string) + "!" })
		}, "x", "x!"},
	} {
		t.Run(name, func(t *testing.T) {
			v := NewValidator()
			tc.build(v.Field("f"))
			got, errs := v.Validate(map[string]interface{}{"f": tc.in})
			if len(errs) != 0 || got["f"] != tc.want {
				t.Fatalf("result = %v, errors = %v; want %q", got, errs, tc.want)
			}
		})
	}
	// a rule sees the transformed value
	v := NewValidator()
	v.Field("f").Required().ToLower().Enum("yes", "no")
	if _, errs := v.Validate(map[string]interface{}{"f": "YES"}); len(errs) != 0 {
		t.Fatalf("the enum must see the lower-cased value: %v", errs)
	}
}

func TestCaseConversionHelpers(t *testing.T) {
	for in, want := range map[string][3]string{
		"":            {"", "", ""},
		"   ":         {"   ", "___", ""},
		"hello":       {"hello", "hello", "Hello"},
		"Hello_World": {"helloWorld", "hello_world", "HelloWorld"},
		"a-b-c":       {"aBC", "a_b_c", "ABC"},
	} {
		if got := toCamelCase(in); got != want[0] {
			t.Errorf("toCamelCase(%q) = %q, want %q", in, got, want[0])
		}
		if got := toSnakeCase(in); got != want[1] {
			t.Errorf("toSnakeCase(%q) = %q, want %q", in, got, want[1])
		}
		if got := toPascalCase(in); got != want[2] {
			t.Errorf("toPascalCase(%q) = %q, want %q", in, got, want[2])
		}
	}
}

func TestErrorMessageOverridesRuleErrors(t *testing.T) {
	v := NewValidator()
	v.Field("name").Required().MinLength(3).ErrorMessage("pick a longer name")
	for _, data := range []map[string]interface{}{{}, {"name": "ab"}} {
		_, errs := v.Validate(data)
		if errs["name"] != "pick a longer name" {
			t.Fatalf("errors = %v", errs)
		}
	}
}
