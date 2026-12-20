package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"image/png"
	"strings"
	"time"
)

//go:embed font
var fontFS embed.FS

const (
	W = 600
	H = 800
)

// Полотно: 0 - білий, 255 - чорний.
type canvas [W * H]byte

type font struct {
	H   int               `json:"h"`
	G   map[string][2]int `json:"g"`
	pix []byte
	w   int
}

var fonts = map[string]*font{}

func loadFonts() error {
	for _, n := range []string{"clock", "big", "mid", "txt", "txb", "sm"} {
		f := &font{}
		j, err := fontFS.ReadFile("font/" + n + ".json")
		if err != nil {
			return err
		}
		if err = json.Unmarshal(j, f); err != nil {
			return err
		}
		p, err := fontFS.ReadFile("font/" + n + ".png")
		if err != nil {
			return err
		}
		im, err := png.Decode(bytes.NewReader(p))
		if err != nil {
			return err
		}
		b := im.Bounds()
		f.w = b.Dx()
		f.pix = make([]byte, b.Dx()*b.Dy())
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				v, _, _, _ := im.At(x, y).RGBA()
				f.pix[y*f.w+x] = byte(v >> 8)
			}
		}
		fonts[n] = f
	}
	return nil
}

func (c *canvas) rect(x, y, w, h int, v byte) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			if i >= 0 && i < W && j >= 0 && j < H {
				c[j*W+i] = v
			}
		}
	}
}

func width(f, s string) int {
	n := 0
	for _, r := range s {
		g, ok := fonts[f].G[string(r)]
		if !ok {
			g = fonts[f].G["?"]
		}
		n += g[1]
	}
	return n
}

func (c *canvas) text(f string, x, y int, s string, ink byte) int {
	ft := fonts[f]
	for _, r := range s {
		g, ok := ft.G[string(r)]
		if !ok {
			g = ft.G["?"]
		}
		for j := 0; j < ft.H; j++ {
			for i := -3; i < g[1]+3; i++ {
				sx, px, py := g[0]+3+i, x+i, y+j
				if sx < 0 || sx >= ft.w || px < 0 || px >= W || py < 0 || py >= H {
					continue
				}
				if a := int(ft.pix[j*ft.w+sx]); a > 0 {
					p := &c[py*W+px]
					*p = byte((int(*p)*(255-a) + int(ink)*a) / 255)
				}
			}
		}
		x += g[1]
	}
	return x
}

func (c *canvas) center(f string, y int, s string, ink byte) {
	c.text(f, (W-width(f, s))/2, y, s, ink)
}

// Переносить слова, повертає y після останнього рядка.
func (c *canvas) wrap(f string, x, first, y, maxX int, s string) int {
	cx := first
	for i, w := range strings.Split(s, " ") {
		if i > 0 {
			w = " " + w
		}
		if cx+width(f, w) > maxX && cx > x {
			cx, y, w = x, y+fonts[f].H, strings.TrimSpace(w)
		}
		cx = c.text(f, cx, y, w, 255)
	}
	return y + fonts[f].H
}

var dayNames = []string{"неділя", "понеділок", "вівторок", "середа", "четвер", "п’ятниця", "субота"}
var monthNames = []string{"січня", "лютого", "березня", "квітня", "травня", "червня", "липня", "серпня", "вересня", "жовтня", "листопада", "грудня"}

func hm(i int) string { return fmt.Sprintf("%02d:%02d", i/2%24, i%2*30) }

func endHM(i int) string {
	if i == 48 {
		return "24:00"
	}
	return hm(i)
}

func dur(m int) string {
	switch {
	case m < 60:
		return fmt.Sprintf("%d хв", m)
	case m%60 == 0:
		return fmt.Sprintf("%d год", m/60)
	}
	return fmt.Sprintf("%d год %d хв", m/60, m%60)
}

func ranges(s string, ch byte) []string {
	var o []string
	for i := 0; i < 48; i++ {
		if s[i] != ch {
			continue
		}
		j := i
		for j < 48 && s[j] == ch {
			j++
		}
		o = append(o, hm(i)+"–"+endHM(j))
		i = j
	}
	return o
}

func (c *canvas) day(y int, title, s string, mark int) int {
	x := c.text("txb", 16, y, title+": ", 255)
	if len(s) != 48 {
		c.text("txt", x, y, "графіка ще немає", 255)
		return y + 40
	}
	var parts []string
	if r := ranges(s, '0'); len(r) > 0 {
		parts = append(parts, "без світла "+strings.Join(r, ", "))
	}
	if r := ranges(s, 'm'); len(r) > 0 {
		parts = append(parts, "можливо "+strings.Join(r, ", "))
	}
	if len(parts) == 0 {
		if strings.Contains(s, "?") {
			parts = append(parts, "дані неповні")
		} else {
			parts = append(parts, "без відключень")
		}
	}
	y = c.wrap("txt", 16, x, y, W-14, strings.Join(parts, "; ")) + 16
	const cw, bh = 11, 44
	x0 := (W - 48*cw) / 2
	c.rect(x0-3, y-3, 48*cw+6, bh+6, 255)
	for i := 0; i < 48; i++ {
		v, line := byte(0), byte(150)
		switch s[i] {
		case '0':
			v, line = 255, 110
		case 'm':
			v = 120
		case '?':
			v = 40
		}
		c.rect(x0+i*cw, y, cw, bh, v)
		if i > 0 && i%2 == 0 {
			c.rect(x0+i*cw, y, 1, bh, line)
		}
	}
	if mark >= 0 {
		c.rect(x0+mark*cw, y-14, cw, 11, 255)
	}
	for h := 0; h <= 24; h += 3 {
		l := fmt.Sprint(h)
		c.text("sm", x0+h*2*cw-width("sm", l)/2, y+bh+5, l, 255)
	}
	return y + bh + 36
}

type view struct {
	t        time.Time // київський час
	days     map[string]string
	place    string
	checked  time.Time // київський час останньої вдалої перевірки
	battery  int       // -1 - невідомо
	charging bool
	online   bool
	note     string
}

func status(v view) (head, sub string, off bool) {
	a := v.days[v.t.Format("2006-01-02")]
	b := v.days[v.t.AddDate(0, 0, 1).Format("2006-01-02")]
	min := v.t.Hour()*60 + v.t.Minute()
	if len(a) != 48 {
		if v.checked.IsZero() {
			return "Немає даних", "Чекаю на Wi-Fi", false
		}
		return "Немає графіка", "На сьогодні даних ще немає", false
	}
	s := a
	if len(b) == 48 {
		s += b
	}
	i := min / 30
	j := i
	for j < len(s) && s[j] == s[i] {
		j++
	}
	head = map[byte]string{'1': "Світло є", '0': "Світла немає", 'm': "Можливе відключення"}[s[i]]
	if head == "" {
		head = "Невідомо"
	}
	if j == len(s) {
		sub = "До кінця доби без змін"
		if s[i] == '1' {
			sub = "Сьогодні відключень більше немає"
			if len(b) == 48 {
				sub = "До кінця завтра відключень немає"
			}
		}
		return head, sub, s[i] == '0'
	}
	verb := map[byte]string{'1': "Увімкнуть", '0': "Вимкнуть", 'm': "Можуть вимкнути"}[s[j]]
	if verb == "" {
		return head, "Далі невідомо", s[i] == '0'
	}
	return head, verb + " о " + hm(j) + ", через " + dur(j*30-min), s[i] == '0'
}

func (c *canvas) clock(v view) {
	*c = canvas{}
	c.center("clock", -14, v.t.Format("15:04"), 255)
	c.center("mid", 190, fmt.Sprintf("%s, %d %s", dayNames[v.t.Weekday()], v.t.Day(), monthNames[v.t.Month()-1]), 255)
	head, sub, off := status(v)
	c.rect(14, 238, W-28, 152, 255)
	ink := byte(0)
	if !off {
		c.rect(18, 242, W-36, 144, 0)
		ink = 255
	}
	c.center("sm", 249, "За графіком зараз", ink)
	c.center("big", 276, head, ink)
	c.center("mid", 340, sub, ink)
	y := c.day(410, "Сьогодні", v.days[v.t.Format("2006-01-02")], v.t.Hour()*2+v.t.Minute()/30)
	c.day(y+6, "Завтра", v.days[v.t.AddDate(0, 0, 1).Format("2006-01-02")], -1)

	c.rect(14, 742, W-28, 2, 255)
	foot := v.place
	switch {
	case v.note != "":
		foot = v.note
	case v.checked.IsZero():
		foot += " · дані ще не отримано"
	case v.t.Sub(v.checked) > 25*time.Minute:
		foot += " · немає зв’язку з " + v.checked.Format("02.01 15:04")
	default:
		foot += " · перевірено " + v.checked.Format("15:04")
	}
	c.center("sm", 747, foot, 255)
	var p []string
	if v.battery >= 0 {
		s := fmt.Sprintf("Батарея %d%%", v.battery)
		if v.charging {
			s += ", заряджається"
		}
		p = append(p, s)
	}
	if !v.online {
		p = append(p, "Wi-Fi не підключено")
	}
	p = append(p, "Menu: налаштування")
	c.center("sm", 771, strings.Join(p, " · "), 255)
}

func (c *canvas) settings(rows []string, sel int, hint string) {
	*c = canvas{}
	c.text("big", 24, 30, "Налаштування", 255)
	y := 120
	for i, r := range rows {
		ink := byte(255)
		if i == sel {
			c.rect(14, y, W-28, 64, 255)
			ink = 0
		}
		c.text("mid", 30, y+15, r, ink)
		y += 72
	}
	c.rect(14, y+14, W-28, 2, 255)
	c.wrap("txt", 24, 24, y+30, W-24, "Вгору і вниз: вибрати рядок. Ліворуч і праворуч: змінити. Центральна кнопка: виконати. Back: назад.")
	c.wrap("txt", 24, 24, y+118, W-24, hint)
	c.text("sm", 24, 726, "Дані: github.com/Baskerville42/outage-data-ua", 255)
	c.text("sm", 24, 748, "github.com/yaroslav2901/OE_OUTAGE_DATA", 255)
	c.text("sm", 24, 770, "Помилки в графіках: t.me/OUTAGE_CHAT", 255)
}
