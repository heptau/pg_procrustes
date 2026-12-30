package config

import (
	"reflect"
	"strings"
	"testing"
)

func loadText(t *testing.T, text string) (*Config, error) {
	t.Helper()
	return Load(write(t, t.TempDir(), "c.yaml", text))
}

func mustLoad(t *testing.T, text string) *Config {
	t.Helper()
	c, err := loadText(t, text)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Only an option that does preserve something may say so: the layout as a whole (layout.mode), and what
// is no line break or indent of a statement.
func TestLayoutOptionsDoNotPretendToPreserve(t *testing.T) {
	keeps := map[string]bool{
		"layout.mode": true,
		"layout.dollar_quote.plpgsql.declare_when_empty":                           true,
		"layout.dollar_quote.plpgsql.end_semicolon":                                true,
		"layout.dollar_quote.plpgsql.declare.blank_line_before":                    true,
		"layout.dollar_quote.plpgsql.declare.blank_line_after":                     true,
		"layout.dollar_quote.plpgsql.begin_body.blank_line_before":                 true,
		"layout.dollar_quote.plpgsql.begin_body.blank_line_after":                  true,
		"layout.dollar_quote.plpgsql.control_flow.if.blank_line_before":            true,
		"layout.dollar_quote.plpgsql.control_flow.if.blank_line_after":             true,
		"layout.dollar_quote.plpgsql.control_flow.loop.blank_line_before":          true,
		"layout.dollar_quote.plpgsql.control_flow.loop.blank_line_after":           true,
		"layout.dollar_quote.plpgsql.control_flow.case.simple.blank_line_before":   true,
		"layout.dollar_quote.plpgsql.control_flow.case.simple.blank_line_after":    true,
		"layout.dollar_quote.plpgsql.control_flow.case.searched.blank_line_before": true,
		"layout.dollar_quote.plpgsql.control_flow.case.searched.blank_line_after":  true,
	}
	seen := map[string]bool{}
	_ = eachOption("", reflect.ValueOf(defaultConfig()).Elem(), func(name string, v reflect.Value) error {
		seen[name] = true
		if !strings.HasPrefix(name, "layout.") {
			return nil
		}
		doc := name[len("layout."):]
		parts := strings.Split(doc, ".")
		text := "layout:\n"
		if name != "layout.mode" {
			text += "  mode: format\n"
		}
		for i, p := range parts {
			text += strings.Repeat("  ", i+1) + p + ":"
			if i == len(parts)-1 {
				text += " preserve"
			}
			text += "\n"
		}
		if _, err := loadText(t, text); (err == nil) != keeps[name] {
			t.Errorf("%s: preserve: %v", name, err)
		}
		return nil
	})
	for _, m := range []map[string]string{formatDefaults} {
		for name, def := range m {
			if !seen[name] {
				t.Errorf("%s is no option", name)
			}
			key, sub, nested := strings.Cut(name, ".")
			line := func(v string) string {
				if nested {
					return key + ":\n  " + sub + ": " + v + "\n"
				}
				return key + ": " + v + "\n"
			}
			if _, err := loadText(t, "layout:\n  mode: format\n"+line("preserve")); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s: preserve with mode: format: %v", name, err)
			}
			mustLoad(t, "layout:\n  mode: format\n"+line(def))
			mustLoad(t, line("preserve"))
		}
	}
	for name := range optionValues {
		if !seen[name] {
			t.Errorf("%s is no option", name)
		}
	}
}

func TestLayoutOptionsNeedAMode(t *testing.T) {
	for _, text := range []string{
		"layout:\n  line_length: 80\n",
		"layout:\n  content:\n    break: always\n",
	} {
		if _, err := loadText(t, text); err == nil || !strings.Contains(err.Error(), "mode: format") {
			t.Errorf("%q: %v", text, err)
		}
	}
	for _, text := range []string{"", "layout:\n", "layout:\n  content:\n", "layout:\n  mode: preserve\n  line_length: 80\n"} {
		if c := mustLoad(t, text); c.Layout.Mode != LayoutPreserve {
			t.Errorf("%q: mode %s", text, c.Layout.Mode)
		}
	}
}

// Options of earlier versions are explained, in a config and in a template it names.
func TestRemovedLayoutOptions(t *testing.T) {
	old := "layout:\n  mode: format\n  indent:\n    normalize: change\n"
	if _, err := loadText(t, old); err == nil || !strings.Contains(err.Error(), "layout.indent.normalize was removed") {
		t.Error(err)
	}
	tpl := write(t, t.TempDir(), "old.yaml", old)
	if _, err := loadText(t, "template: "+tpl+"\n"); err == nil || !strings.Contains(err.Error(), "layout.indent.normalize was removed") {
		t.Error(err)
	}
}

// A template can be used for its token rules alone.
func TestTemplateWithoutItsLayout(t *testing.T) {
	templatesDir(t)
	tpl := write(t, t.TempDir(), "t.yaml", "keywords:\n  case: lower\nlayout:\n  mode: format\n  content:\n    break: always\n")
	c := mustLoad(t, "template: "+tpl+"\nlayout:\n  mode: preserve\n")
	if c.Layout.Mode != LayoutPreserve || c.Keywords.Case != CaseLower || c.InlineSpacing == InlineSpacingNormalize {
		t.Errorf("%+v", c.Layout.Mode)
	}
}

// What --print-config shows is a valid config that means the same.
func TestPrintedConfigLoads(t *testing.T) {
	for _, text := range []string{"", "layout:\n  mode: format\n"} {
		c := mustLoad(t, text)
		out, err := c.YAML()
		if err != nil {
			t.Fatal(err)
		}
		again := mustLoad(t, string(out))
		c.Sources, again.Sources = nil, nil
		if b, _ := again.YAML(); string(b) != string(out) || !reflect.DeepEqual(c.Layout, again.Layout) {
			t.Errorf("%q: another config:\n%s", text, out)
		}
	}
}
