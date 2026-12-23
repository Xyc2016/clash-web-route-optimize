package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type proxy struct {
	Type, Now string
	All       []string
}

var controller = &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{
	DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialController(ctx)
	},
}}
var web *http.Client

func api(path, node string, result any) error {
	method := "GET"
	var body io.Reader
	if node != "" {
		method = "PUT"
		data, _ := json.Marshal(map[string]string{"name": node})
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, "http://localhost/proxies"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := controller.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return errors.New(res.Status)
	}
	if result == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(result)
}

// Each validation needs a new tunnel so it cannot reuse a previous selection.
func (s service) check(full bool) (failure error) {
	var host string
	defer func() {
		if failure != nil {
			log.Printf("[%s] check full=%t host=%s error=%v", s.group, full, host, failure)
		}
	}()
	for _, t := range s.targets {
		method, target, expected := "HEAD", t.url, 200
		if strings.HasSuffix(target, "generate_204") {
			expected = 204
		}
		if t.contains != "" && (full || s.group == "Cloudflare") {
			method = "GET"
		}
		if !full && target == "https://github.com/robots.txt" {
			continue
		}
		if !full && s.group == "GoogleSearch" && expected == 204 {
			continue
		}
		req, err := http.NewRequest(method, target, nil)
		if err != nil {
			return err
		}
		host = req.Host
		res, err := web.Do(req)
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		res.Body.Close()
		if err != nil {
			return err
		}
		if res.StatusCode != expected || strings.Contains(res.Request.URL.Path, "/sorry/") ||
			(method == "GET" && (!bytes.Contains(b, []byte(t.contains)) || bytes.Contains(bytes.ToLower(b), []byte("<html")))) {
			return fmt.Errorf("%s: invalid response (%d)", req.Host, res.StatusCode)
		}
	}
	return nil
}

func entrances() map[string]string {
	var config struct {
		Proxies []struct{ Name, Server, Port string }
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(profile), "clash-verge.yaml"))
	if err != nil || yaml.Unmarshal(data, &config) != nil {
		return nil
	}
	result, cache := map[string]string{}, map[string]string{}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, p := range config.Proxies {
		if p.Server == "" {
			continue
		}
		if cache[p.Server] == "" {
			ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", p.Server)
			cache[p.Server] = p.Server
			if err == nil && len(ips) > 0 {
				addresses := []string{}
				for _, ip := range ips {
					addresses = append(addresses, ip.String())
				}
				sort.Strings(addresses)
				cache[p.Server] = strings.Join(addresses, ",")
			}
		}
		result[p.Name] = cache[p.Server] + ":" + p.Port
	}
	return result
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".route-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	if err = os.Chmod(f.Name(), mode); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

type metadata struct {
	Current string
	Items   []struct {
		UID, File string
		Option    struct{ Rules string }
		Selected  []struct {
			Name string
			Now  yaml.Node
		}
	}
}

func readProfile() (metadata, []byte, error) {
	var m metadata
	b, err := os.ReadFile(profile)
	if err == nil && yaml.Unmarshal(b, &m) != nil {
		err = errors.New("invalid profiles.yaml")
	}
	if err == nil && m.Current == "" {
		err = errors.New("missing active profile")
	}
	return m, b, err
}

// Replace just the selected scalar, preserving comments and unrelated subscriptions.
func saveSelection(id, group, node string) error {
	lock, err := os.OpenFile(filepath.Join(stateDir, "profile.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = lockFile(lock, false); err != nil {
		return err
	}
	m, b, err := readProfile()
	if err != nil {
		return err
	}
	if m.Current != id {
		return errors.New("profile changed")
	}
	for _, item := range m.Items {
		if item.UID != id {
			continue
		}
		for _, sel := range item.Selected {
			if sel.Name != group {
				continue
			}
			lines := bytes.Split(b, []byte("\n"))
			i := sel.Now.Line - 1
			if i < 0 || i >= len(lines) || !bytes.HasPrefix(bytes.TrimSpace(lines[i]), []byte("now:")) {
				return errors.New("unsupported selection format")
			}
			value, _ := json.Marshal(node)
			lines[i] = []byte(string(lines[i][:bytes.IndexByte(lines[i], ':')+1]) + " " + string(value))
			info, err := os.Stat(profile)
			if err != nil {
				return err
			}
			if current, e := os.ReadFile(profile); e != nil || !bytes.Equal(current, b) {
				return errors.New("profiles.yaml changed during save")
			}
			return atomicWrite(profile, bytes.Join(lines, []byte("\n")), info.Mode().Perm())
		}
	}
	return fmt.Errorf("missing saved selection for %s", group)
}

func (s service) choose(id, old, node string) (bool, error) {
	path := "/" + url.PathEscape(s.group)
	matches := func(name string) bool {
		var p proxy
		m, _, err := readProfile()
		return err == nil && m.Current == id && api(path, "", &p) == nil && p.Now == name
	}
	if !matches(old) {
		return false, errors.New("profile or route changed")
	}
	if node == old {
		return s.check(true) == nil, nil
	}
	if restrictNodes {
		current, _, err := readProfile()
		if err != nil || current.Current != id {
			return false, errors.New("active profile changed")
		}
		allowed, err := s.policy(current)
		if err != nil {
			return false, err
		}
		if !allowed[node] {
			return false, errors.New("candidate no longer permitted")
		}
	}
	err := api(path, node, nil)
	if err == nil {
		err = s.check(true)
	}

	if !matches(node) {
		return false, errors.New("selection changed or unavailable")
	}
	if err == nil {
		err = saveSelection(id, s.group, node)
	}
	if err == nil {
		return true, nil
	}
	if !matches(node) {
		return false, errors.New("selection changed before rollback")
	}
	if e := api(path, old, nil); e != nil || !matches(old) {
		return false, fmt.Errorf("rollback to %s failed after %w", old, err)
	}
	log.Printf("[%s] rejected %s (%v), restored %s", s.group, node, err, old)
	return false, nil
}
