package service

import (
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// virtualMachine identifies the running WSL virtual machine by the process
// that stands for its memory: vmmemWSL, or vmmem before Windows 11 22H2. Other
// virtual machines can use the second name too, so a change is only a sign
// that WSL may have restarted.
func virtualMachine() string {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(snapshot)
	found := map[string][]string{}
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		name := strings.ToLower(windows.UTF16ToString(entry.ExeFile[:]))
		found[name] = append(found[name], strconv.FormatUint(uint64(entry.ProcessID), 10))
	}
	for _, name := range []string{"vmmemwsl", "vmmem"} {
		if ids := found[name]; len(ids) > 0 {
			slices.Sort(ids)
			return strings.Join(ids, ",")
		}
	}
	return ""
}
