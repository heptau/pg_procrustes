package config

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func loadText(t *testing.T, text string) (*Config, error) {
	t.Helper()
	return Load(write(t, t.TempDir(), "c.yaml", text))
}

// With the canonical engine no option of the layout is "preserve" unless it does preserve something:
// a new option must get a default in canonicalDefaults or be named here.
func TestCanonicalLayoutHasNoPreserve(t *testing.T) {
	cfg, err := loadText(t, "layout:\n  engine: canonical\n")
	if err != nil {
		t.Fatal(err)
	}
	keeps := map[string]bool{
		"layout.dollar_quote.plpgsql.declare_when_empty": true,
		"layout.dollar_quote.plpgsql.end_semicolon":      true,
	}
	seen := map[string]bool{}
	_ = eachOption("", reflect.ValueOf(cfg).Elem(), func(name string, v reflect.Value) error {
		seen[name] = true
		if v.String() == "preserve" && strings.HasPrefix(name, "layout.") && !keeps[name] {
			t.Errorf("%s is preserve", name)
		}
		return nil
	})
	for _, m := range []map[string]string{canonicalDefaults, canonicalBlankLines, canonicalOnly} {
		for name := range m {
			if !seen[name] {
				t.Errorf("%s is no option", name)
			}
		}
	}
	// what --print-config shows is a valid config again
	out, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadText(t, string(out)); err != nil {
		t.Error(err)
	}
}

func TestValuesOfTheOtherEngineAreRefused(t *testing.T) {
	doc := func(engine, name, value string) string {
		var sb strings.Builder
		sb.WriteString("{layout: {engine: " + engine + "}}")
		var root map[string]any
		_ = yaml.Unmarshal([]byte(sb.String()), &root)
		m := root
		parts := strings.Split(name, ".")
		for _, p := range parts[:len(parts)-1] {
			n, ok := m[p].(map[string]any)
			if !ok {
				n = map[string]any{}
				m[p] = n
			}
			m = n
		}
		m[parts[len(parts)-1]] = value
		out, _ := yaml.Marshal(root)
		return string(out)
	}
	for name, def := range canonicalDefaults {
		if _, err := loadText(t, doc("canonical", name, "preserve")); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("canonical, %s: preserve: %v", name, err)
		}
		if _, err := loadText(t, doc("canonical", name, def)); err != nil {
			t.Error(err)
		}
		if _, err := loadText(t, doc("classic", name, "preserve")); err != nil {
			t.Error(err)
		}
	}
	for name, v := range canonicalOnly {
		if _, err := loadText(t, doc("classic", name, v)); err == nil || !strings.Contains(err.Error(), "canonical") {
			t.Errorf("classic, %s: %s: %v", name, v, err)
		}
		if _, err := loadText(t, doc("canonical", name, v)); err != nil {
			t.Error(err)
		}
	}
	for name := range canonicalBlankLines {
		if _, err := loadText(t, doc("canonical", name, "preserve")); err != nil {
			t.Error(err)
		}
	}
	if _, err := loadText(t, doc("canonical", "layout.content.select_list.break", "preserve")); err == nil {
		t.Error("layout.content.select_list.break: preserve accepted")
	}
}

// The templates load with either engine.
func TestTemplatesLoadWithBothEngines(t *testing.T) {
	for _, name := range []string{"ai", "modern", "postgresql"} {
		b, err := os.ReadFile("../templates/" + name + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := loadText(t, strings.Replace(string(b), "engine: canonical", "engine: classic", 1)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
