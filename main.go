package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"sync"
	"time"
)

type target struct{ url, contains string }
type service struct {
	group   string
	targets []target
}

// The first two services also check their homepages during live validation.
var services = map[string]service{
	"github":     {"GitHub", []target{{"https://github.com/", ""}, {"https://github.com/robots.txt", "User-agent"}, {"https://raw.githubusercontent.com/git/git/master/README.md", "Git"}}},
	"google":     {"GoogleSearch", []target{{"https://www.google.com/", ""}, {"https://www.google.com/generate_204", ""}, {"https://www.gstatic.com/generate_204", ""}}},
	"google-all": {"Google", []target{{"https://www.googleapis.com/generate_204", ""}, {"https://www.youtube.com/generate_204", ""}, {"https://dl.google.com/generate_204", ""}}},
	"final":      {"Final", []target{{"https://pypi.org/robots.txt", "User-agent"}, {"https://huggingface.co/robots.txt", "User-agent"}}},
	"cloudflare": {"Cloudflare", []target{{"https://www.cloudflare.com/cdn-cgi/trace", "fl="}, {"https://dash.cloudflare.com/cdn-cgi/trace", "fl="}}},
	"x":          {"Twitter", []target{{"https://x.com/robots.txt", "User-agent"}, {"https://abs.twimg.com/favicons/twitter.3.ico", "\x00"}, {"https://video.twimg.com/robots.txt", "User-agent"}}},
	"meta":       {"Meta", []target{{"https://muse.ai/", ""}, {"https://www.meta.ai/robots.txt", "User-agent"}, {"https://www.meta.com/robots.txt", "User-agent"}, {"https://www.instagram.com/robots.txt", "User-agent"}}},
	"dxstudio":   {"DXStudio", []target{{"https://dxstudio.dev/prompts/", ""}, {"https://dxstudio.dev/robots.txt", "User-agent"}}},
	"fal":        {"Fal", []target{{"https://fal.ai/", ""}, {"https://fal.ai/robots.txt", "User-Agent"}}},
}
var defaultServices = []string{"github", "google", "google-all", "final", "cloudflare", "x"}
var socket, profile, stateDir string
var dry bool

type sample struct {
	At         int64
	Node, Host string
	MS         int
}
type history struct {
	Profile string
	Changed int64
	Samples []sample
}

func (h *history) scores(now int64, hosts []string, nodes []string) map[string]float64 {
	type pair struct{ total, weight float64 }
	totals := map[[2]string]pair{}
	h.Samples = slices.DeleteFunc(h.Samples, func(p sample) bool { return p.At < now-14400 || p.At > now })
	for _, p := range h.Samples {
		key := [2]string{p.Node, p.Host}
		v := totals[key]
		w := math.Exp2(float64(p.At-now) / 3600)
		if p.MS <= 0 {
			p.MS = 4000
		}
		v.total += float64(p.MS) * w
		v.weight += w
		totals[key] = v
	}
	scores := map[string]float64{}
	for _, node := range nodes {
		for _, host := range hosts {
			v := totals[[2]string{node, host}]
			ms := 351.0
			if v.weight > 0 {
				ms = v.total / v.weight
			}
			scores[node] = max(scores[node], ms)
		}
	}
	return scores
}

func (s service) measure(node string, h *history) int {
	var wg sync.WaitGroup
	targets := s.targets
	if s.group == "GitHub" || s.group == "GoogleSearch" {
		targets = targets[1:]
	}
	samples := make([]sample, len(targets))
	for i, t := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u, _ := url.Parse(t.url)
			var r struct{ Delay int }
			path := "/" + url.PathEscape(node) + "/delay?timeout=4000&url=" + url.QueryEscape(t.url)
			if err := api(path, "", &r); err != nil {
				log.Printf("[%s] delay node=%q host=%s error=%v", s.group, node, u.Host, err)
				r.Delay = 0
			}
			log.Printf("[%s] delay node=%q host=%s ms=%d", s.group, node, u.Host, r.Delay)
			samples[i] = sample{time.Now().Unix(), node, u.Host, r.Delay}
		}()
	}
	wg.Wait()
	h.Samples = append(h.Samples, samples...)
	worst := 0
	for _, p := range samples {
		if p.MS <= 0 {
			return 0
		}
		worst = max(worst, p.MS)
	}
	return worst
}

func (s service) run(name string, health bool) (err error) {
	file := filepath.Join(stateDir, name)
	if !dry {
		lock, e := os.OpenFile(file+".lock", os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			return e
		}
		defer lock.Close()
		if e = lockFile(lock, true); e != nil {
			return e
		}
	}
	healthy := func() bool {
		if s.check(false) == nil {
			return true
		}
		time.Sleep(3 * time.Second)
		return s.check(true) == nil
	}
	if health && !restrictNodes && healthy() {
		return nil
	}
	m, _, err := readProfile()
	if err != nil {
		return err
	}
	var list struct{ Proxies map[string]proxy }
	if err = api("", "", &list); err != nil {
		return err
	}
	group := list.Proxies[s.group]
	old := group.Now
	if group.Type != "Selector" || old == "" {
		return errors.New("selector unavailable")
	}
	allowed, err := s.policy(m)
	if err != nil {
		return err
	}
	var nodes, hosts []string
	for _, n := range group.All {
		p, ok := list.Proxies[n]
		if allowed != nil && !allowed[n] || !ok || p.All != nil || n == "DIRECT" || n == "REJECT" {
			continue
		}
		nodes = append(nodes, n)
	}
	eligible := allowed == nil || slices.Contains(nodes, old)
	if health {
		nodes = slices.DeleteFunc(nodes, func(n string) bool { return n == old })
	}
	if allowed != nil {
		log.Printf("[%s] subscription_nodes=%d candidates=%d current_allowed=%t", name, len(allowed), len(nodes), eligible)
	}
	if health && eligible && restrictNodes && healthy() {
		return nil
	}
	var h history
	data, _ := os.ReadFile(file + ".json")
	if json.Unmarshal(data, &h) != nil || h.Profile != m.Current {
		h = history{Profile: m.Current}
	}
	now := time.Now().Unix()
	if eligible && !health && !dry && now-h.Changed < 1800 && s.check(true) == nil {
		log.Printf("[%s] keep=%q protection_remaining=%ds", name, old, 1800-now+h.Changed)
		return nil
	}
	if !dry {
		defer func() {
			b, _ := json.Marshal(h)
			err = errors.Join(err, atomicWrite(file+".json", b, 0600))
		}()
	}
	for _, t := range s.targets {
		u, _ := url.Parse(t.url)
		hosts = append(hosts, u.Host)
	}
	scores := h.scores(now, hosts, nodes)
	// Only nested groups need an extra baseline. Never probe DIRECT or REJECT.
	if eligible && !health && old != "DIRECT" && old != "REJECT" && list.Proxies[old].All != nil {
		delay := s.measure(old, &h)
		log.Printf("[%s] current %s %dms (0=failed)", name, old, delay)
		// A failed group delay API does not imply that the live route is down.
		scores[old] = float64(delay)
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if scores[a] == scores[b] {
			return a == old && b != old
		}
		return scores[a] < scores[b]
	})
	if health {
		e := entrances()
		sort.SliceStable(nodes, func(i, j int) bool { return e[nodes[i]] != e[old] && e[nodes[j]] == e[old] })
	}
	// Bound a total outage. Retain slow alternatives until a good one is found.
	type option struct {
		name  string
		delay int
	}
	var slow []option
	rejected := 0
	limit := len(nodes)
	if health {
		limit = min(limit, 12)
	}
	for i := 0; i < limit || len(slow) > 0; i++ {
		var n option
		if i < limit && (i < 4 || len(slow) == 0) {
			n.name = nodes[i]
			n.delay = s.measure(n.name, &h)
			log.Printf("[%s] #%d %s %dms (0=failed)", name, i+1, n.name, n.delay)
			if n.delay == 0 {
				continue
			}
			if n.delay > 350 {
				slow = append(slow, n)
				continue
			}
		} else {
			sort.Slice(slow, func(i, j int) bool { return slow[i].delay < slow[j].delay })
			n, slow = slow[0], slow[1:]
		}
		if dry {
			return nil
		}
		if eligible && n.name != old && rejected == 0 && (health || scores[old] == 351 || float64(n.delay+40) >= scores[old]) && s.check(true) == nil {
			log.Printf("[%s] keep=%q score=%.1f candidate=%q delay=%d threshold=40 health=%t", name, old, scores[old], n.name, n.delay, health)
			return nil
		}
		log.Printf("[%s] validate old=%q score=%.1f candidate=%q delay=%d", name, old, scores[old], n.name, n.delay)
		ok, e := s.choose(m.Current, old, n.name)
		if e != nil {
			return e
		}
		if ok {
			if n.name != old {
				h.Changed = time.Now().Unix()
				log.Printf("[%s] %s -> %s", name, old, n.name)
			}
			return nil
		}
		rejected++
		if rejected == 3 {
			break
		}
	}
	return errors.New("no validated candidate")
}

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	stateDir = filepath.Join(home, ".local/state/clash-web-route-optimize")
	defaultSocket, defaultProfile := defaults(home)
	flag.StringVar(&socket, "socket", defaultSocket, "Mihomo socket or pipe")
	flag.StringVar(&profile, "profile", defaultProfile, "Verge profiles")
	addr := flag.String("proxy-url", "http://127.0.0.1:7897", "local proxy")
	health := flag.Bool("health", false, "check and repair only")
	daemon := flag.Bool("daemon", false, "check every minute and optimize every 20 minutes")
	flag.BoolVar(&dry, "dry-run", false, "do not change routes or history")
	names := map[string]service{}
	flag.Func("service", "service key (repeatable)", func(n string) error {
		s, ok := services[n]
		if !ok {
			return errors.New("unknown service")
		}
		names[n] = s
		return nil
	})
	flag.BoolVar(&restrictNodes, "subscription-nodes", runtime.GOOS == "windows", "restrict probes and switches to original subscription groups")
	group := flag.String("allowed-group", "", "include Verge domain overrides for this group with --allowed-host")
	var hosts []string
	flag.Func("allowed-host", "print common subscription nodes for hostnames (repeatable)", func(h string) error { hosts = append(hosts, h); return nil })
	flag.Parse()
	if len(hosts) > 0 {
		printAllowed(*group, hosts)
		return
	}
	if flag.NArg() != 0 || *daemon && *health {
		log.Fatal("invalid arguments")
	}
	if len(names) == 0 {
		for _, n := range defaultServices {
			names[n] = services[n]
		}
	}
	u, err := url.Parse(*addr)
	if err != nil || u.Host == "" {
		log.Fatal("invalid proxy URL")
	}
	web = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}}
	if !dry {
		if err = os.MkdirAll(stateDir, 0700); err != nil {
			log.Fatal(err)
		}
	}
	// launchd already captures stderr in ~/Library/Logs/clash-route.log.
	if *daemon && !dry && runtime.GOOS == "windows" {
		startLog(len(names))
	}
	done := make(chan error, len(names))
	for name, s := range names {
		go func() {
			tick := time.NewTicker(time.Minute)
			defer tick.Stop()
			next := time.Now()
			retries := 0
			for {
				started := time.Now()
				check := *health || started.Before(next)
				mode := "optimize"
				if check {
					mode = "health"
				}
				err := s.run(name, check)
				if *daemon && (runtime.GOOS == "windows" || !check || err != nil) {
					log.Printf("[%s] mode=%s elapsed_ms=%d retry=%d success=%t", name, mode, time.Since(started).Milliseconds(), retries, err == nil)
				}
				if err != nil {
					err = fmt.Errorf("[%s] %w", name, err)
				}
				if !*daemon {
					done <- err
					return
				}
				if err != nil {
					log.Print(err)
				}
				if !check {
					if err != nil && retries < 3 {
						retries++
					} else {
						next = started.Truncate(time.Minute).Add(20 * time.Minute)
						retries = 0
					}
				}
				<-tick.C
			}
		}()
	}
	for range names {
		if e := <-done; e != nil {
			err = errors.Join(err, e)
		}
	}
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d groups checked", len(names))
}
