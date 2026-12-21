package app

import (
	"errors"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// userPath is the user's own PATH, and its type in the registry.
func userPath() (string, uint32, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE)
	if err != nil {
		return "", 0, err
	}
	defer k.Close()
	v, typ, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return "", registry.EXPAND_SZ, nil
	}
	return v, typ, err
}

func cliOnPath(dir string) bool {
	path, _, err := userPath()
	return err == nil && slices.ContainsFunc(strings.Split(path, ";"), func(p string) bool {
		return strings.EqualFold(strings.TrimRight(strings.TrimSpace(p), `\`), strings.TrimRight(dir, `\`))
	})
}

// addCLIToPath puts dir last on the user's PATH, the rest of it untouched,
// and tells the programs running that it changed.
func addCLIToPath(dir string) error {
	if cliOnPath(dir) {
		return nil
	}
	path, typ, err := userPath() // one that cannot be read is not written over
	if err != nil {
		return err
	}
	if path = strings.TrimRight(path, ";"); path != "" {
		path += ";"
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if typ == registry.SZ {
		err = k.SetStringValue("Path", path+dir)
	} else {
		err = k.SetExpandStringValue("Path", path+dir)
	}
	if err != nil {
		return err
	}
	const hwndBroadcast, wmSettingChange, abortIfHung = 0xffff, 0x1a, 2
	name, _ := syscall.UTF16PtrFromString("Environment")
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(name)), abortIfHung, 2000, 0)
	return nil
}
