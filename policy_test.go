package main

import (
	"go.yaml.in/yaml/v3"
	"os"
	"path/filepath"
	"testing"
)

func TestSubscriptionIntersection(t *testing.T) {
	var c subscription
	if err := yaml.Unmarshal([]byte(`
proxies: [{name: A}, {name: B}, {name: C}]
proxy-groups:
 - {name: AI, proxies: [A, B, Auto, DIRECT]}
 - {name: Google, proxies: [B, C, Auto]}
 - {name: Final, proxies: [C]}
rules:
 - DOMAIN,login.example.com,DIRECT
 - DOMAIN-SUFFIX,api.example.com,AI
 - DOMAIN-SUFFIX,example.com,Google
 - DOMAIN-KEYWORD,model,AI
 - GEOIP,CN,DIRECT
 - MATCH,Final
`), &c); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		hosts []string
		want  string
	}{
		{[]string{"Sub.API.EXAMPLE.COM.", "example.com"}, "B"},
		{[]string{"example.com", "model.dev"}, "B"},
		{[]string{"badexample.com"}, "C"},
		{[]string{"login.example.com"}, ""},
		{[]string{"model.dev", "other.org"}, ""},
	} {
		a, e := c.allowed(tt.hosts)
		if tt.want == "" && e == nil || tt.want != "" && (e != nil || len(a) != 1 || !a[tt.want]) {
			t.Fatal(tt, a, e)
		}
	}
	prev := profile
	defer func() { profile = prev }()
	dir := t.TempDir()
	profile = filepath.Join(dir, "profiles.yaml")
	if err := os.Mkdir(filepath.Join(dir, "profiles"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "profiles", "custom.yaml"), []byte("prepend: ['DOMAIN,api.example.com,Custom']"), 0600); err != nil {
		t.Fatal(err)
	}
	var m metadata
	if err := yaml.Unmarshal([]byte("current: demo\nitems: [{uid: demo, option: {rules: custom}}]"), &m); err != nil {
		t.Fatal(err)
	}
	a, e := c.forGroup(m, "Custom", []string{"example.com"})
	if e != nil || len(a) != 1 || !a["B"] {
		t.Fatal(a, e)
	}
}
