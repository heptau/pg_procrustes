package config

import "testing"

func TestCheckTemplateURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://github.com/x/y/templates.zip": true,
		"http://localhost:8080/t.zip":          true,
		"http://127.0.0.1/t.zip":               true,
		"http://example.com/t.zip":             false,
		"ftp://example.com/t.zip":              false,
	} {
		if err := checkTemplateURL(raw); (err == nil) != ok {
			t.Errorf("%s: err = %v, want ok=%v", raw, err, ok)
		}
	}
}
