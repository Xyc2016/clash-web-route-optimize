package main

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

var restrictNodes bool

type subscription struct {
	Nodes  []struct{ Name string } `yaml:"proxies"`
	Groups []struct {
		Name    string
		Proxies []string
	} `yaml:"proxy-groups"`
	Rules []string
}

func source(m metadata) (subscription, error) {
	var cfg subscription
	for _, item := range m.Items {
		if item.UID != m.Current {
			continue
		}
		if !filepath.IsLocal(item.File) || filepath.Base(item.File) != item.File {
			break
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(profile), "profiles", item.File))
		if err != nil {
			return cfg, err
		}
		if yaml.Unmarshal(b, &cfg) != nil {
			return cfg, errors.New("invalid subscription YAML")
		}
		return cfg, nil
	}
	return cfg, errors.New("missing active subscription file")
}

// Resolve only hostname rules. Network rules require a destination IP.
func (c subscription) route(host string) (string, error) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, line := range c.Rules {
		p := strings.Split(line, ",")
		for i := range p {
			p[i] = strings.TrimSpace(p[i])
		}
		if p[0] == "MATCH" && len(p) == 2 {
			return p[1], nil
		}
		if len(p) < 3 {
			return "", errors.New("malformed subscription rule")
		}
		key := strings.ToLower(p[1])
		switch p[0] {
		case "DOMAIN":
			if host == key {
				return p[2], nil
			}
		case "DOMAIN-SUFFIX":
			if host == key || strings.HasSuffix(host, "."+key) {
				return p[2], nil
			}
		case "DOMAIN-KEYWORD":
			if strings.Contains(host, key) {
				return p[2], nil
			}
		case "IP-CIDR", "IP-CIDR6", "GEOIP":
			continue
		default:
			return "", fmt.Errorf("unsupported subscription rule %q", p[0])
		}
	}
	return "", fmt.Errorf("no subscription rule for %s", host)
}

// Never expand nested selectors: an indirect path is not an explicit grant.
func (c subscription) allowed(hosts []string) (map[string]bool, error) {
	allowed := map[string]bool{}
	for _, n := range c.Nodes {
		allowed[n.Name] = true
	}
	for _, host := range hosts {
		group, err := c.route(host)
		if err != nil {
			return nil, err
		}
		members := map[string]bool{}
		for _, g := range c.Groups {
			if g.Name == group {
				for _, n := range g.Proxies {
					members[n] = true
				}
				break
			}
		}
		for n := range allowed {
			if !members[n] {
				delete(allowed, n)
			}
		}
		if len(allowed) == 0 {
			return nil, fmt.Errorf("no common subscription nodes at %s (%s)", host, group)
		}
	}
	return allowed, nil
}

// Include hosts redirected by Verge overrides, even if they are not probe targets.
func (c subscription) forGroup(m metadata, group string, hosts []string) (map[string]bool, error) {
	for _, item := range m.Items {
		if item.UID != m.Current || item.Option.Rules == "" || group == "" {
			continue
		}
		id := item.Option.Rules
		if !filepath.IsLocal(id) || filepath.Base(id) != id {
			return nil, errors.New("invalid rule profile")
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(profile), "profiles", id+".yaml"))
		if err != nil {
			return nil, err
		}
		var extra struct{ Prepend, Append []string }
		if yaml.Unmarshal(b, &extra) != nil {
			return nil, errors.New("invalid enhancement rules")
		}
		for _, line := range append(extra.Prepend, extra.Append...) {
			p := strings.Split(line, ",")
			if len(p) >= 3 && strings.TrimSpace(p[2]) == group && (p[0] == "DOMAIN" || p[0] == "DOMAIN-SUFFIX") {
				hosts = append(hosts, strings.TrimSpace(p[1]))
			}
		}
	}
	return c.allowed(hosts)
}

func (s service) policy(m metadata) (map[string]bool, error) {
	if !restrictNodes {
		return nil, nil
	}
	cfg, err := source(m)
	if err != nil {
		return nil, err
	}
	var hosts []string
	for _, t := range s.targets {
		u, err := url.Parse(t.url)
		if err != nil || u.Hostname() == "" {
			return nil, errors.New("invalid target")
		}
		hosts = append(hosts, u.Hostname())
	}
	return cfg.forGroup(m, s.group, hosts)
}

func printAllowed(group string, hosts []string) {
	m, _, err := readProfile()
	if err != nil {
		log.Fatal(err)
	}
	cfg, err := source(m)
	if err != nil {
		log.Fatal(err)
	}
	nodes, err := cfg.forGroup(m, group, hosts)
	if err != nil {
		log.Fatal(err)
	}
	for n := range nodes {
		fmt.Println(n)
	}
}
