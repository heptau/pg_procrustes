package config

import (
	"fmt"
	"reflect"
	"strings"
)

// An option keeps a value only where the layout engine honours it. The canonical engine does not look
// at the line breaks and indents of the input, so there is nothing `preserve` could keep: these options
// have a value of their own as the default there, and `preserve` is refused instead of doing something
// else than it says.

// canonicalDefaults is what an option is with layout.engine: canonical when the config does not set it.
// `preserve` is no value of any of them there.
var canonicalDefaults = map[string]string{
	"trailing_whitespace":     "strip",
	"statement_break":         "always",
	"inline_spacing":          "normalize",
	"paren_spacing":           "remove",
	"comma_spacing":           "normalize",
	"cast_spacing":            "remove",
	"comments.align_trailing": "none",

	"layout.indent.normalize":                  "change",
	"layout.clauses.break":                     "auto",
	"layout.union.blank_line":                  "none",
	"layout.content.break":                     "auto",
	"layout.content.align":                     "indent",
	"layout.content.when_actions.break":        "auto",
	"layout.content.align_aliases":             "none",
	"layout.content.align_set":                 "none",
	"layout.content.wrap_expressions":          "wrap",
	"layout.content.comma_position":            "end",
	"layout.content.logical_operator_position": "start",
	"layout.content.join_on_position":          "auto",
	"layout.case.break":                        "auto",
	"layout.case.indent":                       "indent",
	"layout.subquery.break":                    "auto",
	"layout.paren_indent.mode":                 "indent",
	"layout.paren_indent.open":                 "same_line",

	"layout.ddl.create_table.break":      "auto",
	"layout.ddl.create_table.align":      "none",
	"layout.ddl.alter_table.break":       "auto",
	"layout.ddl.alter_table.constraints": "auto",
	"layout.ddl.create_view.columns":     "auto",
	"layout.ddl.create_trigger.break":    "auto",
	"layout.ddl.create_policy.break":     "auto",
	"layout.ddl.grant.break":             "auto",
	"layout.ddl.create_type.break":       "auto",
	"layout.ddl.create_sequence.break":   "auto",
	"layout.ddl.create_partition.break":  "auto",
	"layout.ddl.drop.break":              "auto",
	"layout.ddl.create_domain.break":     "auto",
	"layout.ddl.create_extension.break":  "auto",
	"layout.ddl.create_index.break":      "auto",
	"layout.ddl.create_function.params":  "auto",
	"layout.ddl.create_function.options": "auto",

	"layout.dollar_quote.newline_after_open":                             "auto",
	"layout.dollar_quote.newline_before_close":                           "auto",
	"layout.dollar_quote.sql.body_indent":                                "indent",
	"layout.dollar_quote.sql.blank_line_before":                          "remove",
	"layout.dollar_quote.sql.blank_line_after":                           "remove",
	"layout.dollar_quote.plpgsql.keyword_indent":                         "none",
	"layout.dollar_quote.plpgsql.declare.indent":                         "indent",
	"layout.dollar_quote.plpgsql.begin_body.indent":                      "indent",
	"layout.dollar_quote.plpgsql.control_flow.if.body_indent":            "indent",
	"layout.dollar_quote.plpgsql.control_flow.loop.body_indent":          "indent",
	"layout.dollar_quote.plpgsql.control_flow.case.simple.when_indent":   "indent",
	"layout.dollar_quote.plpgsql.control_flow.case.simple.then_break":    "auto",
	"layout.dollar_quote.plpgsql.control_flow.case.simple.then_indent":   "none",
	"layout.dollar_quote.plpgsql.control_flow.case.simple.body_break":    "always",
	"layout.dollar_quote.plpgsql.control_flow.case.simple.body_indent":   "indent",
	"layout.dollar_quote.plpgsql.control_flow.case.searched.when_indent": "indent",
	"layout.dollar_quote.plpgsql.control_flow.case.searched.then_break":  "auto",
	"layout.dollar_quote.plpgsql.control_flow.case.searched.then_indent": "none",
	"layout.dollar_quote.plpgsql.control_flow.case.searched.body_break":  "always",
	"layout.dollar_quote.plpgsql.control_flow.case.searched.body_indent": "indent",
}

// canonicalBlankLines are the defaults of the options for the blank lines inside a block of a body with
// layout.engine: canonical. These lines are not part of the layout it computes, so `preserve` does keep them.
var canonicalBlankLines = map[string]string{
	"layout.dollar_quote.plpgsql.declare.blank_line_before":                    "remove",
	"layout.dollar_quote.plpgsql.declare.blank_line_after":                     "remove",
	"layout.dollar_quote.plpgsql.begin_body.blank_line_before":                 "remove",
	"layout.dollar_quote.plpgsql.begin_body.blank_line_after":                  "remove",
	"layout.dollar_quote.plpgsql.control_flow.if.blank_line_before":            "remove_inside",
	"layout.dollar_quote.plpgsql.control_flow.if.blank_line_after":             "remove",
	"layout.dollar_quote.plpgsql.control_flow.loop.blank_line_before":          "remove_inside",
	"layout.dollar_quote.plpgsql.control_flow.loop.blank_line_after":           "remove",
	"layout.dollar_quote.plpgsql.control_flow.case.simple.blank_line_before":   "remove",
	"layout.dollar_quote.plpgsql.control_flow.case.simple.blank_line_after":    "remove",
	"layout.dollar_quote.plpgsql.control_flow.case.searched.blank_line_before": "remove",
	"layout.dollar_quote.plpgsql.control_flow.case.searched.blank_line_after":  "remove",
}

// canonicalOnly are the values the classic engine has no code for.
var canonicalOnly = map[string]string{
	"layout.content.join_on_position":                                 "auto",
	"layout.paren_indent.open":                                        "same_line",
	"layout.dollar_quote.newline_after_open":                          "auto",
	"layout.dollar_quote.newline_before_close":                        "auto",
	"layout.dollar_quote.plpgsql.control_flow.if.blank_line_before":   "remove_inside",
	"layout.dollar_quote.plpgsql.control_flow.loop.blank_line_before": "remove_inside",
}

// CanonicalDefaults returns the default values the canonical engine has instead of `preserve`.
func CanonicalDefaults() map[string]string { return copyOf(canonicalDefaults) }

// CanonicalOnly returns the values (option → value) only the canonical engine knows.
func CanonicalOnly() map[string]string { return copyOf(canonicalOnly) }

func copyOf(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// CheckEngineValue reports a value that the layout engine cannot do.
func CheckEngineValue(engine LayoutEngine, option, value string) error {
	if engine != EngineCanonical {
		if only := canonicalOnly[option]; only != "" && value == only {
			return fmt.Errorf("%s: %s needs layout.engine: canonical", option, value)
		}
		return nil
	}
	if value != "preserve" {
		return nil
	}
	instead, ok := canonicalDefaults[option]
	if !ok && (strings.HasPrefix(option, "layout.clauses.") || strings.HasPrefix(option, "layout.content.")) {
		// (the rule of a single clause: without a value it follows the one for all)
		return fmt.Errorf("%s: preserve is not possible with layout.engine: canonical, which does not look at the line breaks of the input; leave the option out to follow the general one", option)
	}
	if !ok {
		return nil
	}
	return fmt.Errorf("%s: preserve is not possible with layout.engine: canonical, which computes the white space itself; use %s (its default there) or another value, or leave the option out", option, instead)
}

// useCanonicalDefaults gives a default config the defaults of the canonical engine.
func useCanonicalDefaults(cfg *Config) {
	_ = eachOption("", reflect.ValueOf(cfg).Elem(), func(name string, v reflect.Value) error {
		if d := canonicalDefaults[name]; d != "" {
			v.SetString(d)
		} else if d := canonicalBlankLines[name]; d != "" {
			v.SetString(d)
		}
		return nil
	})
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
