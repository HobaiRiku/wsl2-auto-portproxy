package service

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// runWSL runs the wsl.exe of the Windows system directory. WSL commands need
// no administrator rights, so nothing is started when wslpp has them.
func runWSL(ctx context.Context, args, env []string) (stdout, stderr []byte, err error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, nil, err
	}
	return runStandard(ctx, processElevated, filepath.Join(system, "wsl.exe"), args, env)
}

func runStandard(ctx context.Context, elevated func() (bool, error), path string, args, env []string) (stdout, stderr []byte, err error) {
	administrator, err := elevated()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: cannot check the rights of wslpp: %w", errStandardRights, err)
	}
	if administrator {
		return nil, nil, fmt.Errorf("%w, but wslpp is running as administrator. Start it from a window that is not run as administrator; if it runs in the background, install it again without --service", errStandardRights)
	}
	cmd := exec.CommandContext(ctx, path, args...)
	// Keeps wsl.exe from flashing a console when wslpp has none.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return output(cmd, env)
}

const integrityHigh = 0x3000

func processElevated() (bool, error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return false, err
	}
	defer token.Close()
	level, err := tokenIntegrity(token)
	if err != nil {
		return false, err
	}
	if level >= integrityHigh {
		return true, nil
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		return false, fmt.Errorf("read groups: %w", err)
	}
	return slices.ContainsFunc(groups.AllGroups(), func(group windows.SIDAndAttributes) bool {
		return group.Attributes&windows.SE_GROUP_ENABLED != 0 && administrative(group.Sid.String())
	}), nil
}

// tokenIntegrity returns the integrity level; standard users have 0x2000.
func tokenIntegrity(token windows.Token) (uint32, error) {
	// The result points into itself, so it must not live in memory Go can move.
	const size = 256 // more than any label needs
	memory, err := windows.LocalAlloc(windows.LMEM_FIXED, size)
	if err != nil {
		return 0, err
	}
	defer windows.LocalFree(windows.Handle(memory))
	label := *(**windows.Tokenmandatorylabel)(unsafe.Pointer(&memory))
	var used uint32
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(label)), size, &used); err != nil {
		return 0, fmt.Errorf("read integrity level: %w", err)
	}
	sid := label.Label.Sid
	return sid.SubAuthority(uint32(sid.SubAuthorityCount()) - 1), nil
}

// administrative reports groups that carry administrator or operator rights,
// which Windows disables in the token of a standard user session.
func administrative(sid string) bool {
	if sid == "S-1-5-114" { // local account and member of Administrators
		return true
	}
	parts := strings.Split(sid, "-")
	relative := parts[len(parts)-1]
	if strings.HasPrefix(sid, "S-1-5-32-") {
		// Administrators, Power Users, the operator groups, RAS Servers,
		// Pre-Windows 2000 access, Network Configuration and Cryptographic.
		return slices.Contains([]string{"544", "547", "548", "549", "550", "551", "553", "554", "556", "569"}, relative)
	}
	// Domain and enterprise administrators, controllers, certificate
	// publishers, schema administrators and policy owners.
	return strings.HasPrefix(sid, "S-1-5-21-") && slices.Contains([]string{"498", "512", "516", "517", "518", "519", "520", "521"}, relative)
}
