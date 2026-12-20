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
	"slices"
	"sort"
	"sync"
	"syscall"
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
	"x":          {"Twitter", []target{{"https://x.com/robots.txt", "User-agent"}, {"https://abs.twimg.com/favicons/twitter.3.ico", "\x00"}}},
}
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
			if api(path, "", &r) != nil {
				r.Delay = 0
			}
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
		if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
			return e
		}
	}
	if health {
		if s.check(false) == nil {
			return nil
		}
		time.Sleep(3 * time.Second)
		if s.check(true) == nil {
			return nil
		}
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
	var h history
	data, _ := os.ReadFile(file + ".json")
	if json.Unmarshal(data, &h) != nil || h.Profile != m.Current {
		h = history{Profile: m.Current}
	}
	now := time.Now().Unix()
	if !health && !dry && now-h.Changed < 1800 && s.check(true) == nil {
		return nil
	}
	if !dry {
		defer func() {
			b, _ := json.Marshal(h)
			err = errors.Join(err, atomicWrite(file+".json", b, 0600))
		}()
	}
	var nodes, hosts []string
	for _, n := range group.All {
		p, ok := list.Proxies[n]
		if !ok || p.All != nil || n == "DIRECT" || n == "REJECT" || health && n == old {
			continue
		}
		nodes = append(nodes, n)
	}
	for _, t := range s.targets {
		u, _ := url.Parse(t.url)
		hosts = append(hosts, u.Host)
	}
	scores := h.scores(now, hosts, nodes)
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
		if n.name != old && rejected == 0 && (health || scores[old] == 351 || float64(n.delay+40) >= scores[old]) && s.check(true) == nil {
			return nil
		}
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
	flag.StringVar(&socket, "socket", "/tmp/verge/verge-mihomo.sock", "Mihomo socket")
	flag.StringVar(&profile, "profile", filepath.Join(home, "Library/Application Support/io.github.clash-verge-rev.clash-verge-rev/profiles.yaml"), "Verge profiles")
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
	flag.Parse()
	if flag.NArg() != 0 || *daemon && *health {
		log.Fatal("invalid arguments")
	}
	if len(names) == 0 {
		names = services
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
				err := s.run(name, check)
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
