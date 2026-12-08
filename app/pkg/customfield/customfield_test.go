package customfield_test

import (
	"testing"

	"github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/customfield"
)

func TestIsValidType(t *testing.T) {
	assert.RegisterT(t)
	for _, typ := range []string{customfield.TypeText, customfield.TypeNumber, customfield.TypeVersion, customfield.TypeBoolean} {
		assert.Expect(customfield.IsValidType(typ)).IsTrue()
	}
	assert.Expect(customfield.IsValidType("string")).IsFalse()
	assert.Expect(customfield.IsValidType("")).IsFalse()
}

func TestIsValidKey(t *testing.T) {
	assert.RegisterT(t)
	valid := []string{"version", "bug_version", "v2", "a", "internal_severity_1"}
	for _, key := range valid {
		if !customfield.IsValidKey(key) {
			t.Errorf("expected key to be valid: %q", key)
		}
	}
	invalid := []string{"Version", "1version", "has-dash", "has space", "", "a very long key that exceeds the maximum allowed length of sixty four characters indeed yes"}
	for _, key := range invalid {
		if customfield.IsValidKey(key) {
			t.Errorf("expected key to be invalid: %q", key)
		}
	}
}

func TestValidateValue_Version(t *testing.T) {
	assert.RegisterT(t)

	valid := []string{"1.2.3", "0.0.1", "10.20.30", "v1.2.3", "V2.0.0", "1.4.2-rc.1", "2.0.0-beta.2+build.42", "1.2.3+20261208"}
	for _, value := range valid {
		if got := customfield.ValidateValue(customfield.TypeVersion, value); got != "" {
			t.Errorf("expected %q to be a valid version, got reason: %s", value, got)
		}
	}

	invalid := []string{"not-a-version", "abc", "1.2", "v1", "1", "latest", "1.2.3.4"}
	for _, value := range invalid {
		if got := customfield.ValidateValue(customfield.TypeVersion, value); got == "" {
			t.Errorf("expected %q to be an invalid version", value)
		}
	}

	// Empty/blank values are handled by the requiredness layer.
	assert.Expect(customfield.ValidateValue(customfield.TypeVersion, "")).Equals("")
	assert.Expect(customfield.ValidateValue(customfield.TypeVersion, "   ")).Equals("")
}

func TestValidateValue_OtherTypes(t *testing.T) {
	assert.RegisterT(t)

	assert.Expect(customfield.ValidateValue(customfield.TypeNumber, "42")).Equals("")
	assert.Expect(customfield.ValidateValue(customfield.TypeNumber, "3.14")).Equals("")
	assert.Expect(customfield.ValidateValue(customfield.TypeNumber, "not-a-number")).NotEquals("")

	assert.Expect(customfield.ValidateValue(customfield.TypeBoolean, "true")).Equals("")
	assert.Expect(customfield.ValidateValue(customfield.TypeBoolean, "FALSE")).Equals("")
	assert.Expect(customfield.ValidateValue(customfield.TypeBoolean, "yes")).Equals("")
	assert.Expect(customfield.ValidateValue(customfield.TypeBoolean, "maybe")).NotEquals("")

	assert.Expect(customfield.ValidateValue(customfield.TypeText, "any text goes here")).Equals("")
	tooLong := make([]byte, customfield.MaxValueLength+1)
	for i := range tooLong {
		tooLong[i] = 'x'
	}
	assert.Expect(customfield.ValidateValue(customfield.TypeText, string(tooLong))).NotEquals("")
}

func TestCoerceScalar(t *testing.T) {
	assert.RegisterT(t)

	value, err := customfield.CoerceScalar([]byte(`"1.4.2"`))
	assert.Expect(err).IsNil()
	assert.Expect(value).Equals("1.4.2")

	value, err = customfield.CoerceScalar([]byte(`3`))
	assert.Expect(err).IsNil()
	assert.Expect(value).Equals("3")

	value, err = customfield.CoerceScalar([]byte(`true`))
	assert.Expect(err).IsNil()
	assert.Expect(value).Equals("true")

	value, err = customfield.CoerceScalar([]byte(`null`))
	assert.Expect(err).IsNil()
	assert.Expect(value).Equals("")
}
