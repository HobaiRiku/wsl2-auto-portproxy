package netmode

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func windowsVersion() (string, error) {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber), nil
}

// userProfile asks the process token: %USERPROFILE% is not reliable in a
// scheduled task or service.
func userProfile() (string, error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer token.Close()
	return token.GetUserProfileDirectory()
}

func ipv6Disabled() string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\Tcpip6\Parameters`, registry.QUERY_VALUE)
	if err != nil {
		return "unknown"
	}
	defer key.Close()
	components, _, err := key.GetIntegerValue("DisabledComponents")
	if errors.Is(err, registry.ErrNotExist) {
		return "no"
	}
	if err != nil {
		return "unknown"
	}
	if components&0xff == 0xff {
		return "yes"
	}
	return "no"
}
