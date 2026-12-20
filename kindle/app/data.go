package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	dtek = "https://raw.githubusercontent.com/Baskerville42/outage-data-ua/main/data/"
	oe   = "https://raw.githubusercontent.com/yaroslav2901/OE_OUTAGE_DATA/main/data/"
)

type region struct{ key, name, url string }

var regions = []region{
	{"kyiv", "Київ", dtek + "kyiv.json"},
	{"kyiv-region", "Київська область", dtek + "kyiv-region.json"},
	{"dnipro", "Дніпро та область", dtek + "dnipro.json"},
	{"odesa", "Одеса та область", dtek + "odesa.json"},
	{"poltava", "Полтавська", dtek + "poltava.json"},
	{"zhytomyr", "Житомирська", oe + "Zhytomyroblenergo.json"},
	{"zakarpattia", "Закарпатська", oe + "Zakarpattiaoblenerho.json"},
	{"zaporizhzhia", "Запорізька", oe + "Zaporizhzhiaoblenergo.json"},
	{"ivano-frankivsk", "Івано-Франківська", oe + "Prykarpattiaoblenerho.json"},
	{"lviv", "Львівська", oe + "Lvivoblenerho.json"},
	{"rivne", "Рівненська", oe + "Rivneoblenergo.json"},
	{"ternopil", "Тернопільська", oe + "Ternopiloblenerho.json"},
	{"kharkiv", "Харківська", oe + "Kharkivoblenerho.json"},
	{"khmelnytskyi", "Хмельницька", oe + "Khmelnytskoblenerho.json"},
	{"cherkasy", "Черкаська", oe + "Cherkasyoblenergo.json"},
	{"chernihiv", "Чернігівська", oe + "Chernihivoblenergo.json"},
}

func regionIndex(key string) int {
	for i, r := range regions {
		if r.key == key {
			return i
		}
	}
	return -1
}

var halves = map[string]string{"yes": "11", "no": "00", "first": "01", "second": "10",
	"maybe": "mm", "mfirst": "m1", "msecond": "1m"}
var groupRe = regexp.MustCompile(`^\d{1,2}\.\d{1,2}$`)

type schedule map[string]map[string]string // група -> дата -> 48 символів

func parseData(raw []byte) (schedule, error) {
	var d struct {
		Fact struct {
			Data map[string]map[string]map[string]string `json:"data"`
		} `json:"fact"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	out := schedule{}
	for ts, byGroup := range d.Fact.Data {
		n, err := strconv.ParseInt(ts, 10, 64)
		if err != nil {
			return nil, err
		}
		// +3 години: частина джерел дає північ за Києвом, частина - за UTC
		day := time.Unix(n+10800, 0).UTC().Format("2006-01-02")
		for name, hours := range byGroup {
			g := strings.TrimPrefix(name, "GPV")
			if !groupRe.MatchString(g) {
				continue
			}
			var b strings.Builder
			for h := 1; h <= 24; h++ {
				if v := halves[hours[strconv.Itoa(h)]]; v != "" {
					b.WriteString(v)
				} else {
					b.WriteString("??")
				}
			}
			if out[g] == nil {
				out[g] = map[string]string{}
			}
			out[g][day] = b.String()
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("порожні дані")
	}
	return out, nil
}

func (s schedule) names() []string {
	var names []string
	for n := range s {
		names = append(names, n)
	}
	num := func(s string) int {
		p := strings.SplitN(s, ".", 2)
		x, _ := strconv.Atoi(p[0])
		y, _ := strconv.Atoi(p[1])
		return x*100 + y
	}
	sort.Slice(names, func(i, j int) bool { return num(names[i]) < num(names[j]) })
	return names
}

//go:embed roots.pem
var rootsPEM []byte

// Годинник Kindle може бути збитий, тому час виправляємо за заголовком Date сервера.
var buildTime = "1797776000"
var clockSkew time.Duration

func now() time.Time { return time.Now().Add(clockSkew) }

func sanityClock() {
	b, _ := strconv.ParseInt(buildTime, 10, 64)
	if t := time.Unix(b, 0); now().Before(t) {
		clockSkew = t.Sub(time.Now())
	}
}

func newClient() *http.Client {
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(rootsPEM)
	d := &net.Dialer{Timeout: 15 * time.Second}
	direct := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return d.DialContext(ctx, network, "1.1.1.1:53")
	}}
	return &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		TLSHandshakeTimeout: 30 * time.Second,
		DisableKeepAlives:   true,
		TLSClientConfig:     &tls.Config{RootCAs: pool, Time: now},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := d.DialContext(ctx, "tcp4", addr)
			if _, dns := err.(*net.OpError); err == nil || !dns {
				return c, err
			}
			host, port, e := net.SplitHostPort(addr)
			if e != nil || net.ParseIP(host) != nil {
				return nil, err
			}
			ips, e := direct.LookupHost(ctx, host) // запасний DNS
			if e != nil {
				return nil, err
			}
			for _, ip := range ips {
				if c, e := d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, port)); e == nil {
					return c, nil
				}
			}
			return nil, err
		},
	}}
}

func fetch(c *http.Client, r region) (schedule, error) {
	resp, err := c.Get(r.url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	age, _ := strconv.Atoi(resp.Header.Get("Age"))
	got := time.Now()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	s, err := parseData(raw)
	if err != nil {
		return nil, err
	}
	if t, e := http.ParseTime(resp.Header.Get("Date")); e == nil && age == 0 {
		if diff := t.Sub(got) - clockSkew; diff > 3*time.Second || diff < -3*time.Second {
			clockSkew = t.Sub(got)
		}
	}
	return s, nil
}

// Київський час без системної бази часових поясів; повертає його як UTC.
func kyiv(t time.Time) time.Time {
	u := t.UTC()
	last := func(m time.Month) time.Time {
		d := time.Date(u.Year(), m, 31, 1, 0, 0, 0, time.UTC)
		return d.AddDate(0, 0, -int(d.Weekday()))
	}
	h := 2
	if !u.Before(last(time.March)) && u.Before(last(time.October)) {
		h = 3
	}
	return u.Add(time.Duration(h) * time.Hour)
}
