package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Екран einkfb у Kindle 3: 4 біти на піксель, 0 - білий, 15 - чорний.
type screen struct {
	fd      int
	mem     []byte
	stride  int
	bpp     int
	sim     string
	last    canvas
	started bool
}

const (
	fbGetVar   = 0x4600
	fbGetFix   = 0x4602
	einkUpdate = 0x46db
	einkOrient = 0x46f0
)

func ioctl(fd int, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, arg); e != 0 {
		return e
	}
	return nil
}

func openScreen() (*screen, error) {
	if dir := os.Getenv("SVITLO_SIM"); dir != "" {
		return &screen{sim: dir, fd: -1, bpp: 4, stride: W / 2, mem: make([]byte, W/2*H)}, nil
	}
	fd, err := syscall.Open("/dev/fb0", syscall.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("/dev/fb0: %v", err)
	}
	var v [40]uint32 // struct fb_var_screeninfo, 160 байтів
	var f [32]uint32 // struct fb_fix_screeninfo, 68 байтів на ARM
	for try := 0; ; try++ {
		if err = ioctl(fd, fbGetVar, uintptr(unsafe.Pointer(&v[0]))); err != nil {
			return nil, fmt.Errorf("FBIOGET_VSCREENINFO: %v", err)
		}
		if v[0] == W && v[1] == H {
			break
		}
		if try == 1 {
			return nil, fmt.Errorf("неочікуваний екран %dx%d", v[0], v[1])
		}
		ioctl(fd, einkOrient, 0) // портретна орієнтація
	}
	if err = ioctl(fd, fbGetFix, uintptr(unsafe.Pointer(&f[0]))); err != nil {
		return nil, fmt.Errorf("FBIOGET_FSCREENINFO: %v", err)
	}
	s := &screen{fd: fd, bpp: int(v[6]), stride: int(f[11])}
	if s.bpp != 4 && s.bpp != 8 {
		return nil, fmt.Errorf("неочікувана глибина кольору %d", s.bpp)
	}
	if s.stride < W*s.bpp/8 || s.stride > 4096 {
		return nil, fmt.Errorf("неочікувана довжина рядка %d", s.stride)
	}
	s.mem, err = syscall.Mmap(fd, 0, s.stride*H, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("mmap: %v", err)
	}
	return s, nil
}

func (s *screen) show(c *canvas, full bool) error {
	if s.started && !full && s.last == *c {
		return nil
	}
	for y := 0; y < H; y++ {
		row := s.mem[y*s.stride:]
		for x := 0; x < W; x++ {
			v := c[y*W+x]
			if s.bpp == 8 {
				row[x] = v
				continue
			}
			n := byte((int(v)*15 + 127) / 255)
			if x&1 == 0 {
				row[x/2] = n << 4
			} else {
				row[x/2] |= n
			}
		}
	}
	s.last, s.started = *c, true
	if s.sim != "" {
		im := image.NewGray(image.Rect(0, 0, W, H))
		for i := 0; i < W*H; i++ { // саме те, що лежить у пам'яті екрана
			n := s.mem[i/2] >> 4
			if i&1 == 1 {
				n = s.mem[i/2] & 15
			}
			im.SetGray(i%W, i/W, color.Gray{Y: 255 - n*17})
		}
		f, err := os.Create(s.sim + "/screen.tmp")
		if err != nil {
			return err
		}
		png.Encode(f, im)
		f.Close()
		return os.Rename(s.sim+"/screen.tmp", s.sim+"/screen.png")
	}
	if full {
		// fx_update_slow справді блимає екраном і прибирає сліди попереднього зображення
		if ioctl(s.fd, einkUpdate, 3) == nil {
			return nil
		}
		return ioctl(s.fd, einkUpdate, 1)
	}
	return ioctl(s.fd, einkUpdate, 0)
}

const (
	kHome, kUp, kLeft, kRight, kDown, kMenu, kBack, kPress = 102, 103, 105, 106, 108, 139, 158, 194
)

// struct input_event на 32-бітному ARM: два long, тип, код, значення.
func readKeys(out chan<- int) {
	if os.Getenv("SVITLO_SIM") != "" {
		go func() {
			var k int
			for {
				if _, err := fmt.Scan(&k); err != nil {
					return
				}
				out <- k
			}
		}()
		return
	}
	for _, p := range []string{"/dev/input/event0", "/dev/input/event1", "/dev/input/event2"} {
		fd, err := syscall.Open(p, syscall.O_RDONLY, 0)
		if err != nil {
			continue
		}
		go func() {
			buf := make([]byte, 16*32)
			for {
				n, err := syscall.Read(fd, buf)
				if err == syscall.EINTR || err == syscall.EAGAIN {
					time.Sleep(50 * time.Millisecond)
					continue
				}
				if err != nil || n <= 0 {
					return
				}
				for i := 0; i+16 <= n; i += 16 {
					e := buf[i : i+16]
					if binary.LittleEndian.Uint16(e[8:]) == 1 && binary.LittleEndian.Uint32(e[12:]) == 1 {
						out <- int(binary.LittleEndian.Uint16(e[10:]))
					}
				}
			}
		}()
	}
}

func run(name string, args ...string) string {
	c := exec.Command(name, args...)
	var b strings.Builder
	c.Stdout = &b
	if c.Start() != nil {
		return ""
	}
	t := time.AfterFunc(10*time.Second, func() { c.Process.Kill() })
	defer t.Stop()
	if c.Wait() != nil {
		return ""
	}
	return strings.TrimSpace(b.String())
}

// Лише Wi-Fi: через 3G програма нічого не надсилає.
func wifiUp() bool {
	if os.Getenv("SVITLO_SIM") != "" {
		return os.Getenv("SVITLO_OFFLINE") == ""
	}
	if s := run("lipc-get-prop", "com.lab126.wifid", "cmState"); s != "" {
		return s == "CONNECTED"
	}
	i, err := net.InterfaceByName("wlan0")
	if err != nil {
		return false
	}
	a, _ := i.Addrs()
	return len(a) > 0
}

func wifiEnable() {
	run("lipc-set-prop", "com.lab126.cmd", "wirelessEnable", "1")
	run("lipc-set-prop", "com.lab126.wifid", "enable", "1")
}

func keepAwake() { run("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "1") }

func readInt(p string) int {
	b, err := os.ReadFile(p)
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(strings.Trim(strings.TrimSpace(string(b)), "%"))
	if err != nil {
		return -1
	}
	return n
}

func battery() (int, bool) {
	n, err := strconv.Atoi(run("lipc-get-prop", "com.lab126.powerd", "battLevel"))
	if err != nil {
		n = readInt("/sys/devices/system/luigi_battery/luigi_battery0/battery_capacity")
	}
	return n, readInt("/sys/devices/platform/fsl-usb2-udc/charging") == 1
}
