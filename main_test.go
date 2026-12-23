package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	h := history{Samples: []sample{{20000, "A", "a", 100}, {16400, "A", "a", 400}, {20000, "A", "b", 180}, {20000, "B", "a", 0}, {20000, "B", "b", 10}, {1, "A", "a", 0}}}
	scores := h.scores(20000, []string{"a", "b"}, []string{"A", "B", "C"})
	if scores["A"] != 200 || scores["B"] != 4000 || scores["C"] != 351 || len(h.Samples) != 5 {
		t.Fatal(scores)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRoute(t *testing.T) {
	for _, tc := range []string{"restricted", "success", "dry", "rollback", "save failure", "manual change", "hold", "no candidate", "partial", "captcha", "recovered", "nested failed", "nested slow", "nested close"} {
		t.Run(tc, func(t *testing.T) {
			stateDir = t.TempDir()
			profile = filepath.Join(stateDir, "profiles.yaml")
			original := "current: demo\nitems:\n- uid: demo\n  selected:\n  - name: Test\n    now: A\n  - name: Other\n    now: KEEP\n"
			if tc == "restricted" {
				restrictNodes = true
				defer func() { restrictNodes = false }()
				original = strings.Replace(original, "uid: demo", "uid: demo\n  file: demo.yaml", 1)
				dir := filepath.Join(stateDir, "profiles")
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				raw := "proxies: [{name: A}, {name: B}, {name: C}]\nproxy-groups: [{name: Source, proxies: [C]}]\nrules: ['MATCH,Source']"
				if err := os.WriteFile(filepath.Join(dir, "demo.yaml"), []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc == "save failure" {
				original = strings.Replace(original, "name: Test", "name: Missing", 1)
			}
			if err := os.WriteFile(profile, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			dry = tc == "dry"
			nested := strings.HasPrefix(tc, "nested")
			current := "A"
			var a proxy
			if nested {
				a = proxy{Type: "URLTest", All: []string{"C"}, Now: "C"}
			}
			changes, probes := 0, 0
			controller = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				switch {
				case r.Method == "PUT":
					var data map[string]string
					json.NewDecoder(r.Body).Decode(&data)
					current = data["name"]
					changes++
				case strings.HasSuffix(r.URL.Path, "/delay"):
					probes++
					if tc == "restricted" && !strings.Contains(r.URL.Path, "/C/") {
						t.Errorf("forbidden probe %s", r.URL.Path)
					}
					delay := 110
					if strings.Contains(r.URL.Path, "/A/") || tc == "no candidate" || tc == "partial" && strings.Contains(r.URL.Path, "/B/") {
						delay = 0
					}
					if strings.Contains(r.URL.Path, "/A/") {
						switch tc {
						case "nested slow":
							delay = 300
						case "nested close":
							delay = 145
						case "nested failed":
							w.WriteHeader(504)
							return w.Result(), nil
						}
					}
					json.NewEncoder(w).Encode(map[string]int{"delay": delay})
				case r.URL.Path == "/proxies":
					json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]proxy{
						"Test": {Type: "Selector", Now: "A", All: []string{"A", "B", "C"}}, "A": a, "B": {}, "C": {}}})
				default:
					json.NewEncoder(w).Encode(proxy{Now: current})
				}
				return w.Result(), nil
			})}
			web = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				if !nested && current == "A" && tc != "hold" && tc != "recovered" && tc != "restricted" || tc == "rollback" {
					w.WriteHeader(503)
				}
				if current != "A" && tc == "manual change" {
					current = "manual"
				}
				if tc == "captcha" {
					r.URL.Path = "/sorry/"
				}
				res := w.Result()
				res.Request = r
				return res, nil
			})}
			if tc == "hold" {
				b, _ := json.Marshal(history{Profile: "demo", Changed: time.Now().Unix()})
				if err := os.WriteFile(filepath.Join(stateDir, "test.json"), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			s := service{"Test", []target{{"https://example.org/", ""}}}
			err := s.run("test", tc == "restricted")
			b, _ := os.ReadFile(profile)
			switch tc {
			case "nested failed", "nested close":
				if err != nil || changes != 0 || probes != 2 || string(b) != original {
					t.Fatal(err, changes, probes, string(b))
				}
			case "success", "partial", "nested slow", "restricted":
				want := "B"
				if tc == "partial" || tc == "restricted" {
					want = "C"
				}
				if err != nil || current != want || changes != 1 || !strings.Contains(string(b), "now: \""+want+"\"") || !strings.Contains(string(b), "now: KEEP") {
					t.Fatal(err, current, string(b))
				}
				if tc == "success" && probes != 2 {
					t.Fatal(probes)
				}
			case "manual change":
				if err == nil || current != "manual" || changes != 1 {
					t.Fatal(err, current)
				}
			case "dry", "hold", "recovered":
				if err != nil || changes != 0 || tc == "hold" && probes != 0 {
					t.Fatal(err, changes, probes)
				}
				if dry {
					if _, err := os.Stat(filepath.Join(stateDir, "test.json")); !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
			default:
				if err == nil || current != "A" || string(b) != original || tc != "no candidate" && changes < 2 {
					t.Fatal(err, current, changes)
				}
			}
		})
	}
}

func TestReplaceLongSelection(t *testing.T) {
	stateDir = t.TempDir()
	profile = filepath.Join(stateDir, "profiles.yaml")
	original := "current: demo\nitems:\n- uid: demo\n  selected:\n  - name: Test\n    now: 🇸🇬 Singapore 01\n"
	if err := os.WriteFile(profile, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveSelection("demo", "Test", "JP"); err != nil {
		t.Fatal(err)
	}
	m, _, err := readProfile()
	if err != nil || m.Items[0].Selected[0].Now.Value != "JP" {
		t.Fatal(err)
	}
}

func TestExclusiveLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "group.lock")
	open := func() *os.File {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	first, second := open(), open()
	if err := lockFile(first, false); err != nil {
		t.Fatal(err)
	}
	if lockFile(second, true) == nil {
		t.Fatal("duplicate lock succeeded")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := lockFile(second, true); err != nil {
		t.Fatal(err)
	}
}
