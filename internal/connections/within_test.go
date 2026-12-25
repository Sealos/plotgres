package connections

import (
	"reflect"
	"testing"
)

// What a file says of a connection is all that counts, also about a setting that came later.
func TestEverySettingIsGiven(t *testing.T) {
	var want settings
	fill(t, reflect.ValueOf(&want).Elem())
	in := input{settings: want}
	in.giveAll()
	in.complete(settings{})
	if !reflect.DeepEqual(in.settings, want) {
		t.Errorf("it is\n%+v\nand not\n%+v", in.settings, want)
	}
	// Nor does something of the stored ones come back that a file leaves out.
	in = input{}
	in.giveAll()
	in.complete(want)
	if in.settings.AllowSQLHelp || in.settings.ForbidPublicLinks || in.settings.AllowServerPrograms {
		t.Errorf("stored settings came back: %+v", in.settings)
	}
}

// fill gives every field a value that is not the usual one.
func fill(t *testing.T, v reflect.Value) {
	t.Helper()
	for i := range v.NumField() {
		switch f := v.Field(i); f.Kind() { //nolint:exhaustive // The rest is refused.
		case reflect.Struct:
			fill(t, f)
		case reflect.String:
			f.SetString("x")
		case reflect.Int:
			f.SetInt(7)
		case reflect.Bool:
			f.SetBool(true)
		default:
			t.Fatalf("the field %s has a type that this test does not know", v.Type().Field(i).Name)
		}
	}
}
