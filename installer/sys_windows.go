package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	k32     = syscall.NewLazyDLL("kernel32.dll")
	drives  = k32.NewProc("GetLogicalDrives")
	dtype   = k32.NewProc("GetDriveTypeW")
	volume  = k32.NewProc("GetVolumeInformationW")
	errMode = k32.NewProc("SetErrorMode")
	msgBox  = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
)

func init() { errMode.Call(1) } // без вікон «вставте диск»

func systemKindle() string {
	mask, _, _ := drives.Call()
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, _ := syscall.UTF16PtrFromString(root)
		if t, _, _ := dtype.Call(uintptr(unsafe.Pointer(p))); t != 2 { // лише знімні диски
			continue
		}
		buf := make([]uint16, 261)
		ok, _, _ := volume.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), 261, 0, 0, 0, 0, 0)
		if ok == 0 {
			continue
		}
		if strings.EqualFold(syscall.UTF16ToString(buf), "Kindle") && isDir(filepath.Join(root, "documents")) {
			return root
		}
	}
	return ""
}

func hidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}

func openBrowser(url string) { hidden("rundll32", "url.dll,FileProtocolHandler", url).Start() }

func alert(s string) {
	t, _ := syscall.UTF16PtrFromString(s)
	c, _ := syscall.UTF16PtrFromString("Svitlo для Kindle")
	msgBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x10)
}
