package config

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// With layout.mode: format the line breaks and indents of the input play no part, so there is nothing a
// layout option could preserve: `preserve` is a value of layout.mode as a whole. Some options outside
// `layout` decide about white space that the layout writes itself; these have another default with
// mode: format, and refuse `preserve` there instead of doing something else than it says.

// formatDefaults is what these options are with layout.mode: format when the config does not set them.
var formatDefaults = map[string]string{
	"trailing_whitespace":     "strip",
	"statement_break":         "always",
	"inline_spacing":          "normalize",
	"paren_spacing":           "remove",
	"comma_spacing":           "normalize",
	"cast_spacing":            "remove",
	"comments.align_trailing": "none",
}

// FormatDefaults returns the options that do not take `preserve` with layout.mode: format, and their
// default there.
func FormatDefaults() map[string]string {
	out := make(map[string]string, len(formatDefaults))
	for k, v := range formatDefaults {
		out[k] = v
	}
	return out
}

// removedOptions explains options that earlier versions had.
var removedOptions = map[string]string{
	"layout.indent.normalize":           "was removed: layout.mode: format always writes the indentation",
	"layout.indent.remainder":           "was removed: layout.mode: format always writes the indentation",
	"layout.content.wrap_expressions":   "was removed: layout.mode: format always breaks what is longer than line_length",
	"layout.clauses.exception":          "was removed: it had no effect",
	"layout.content.join_on.first_item": "was removed: the first condition always follows ON (see layout.content.join_on_position)",
}

// CheckValue reports a value the option does not take with this layout mode.
func CheckValue(mode LayoutMode, option, value string) error {
	if value != "preserve" || mode != LayoutFormat {
		return nil
	}
	if d := formatDefaults[option]; d != "" {
		return fmt.Errorf("%s: preserve is not possible with layout.mode: format, which writes the white space itself; use %s (its default there) or another value, or leave the option out", option, d)
	}
	return nil
}

func useFormatDefaults(cfg *Config) {
	_ = eachOption("", reflect.ValueOf(cfg).Elem(), func(name string, v reflect.Value) error {
		if d := formatDefaults[name]; d != "" {
			v.SetString(d)
		}
		return nil
	})
}

// checkLayoutSection refuses layout options without the mode that makes them work.
func checkLayoutSection(doc map[string]any) error {
	section, ok := doc["layout"].(map[string]any)
	if !ok {
		return nil
	}
	if section["mode"] != nil {
		return nil
	}
	var set []string
	for k, v := range section {
		if v != nil {
			set = append(set, k)
		}
	}
	if len(set) == 0 {
		return nil
	}
	sort.Strings(set)
	return fmt.Errorf("layout.%s is set, but layout.mode is not: add `mode: format` to the layout section to have the layout formatted, or delete the section to keep line breaks and indents as written (mode: preserve, the default)", set[0])
}

func checkRemoved(path string, m map[string]any) error {
	for k, v := range m {
		name := path + "." + k
		if why := removedOptions[name]; why != "" {
			return fmt.Errorf("%s %s; delete it", name, why)
		}
		if sub, ok := v.(map[string]any); ok {
			if err := checkRemoved(name, sub); err != nil {
				return err
			}
		}
	}
	return nil
}

// eachOption calls f for every option with a text value, by its dotted name.
func eachOption(path string, v reflect.Value, f func(name string, v reflect.Value) error) error {
	for i := 0; i < v.NumField(); i++ {
		t := v.Type().Field(i)
		key, _, _ := strings.Cut(t.Tag.Get("yaml"), ",")
		if !t.IsExported() || key == "-" || key == "" {
			continue
		}
		name := strings.TrimPrefix(path+"."+key, ".")
		var err error
		switch t.Type.Kind() {
		case reflect.Struct:
			err = eachOption(name, v.Field(i), f)
		case reflect.String:
			err = f(name, v.Field(i))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
