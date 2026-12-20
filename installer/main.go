// Інсталятор Svitlo для Kindle 3.
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed files
var files embed.FS

//go:embed index.html
var page string

const (
	inName  = "update_svitlo_install.bin"
	outName = "update_svitlo_uninstall.bin"
)

// Моделі: назва пакета -> початок серійного номера.
var models = map[string]string{"k3g": "B006", "k3w": "B008", "k3gb": "B00A"}

func jbFile(model string) string { return "Update_jailbreak_0.13.N_" + model + "_install.bin" }

// Джейлбрейк, який лежить на Kindle і ще не встановлений.
func jbPending(root string) string {
	for m := range models {
		if exists(filepath.Join(root, jbFile(m))) {
			return m
		}
	}
	return ""
}

var regions = [][2]string{
	{"kyiv", "Київ"}, {"kyiv-region", "Київська область"}, {"dnipro", "Дніпро та область"}, {"odesa", "Одеса та область"},
	{"poltava", "Полтавська"}, {"zhytomyr", "Житомирська"}, {"zakarpattia", "Закарпатська"}, {"zaporizhzhia", "Запорізька"},
	{"ivano-frankivsk", "Івано-Франківська"}, {"lviv", "Львівська"}, {"rivne", "Рівненська"}, {"ternopil", "Тернопільська"},
	{"kharkiv", "Харківська"}, {"khmelnytskyi", "Хмельницька"}, {"cherkasy", "Черкаська"}, {"chernihiv", "Чернігівська"},
}

var groupRe = regexp.MustCompile(`^\d{1,2}\.\d{1,2}$`)
var mu sync.Mutex

func isDir(p string) bool  { s, err := os.Stat(p); return err == nil && s.IsDir() }
func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func write(path string, b []byte) error {
	f, err := os.Create(path)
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
	got, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, b) {
		return fmt.Errorf("файл %s записався з помилкою, спробуйте ще раз", filepath.Base(path))
	}
	return nil
}

func embedded(n string) []byte { b, _ := files.ReadFile("files/" + n); return b }

func foreignUpdates(root string) []string {
	var out []string
	e, _ := os.ReadDir(root)
	for _, f := range e {
		n := strings.ToLower(f.Name())
		ours := n == inName || n == outName
		for m := range models {
			ours = ours || n == strings.ToLower(jbFile(m))
		}
		if strings.HasSuffix(n, ".bin") && strings.Contains(n, "update") && !ours {
			out = append(out, f.Name())
		}
	}
	return out
}

type status struct {
	Kindle  string   `json:"kindle"`
	Stage   string   `json:"stage"`
	Foreign []string `json:"foreign"`
	Off     bool     `json:"off"`
	Region  string   `json:"region"`
	Group   string   `json:"group"`
	Model   string   `json:"model"`
	Log     string   `json:"log"`
}

func look() status {
	k := systemKindle()
	s := status{Kindle: k, Stage: "none"}
	if k == "" {
		return s
	}
	d := filepath.Join(k, "svitlo")
	s.Foreign = foreignUpdates(k)
	s.Off = exists(filepath.Join(d, "off.txt"))
	if b, err := os.ReadFile(filepath.Join(d, "log.txt")); err == nil {
		s.Log = string(b)
	}
	if b, err := os.ReadFile(filepath.Join(d, "model.txt")); err == nil && models[strings.TrimSpace(string(b))] != "" {
		s.Model = strings.TrimSpace(string(b))
	}
	b, _ := os.ReadFile(filepath.Join(d, "config.txt"))
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "region="); ok {
			s.Region = v
		}
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "group="); ok {
			s.Group = v
		}
	}
	jailbroken := isDir(filepath.Join(k, "linkjail", "bin"))
	installed := exists(filepath.Join(d, "installed.txt"))
	switch {
	case exists(filepath.Join(k, outName)):
		s.Stage = "remove-pending"
	case exists(filepath.Join(k, inName)):
		s.Stage = "install-pending"
	case installed:
		s.Stage = "done"
	case jailbroken:
		s.Stage = "jailbroken"
	case jbPending(k) != "":
		s.Stage = "jb-pending"
	default:
		s.Stage = "clean"
	}
	return s
}

func saveConfig(k, region, group string) error {
	ok := false
	for _, r := range regions {
		ok = ok || r[0] == region
	}
	if !ok || !groupRe.MatchString(group) {
		return fmt.Errorf("оберіть область і впишіть групу, наприклад 3.1")
	}
	d := filepath.Join(k, "svitlo")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	return write(filepath.Join(d, "config.txt"), []byte("region="+region+"\r\ngroup="+group+"\r\n"))
}

func copyApp(k string) error {
	d := filepath.Join(k, "svitlo")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	for _, n := range []string{"svitlo", "start.sh"} {
		if err := write(filepath.Join(d, n), embedded(n)); err != nil {
			return err
		}
	}
	os.Remove(filepath.Join(d, "off.txt"))
	return write(filepath.Join(d, "reset.txt"), []byte("1"))
}

func act(what, region, group, model string) error {
	s := look()
	k := s.Kindle
	if k == "" {
		return fmt.Errorf("Kindle не підключено")
	}
	need := func(st string) error {
		if s.Stage != st {
			return fmt.Errorf("стан Kindle змінився, перечитайте підказку")
		}
		if len(s.Foreign) > 0 {
			return fmt.Errorf("спершу приберіть із Kindle інші файли оновлень: %s", strings.Join(s.Foreign, ", "))
		}
		return nil
	}
	if what == "jailbreak" || what == "install" || what == "remove" {
		if models[model] == "" {
			return fmt.Errorf("оберіть модель: це перші 4 символи серійного номера")
		}
	}
	switch what {
	case "jailbreak":
		if err := need("clean"); err != nil {
			return err
		}
		return write(filepath.Join(k, jbFile(model)), embedded(jbFile(model)))
	case "install":
		if err := need("jailbroken"); err != nil {
			return err
		}
		if err := saveConfig(k, region, group); err != nil {
			return err
		}
		if err := copyApp(k); err != nil {
			return err
		}
		if err := write(filepath.Join(k, "svitlo", "model.txt"), []byte(model)); err != nil {
			return err
		}
		if m := jbPending(k); m != "" {
			if err := os.Remove(filepath.Join(k, jbFile(m))); err != nil {
				return err
			}
		}
		return write(filepath.Join(k, inName), embedded("update_install_"+model+".bin")) // останнім: усе інше вже на місці
	case "config":
		return saveConfig(k, region, group)
	case "refresh":
		if err := need("done"); err != nil {
			return err
		}
		return copyApp(k)
	case "off":
		return write(filepath.Join(k, "svitlo", "off.txt"), []byte("off"))
	case "remove":
		if err := need("done"); err != nil {
			return err
		}
		if err := write(filepath.Join(k, "svitlo", "off.txt"), []byte("off")); err != nil {
			return err
		}
		return write(filepath.Join(k, outName), embedded("update_uninstall_"+model+".bin"))
	}
	return fmt.Errorf("невідома дія")
}

func main() {
	ln, err := net.Listen("tcp4", "127.0.0.1:8095")
	if err != nil {
		openBrowser("http://127.0.0.1:8095/")
		time.Sleep(time.Second)
		return
	}
	guard := func(f http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Host != "127.0.0.1:8095" || r.Method == "POST" && r.Header.Get("X-Svitlo") != "1" {
				http.Error(w, "forbidden", 403)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			w.Header().Set("Cache-Control", "no-store")
			f(w, r)
		}
	}
	http.HandleFunc("GET /{$}", guard(func(w http.ResponseWriter, r *http.Request) {
		var o strings.Builder
		for _, x := range regions {
			fmt.Fprintf(&o, `<option value="%s">%s</option>`, x[0], x[1])
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, strings.Replace(page, "__REGIONS__", o.String(), 1))
	}))
	http.HandleFunc("GET /status", guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(look())
	}))
	http.HandleFunc("POST /act", guard(func(w http.ResponseWriter, r *http.Request) {
		if err := act(r.FormValue("a"), r.FormValue("r"), strings.TrimSpace(r.FormValue("g")), r.FormValue("m")); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		io.WriteString(w, "ok")
	}))
	http.HandleFunc("POST /quit", guard(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
		time.AfterFunc(300*time.Millisecond, func() { os.Exit(0) })
	}))
	openBrowser("http://127.0.0.1:8095/")
	if err := http.Serve(ln, nil); err != nil {
		alert(err.Error())
	}
}
