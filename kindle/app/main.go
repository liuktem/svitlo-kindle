// Svitlo OS: годинник і графік відключень замість стандартного інтерфейсу Kindle 3.
//
// Коди завершення: 0 - повернутися до звичайної читалки, інше - збій.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

const version = "1.1"

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

var (
	userDir  = env("SVITLO_USER", "/mnt/us/svitlo")
	stateDir = env("SVITLO_STATE", "/var/local/svitlo")
)

type config struct{ region, group string }

func readConfig() (config, bool) {
	b, err := os.ReadFile(filepath.Join(userDir, "config.txt"))
	if err != nil {
		return config{}, false
	}
	c := config{}
	for _, l := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		p := strings.SplitN(l, "=", 2)
		if len(p) != 2 {
			continue
		}
		switch v := strings.ToLower(strings.TrimSpace(p[1])); strings.ToLower(strings.TrimSpace(p[0])) {
		case "region":
			c.region = v
		case "group":
			c.group = v
		}
	}
	return c, regionIndex(c.region) >= 0 && groupRe.MatchString(c.group)
}

func writeFile(path string, b []byte) error {
	f, err := os.Create(path + ".new")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Sync(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

func saveConfig(c config) error {
	return writeFile(filepath.Join(userDir, "config.txt"), []byte("region="+c.region+"\r\ngroup="+c.group+"\r\n"))
}

type cache struct {
	Region  string
	Data    schedule
	Checked time.Time
}

func logf(f string, a ...interface{}) {
	fmt.Fprintf(os.Stderr, "%s %s\n", kyiv(now()).Format("02.01 15:04:05"), fmt.Sprintf(f, a...))
}

type result struct {
	region string
	data   schedule
	err    error
}

func main() {
	debug.SetGCPercent(50)
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("svitlo", version)
		return
	}
	if err := loadFonts(); err != nil {
		logf("шрифти: %v", err)
		os.Exit(3)
	}
	scr, err := openScreen()
	if err != nil {
		logf("екран: %v", err)
		os.Exit(3)
	}
	if len(os.Args) > 1 && os.Args[1] == "--check" {
		logf("перевірка пройдена: %d біт, рядок %d", scr.bpp, scr.stride)
		return
	}
	os.Exit(loop(scr))
}

func loop(scr *screen) int {
	sanityClock()
	cfg, ok := readConfig()
	if !ok {
		cfg = config{"kyiv", "1.1"}
		logf("config.txt немає або він неправильний, беру %v", cfg)
	}
	var store cache
	cachePath := filepath.Join(stateDir, "cache.json")
	if b, err := os.ReadFile(cachePath); err == nil {
		if json.Unmarshal(b, &store) != nil || store.Region != cfg.region {
			store = cache{}
		}
	}

	keys := make(chan int, 16)
	readKeys(keys)
	results := make(chan result, 1)
	client := newClient()
	busy, online := false, false
	var next, healthy, power time.Time
	healthy = time.Now().Add(5 * time.Minute)
	batt, chg := -1, false
	lastErr := ""
	c := &canvas{}
	menu, sel := false, 0
	draft := cfg
	lastMin := int64(-1)
	force := true
	note := ""

	start := func() {
		if busy {
			return
		}
		busy = true
		r := regions[regionIndex(cfg.region)]
		go func() {
			if !wifiUp() {
				wifiEnable()
				for i := 0; i < 20 && !wifiUp(); i++ {
					time.Sleep(3 * time.Second)
				}
			}
			if !wifiUp() {
				results <- result{r.key, nil, fmt.Errorf("Wi-Fi не підключено")}
				return
			}
			d, err := fetch(client, r)
			results <- result{r.key, d, err}
		}()
	}

	draw := func(full bool) {
		if menu {
			g := draft.group
			if draft.region != store.Region {
				g = "після «Зберегти»"
			}
			hint := "Версія " + version + ". Стандартну читалку можна відкрити й кнопкою Home. Щоб повернутися до годинника, перезавантажте Kindle."
			if note != "" {
				hint = note
			}
			c.settings([]string{
				"<  " + regions[regionIndex(draft.region)].name + "  >",
				"Група:  <  " + g + "  >",
				"Зберегти", "Оновити графік зараз", "Відкрити звичайну читалку",
			}, sel, hint)
		} else {
			v := view{t: kyiv(now()), place: regions[regionIndex(cfg.region)].name + ", група " + cfg.group,
				battery: batt, charging: chg, online: online, note: note}
			if store.Region == cfg.region {
				v.days = store.Data[cfg.group]
				if !store.Checked.IsZero() {
					v.checked = kyiv(store.Checked)
				}
				if store.Data != nil && v.days == nil {
					v.note = "Групи " + cfg.group + " немає. Виберіть іншу: кнопка Menu"
				}
			}
			c.clock(v)
		}
		if err := scr.show(c, full); err != nil {
			logf("оновлення екрана: %v", err)
		}
	}

	tick := time.NewTicker(time.Second)
	for {
		select {
		case k := <-keys:
			note = ""
			if k == kHome {
				logf("вихід до звичайної читалки")
				return 0
			}
			if !menu {
				if k == kMenu || k == kPress {
					menu, sel, draft = true, 0, cfg
					draw(true)
				}
				continue
			}
			switch k {
			case kMenu, kBack:
				menu = false
				draw(true)
				continue
			case kUp:
				sel = (sel + 4) % 5
			case kDown:
				sel = (sel + 1) % 5
			case kLeft, kRight:
				d := 1
				if k == kLeft {
					d = -1
				}
				if sel == 0 {
					draft.region = regions[(regionIndex(draft.region)+d+len(regions))%len(regions)].key
				} else if sel == 1 && draft.region == store.Region {
					if n := store.Data.names(); len(n) > 0 {
						at := 0
						for i, g := range n {
							if g == draft.group {
								at = i
							}
						}
						draft.group = n[(at+d+len(n))%len(n)]
					}
				}
			case kPress, 28:
				switch sel {
				case 0, 1, 2:
					changed := draft.region != cfg.region
					cfg = draft
					if err := saveConfig(cfg); err != nil {
						logf("збереження: %v", err)
					}
					if changed {
						note = "Завантажую графік. Потім виберіть групу: кнопка Menu"
						next = time.Time{}
					}
					menu = false
				case 3:
					next, menu = time.Time{}, false
				case 4:
					return 0
				}
				draw(true)
				continue
			}
			draw(false)

		case r := <-results:
			busy = false
			if r.region != cfg.region {
				next = time.Time{}
				continue
			}
			online = r.err == nil || r.err.Error() != "Wi-Fi не підключено"
			if r.err != nil {
				next = time.Now().Add(2 * time.Minute)
				if s := r.err.Error(); s != lastErr {
					lastErr = s
					logf("графік: %s", s)
				}
			} else {
				next = time.Now().Add(10 * time.Minute)
				if lastErr != "" || store.Data == nil {
					logf("графік отримано, поправка годинника %v", clockSkew.Round(time.Second))
				}
				lastErr, note = "", ""
				old, _ := json.Marshal(store.Data)
				fresh, _ := json.Marshal(r.data)
				store = cache{r.region, r.data, now()}
				if string(old) != string(fresh) { // бережемо пам'ять: пишемо лише зміни
					b, _ := json.Marshal(store)
					if err := writeFile(cachePath, b); err != nil {
						logf("кеш: %v", err)
					}
				}
			}
			draw(false)

		case <-tick.C:
			if time.Now().After(healthy) {
				healthy = time.Now().Add(1000000 * time.Hour)
				os.WriteFile(filepath.Join(stateDir, "fails"), []byte("0\n"), 0644)
			}
			if time.Now().After(next) {
				next = time.Now().Add(5 * time.Minute)
				start()
			}
			m := now().Unix() / 60
			if m == lastMin {
				continue
			}
			lastMin = m
			if time.Now().After(power) {
				power = time.Now().Add(5 * time.Minute)
				batt, chg = battery()
				keepAwake()
			}
			// Зміни з комп'ютера підхоплюємо після від'єднання кабелю.
			if n, ok := readConfig(); ok && !menu && n != cfg {
				if n.region != cfg.region {
					next = time.Time{}
				}
				cfg = n
			}
			if !menu || force {
				draw(force || m%30 == 0)
			}
			force = false
		}
	}
}
