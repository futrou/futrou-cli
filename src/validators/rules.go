package validators

import (
	"fmt"
	"futrou-cli/src/utils"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ValidationRule defines a single valIdation check
type ValidationRule interface {
	Validate(value interface{}) error
	String() string
}

// FuncRule adapts a function to a validation rule. It is useful for fields
// whose validation depends on the shape of nested data, such as arrays of
// polymorphic objects.
type FuncRule struct {
	fn func(interface{}) error
}

func (r FuncRule) Validate(value interface{}) error { return r.fn(value) }

func (r FuncRule) String() string { return "custom" }

// BaseRule is a base for all valIdation rules
type BaseRule struct {
	name     string
	errorMsg string
}

func (r BaseRule) String() string {
	return r.name
}

// RequiredRule valIdates that a value is not empty
type RequiredRule struct {
	BaseRule
}

func (r RequiredRule) Validate(value interface{}) error {
	if value == nil {
		return fmt.Errorf("field is required")
	}
	switch v := value.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("field is required")
		}
	}
	return nil
}

// StringRule valIdates that a value is a string
type StringRule struct {
	BaseRule
}

func (r StringRule) Validate(value interface{}) error {
	_, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}
	return nil
}

// NotStringRule valIdates that a value is NOT a string
type NotStringRule struct {
	BaseRule
}

func (r NotStringRule) Validate(value interface{}) error {
	_, ok := value.(string)
	if ok {
		return fmt.Errorf("must not be a string")
	}
	return nil
}

// NumberRule valIdates that a value is a number
type NumberRule struct {
	BaseRule
}

func (r NumberRule) Validate(value interface{}) error {
	switch v := value.(type) {
	case float64, int, int64:
		return nil
	case string:
		_, err := strconv.ParseFloat(v, 64)
		return err
	default:
		return fmt.Errorf("must be a number")
	}
}

// IntegerRule validates JSON-compatible integer values.
type IntegerRule struct {
	BaseRule
}

func (r IntegerRule) Validate(value interface{}) error {
	if _, ok := integer(value); !ok {
		return fmt.Errorf("must be an integer")
	}
	return nil
}

func integer(value interface{}) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case int64:
		if number > int64(math.MaxInt) || number < int64(math.MinInt) {
			return 0, false
		}
		return int(number), true
	case float64:
		if math.Trunc(number) != number || number > math.MaxInt || number < math.MinInt {
			return 0, false
		}
		return int(number), true
	default:
		return 0, false
	}
}

// EmailRule valIdates email format
type EmailRule struct {
	BaseRule
}

func (r EmailRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}
	const emailRegex = `^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`
	re := regexp.MustCompile(emailRegex)
	if !re.MatchString(s) {
		return fmt.Errorf("must be a valId email")
	}
	return nil
}

// DomainRule valIdates domain name format
type DomainRule struct {
	BaseRule
}

func (r DomainRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}

	// Domain regex pattern: valid domain names with TLD
	const domainRegex = `^(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}$`
	re := regexp.MustCompile(domainRegex)
	if !re.MatchString(s) {
		return fmt.Errorf("must be a valid domain")
	}
	return nil
}

// MinLengthRule valIdates minimum string length
type MinLengthRule struct {
	BaseRule
	length int
}

func (r MinLengthRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}
	if len(s) < r.length {
		return fmt.Errorf("must be at least %d characters", r.length)
	}
	return nil
}

// MaxLengthRule valIdates maximum string length
type MaxLengthRule struct {
	BaseRule
	length int
}

func (r MaxLengthRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}
	if len(s) > r.length {
		return fmt.Errorf("must be at most %d characters", r.length)
	}
	return nil
}

// MinRule valIdates minimum numeric value
type MinRule struct {
	BaseRule
	value float64
}

func (r MinRule) Validate(value interface{}) error {
	var num float64
	switch v := value.(type) {
	case float64:
		num = v
	case int:
		num = float64(v)
	case int64:
		num = float64(v)
	case string:
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return fmt.Errorf("must be a number")
		}
		num = n
	default:
		return fmt.Errorf("must be a number")
	}
	if num < r.value {
		return fmt.Errorf("must be at least %v", r.value)
	}
	return nil
}

// MaxRule valIdates maximum numeric value
type MaxRule struct {
	BaseRule
	value float64
}

func (r MaxRule) Validate(value interface{}) error {
	var num float64
	switch v := value.(type) {
	case float64:
		num = v
	case int:
		num = float64(v)
	case int64:
		num = float64(v)
	case string:
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return fmt.Errorf("must be a number")
		}
		num = n
	default:
		return fmt.Errorf("must be a number")
	}
	if num > r.value {
		return fmt.Errorf("must be at most %v", r.value)
	}
	return nil
}

// RegexRule valIdates against a regex pattern
type RegexRule struct {
	BaseRule
	pattern *regexp.Regexp
}

// NoRegexRule valIdates that a value does NOT match a regex pattern
type NoRegexRule struct {
	BaseRule
	pattern *regexp.Regexp
}

func (r RegexRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}
	if !r.pattern.MatchString(s) {
		return fmt.Errorf("must match the required format")
	}
	return nil
}

func (r NoRegexRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}
	if r.pattern.MatchString(s) {
		return fmt.Errorf("must not match the pattern")
	}
	return nil
}

// DecimalRule valIdates decimal places in numeric values
type DecimalRule struct {
	BaseRule
	decimalPlaces int
}

// EnumRule valIdates that a value is one of allowed values
type EnumRule struct {
	BaseRule
	allowedValues []interface{}
}

// NotEnumRule valIdates that a value is NOT one of disallowed values
type NotEnumRule struct {
	BaseRule
	disallowedValues []interface{}
}

// DateRule valIdates that a value is a valid date (YYYY-MM-DD format)
type DateRule struct {
	BaseRule
}

// DateTimeRule valIdates that a value is a valid datetime (RFC3339 or common formats)
type DateTimeRule struct {
	BaseRule
}

// BoolRule valIdates that a value is a boolean
type BoolRule struct {
	BaseRule
}

// IPv4Rule valIdates that a value is a valid IPv4 address
type IPv4Rule struct {
	BaseRule
}

// IPv6Rule valIdates that a value is a valid IPv6 address
type IPv6Rule struct {
	BaseRule
}

// IPRule valIdates that a value is a valid IPv4 or IPv6 address
type IPRule struct {
	BaseRule
}

// NotNumberRule valIdates that a value is NOT a number
type NotNumberRule struct {
	BaseRule
}

// URLRule valIdates that a value is a valid URL
type URLRule struct {
	BaseRule
}

// UUIDRule valIdates that a value is a valid UUID (v4)
type UUIDRule struct {
	BaseRule
}

// ArrayRule valIdates that a value is an array
type ArrayRule struct {
	BaseRule
	validator *Validator
}

// ObjectRule valIdates that a value is an object with a nested validator
type ObjectRule struct {
	BaseRule
	validator *Validator
}

func (r DecimalRule) Validate(value interface{}) error {
	var numStr string

	// Convert value to string for decimal place checking
	switch v := value.(type) {
	case float64:
		numStr = strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		numStr = strconv.Itoa(v)
	case int64:
		numStr = strconv.FormatInt(v, 10)
	case string:
		numStr = v
	default:
		return fmt.Errorf("must be a number")
	}

	// Check if it's a valid number
	_, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return fmt.Errorf("must be a number")
	}

	// Count decimal places
	parts := strings.Split(numStr, ".")
	if len(parts) > 2 {
		return fmt.Errorf("invalid number format")
	}

	if len(parts) == 2 {
		decimalPart := parts[1]
		if len(decimalPart) > r.decimalPlaces {
			return fmt.Errorf("must have at most %d decimal places", r.decimalPlaces)
		}
	}

	return nil
}

func (r EnumRule) Validate(value interface{}) error {
	for _, allowed := range r.allowedValues {
		if allowed == value {
			return nil
		}
	}

	// Build error message with allowed values
	allowedStrs := make([]string, len(r.allowedValues))
	for i, val := range r.allowedValues {
		allowedStrs[i] = fmt.Sprintf("%v", val)
	}

	return fmt.Errorf("must be one of: %s", strings.Join(allowedStrs, ", "))
}

func (r NotEnumRule) Validate(value interface{}) error {
	for _, disallowed := range r.disallowedValues {
		if disallowed == value {
			// Build error message with disallowed values
			disallowedStrs := make([]string, len(r.disallowedValues))
			for i, val := range r.disallowedValues {
				disallowedStrs[i] = fmt.Sprintf("%v", val)
			}
			return fmt.Errorf("must not be one of: %s", strings.Join(disallowedStrs, ", "))
		}
	}
	return nil
}

func (r DateRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}

	// Try to parse as YYYY-MM-DD format
	_, err := time.Parse("2006-01-02", s)
	if err != nil {
		return fmt.Errorf("must be a valid date (YYYY-MM-DD)")
	}
	return nil
}

func (r DateTimeRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}

	// Try common datetime formats
	formats := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	}

	for _, format := range formats {
		if _, err := time.Parse(format, s); err == nil {
			return nil
		}
	}

	return fmt.Errorf("must be a valid datetime (RFC3339 format)")
}

func (r BoolRule) Validate(value interface{}) error {
	switch v := value.(type) {
	case bool:
		return nil
	case float64:
		// JSON unmarshals numbers as float64, so 0 and 1 are valid
		if v == 0 || v == 1 {
			return nil
		}
		return fmt.Errorf("must be a boolean")
	case string:
		// Accept common boolean string representations
		lower := strings.ToLower(v)
		if lower == "true" || lower == "false" || lower == "1" || lower == "0" || lower == "yes" || lower == "no" {
			return nil
		}
		return fmt.Errorf("must be a boolean (true, false, 1, 0, yes, or no)")
	default:
		return fmt.Errorf("must be a boolean")
	}
}

func (r IPv4Rule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}

	ip := net.ParseIP(s)
	if ip == nil {
		return fmt.Errorf("must be a valid IPv4 address")
	}

	// Check if it's IPv4
	if ip.To4() == nil {
		return fmt.Errorf("must be a valid IPv4 address")
	}

	return nil
}

func (r IPv6Rule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}

	ip := net.ParseIP(s)
	if ip == nil {
		return fmt.Errorf("must be a valid IPv6 address")
	}

	// Check if it's IPv6
	if ip.To4() != nil {
		return fmt.Errorf("must be a valid IPv6 address")
	}

	return nil
}

func (r IPRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}

	ip := net.ParseIP(s)
	if ip == nil {
		return fmt.Errorf("must be a valid IPv4 or IPv6 address")
	}

	return nil
}

func (r NotNumberRule) Validate(value interface{}) error {
	switch v := value.(type) {
	case float64, int, int64:
		return fmt.Errorf("must not be a number")
	case string:
		_, err := strconv.ParseFloat(v, 64)
		if err == nil {
			return fmt.Errorf("must not be a number")
		}
	}
	return nil
}

func (r URLRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}

	parsedURL, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("must be a valid URL")
	}

	// Check that it has a scheme and host
	if parsedURL.Scheme == "" || parsedURL.Host == "" {
		return fmt.Errorf("must be a valid URL with scheme and host")
	}

	return nil
}

func (r UUIDRule) Validate(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}

	if !utils.IsUuid(s) {
		return fmt.Errorf("must be a valid UUID")
	}
	return nil
}

func (r ArrayRule) Validate(value interface{}) error {
	items, ok := value.([]interface{})
	if !ok {
		return fmt.Errorf("must be an array")
	}
	if r.validator == nil {
		return nil
	}
	for i, item := range items {
		object, ok := item.(map[string]interface{})
		if !ok {
			return fmt.Errorf("item %d must be an object", i)
		}
		if _, errors := r.validator.Validate(object); len(errors) > 0 {
			for field, message := range errors {
				return fmt.Errorf("item %d.%s: %s", i, field, message)
			}
		}
	}
	return nil
}

func (r ObjectRule) Validate(value interface{}) error {
	objMap, ok := value.(map[string]interface{})
	if !ok {
		return fmt.Errorf("must be an object")
	}

	// Validate the object using the nested validator
	_, errors := r.validator.Validate(objMap)
	if len(errors) > 0 {
		// Return the first error from nested validation
		for field, errMsg := range errors {
			return fmt.Errorf("%s: %s", field, errMsg)
		}
	}

	return nil
}

func decimalMultiple(places int) float64 {
	multiple := 1.0
	for i := 0; i < places; i++ {
		multiple /= 10
	}
	return multiple
}
