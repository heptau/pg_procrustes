package config

import (
	"reflect"
	"testing"
)

// Every option with a fixed set of values must refuse a value outside it: a typo must not
// silently mean something else.
func TestEveryEnumOptionIsValidated(t *testing.T) {
	var walk func(path string, typ reflect.Type, index []int)
	walk = func(path string, typ reflect.Type, index []int) {
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			name := path + "." + f.Name
			idx := append(append([]int(nil), index...), i)
			if !f.IsExported() || f.Tag.Get("yaml") == "-" {
				continue
			}
			switch f.Type.Kind() {
			case reflect.Struct:
				walk(name, f.Type, idx)
			case reflect.String:
				if f.Type.Name() == "string" {
					continue
				}
				cfg := defaultConfig()
				reflect.ValueOf(cfg).Elem().FieldByIndex(idx).SetString("banana")
				if err := Validate(cfg); err == nil {
					t.Errorf("%s (%s) accepts any value", name, f.Type.Name())
				}
			}
		}
	}
	walk("Config", reflect.TypeOf(Config{}), nil)
}

func TestSecondYAMLDocumentIsRefused(t *testing.T) {
	if err := decodeStrict([]byte("blank_lines: max_1\n---\nsemicolons: add\n"), defaultConfig()); err == nil {
		t.Error("a second document was accepted")
	}
	for _, ok := range []string{"---\nblank_lines: max_1\n", "blank_lines: max_1\n---\n"} {
		if err := decodeStrict([]byte(ok), defaultConfig()); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

// A section whose options are all commented out must not wipe what the template set.
func TestEmptySectionKeepsTemplate(t *testing.T) {
	dst := map[string]any{"layout": map[string]any{"line_length": 80}}
	mergeMaps(dst, map[string]any{"layout": nil})
	if dst["layout"] == nil {
		t.Errorf("the template section was lost: %v", dst)
	}
}
