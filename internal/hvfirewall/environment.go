package hvfirewall

import (
	"slices"
	"strings"
)

// passed lists the variables PowerShell gets from this process. Others, such
// as COR_PROFILER, could make .NET load a library of the user's choice into an
// elevated process.
var passed = []string{
	"ALLUSERSPROFILE", "APPDATA", "COMPUTERNAME", "LOCALAPPDATA", "NUMBER_OF_PROCESSORS", "OS",
	"PROCESSOR_ARCHITECTURE", "PROGRAMDATA", "TEMP", "TMP", "USERDOMAIN", "USERNAME", "USERPROFILE",
}

// environment builds PowerShell's variables; system is the System32 directory.
func environment(current []string, system string) []string {
	root := system
	if i := strings.LastIndexByte(system, '\\'); i > 0 {
		root = system[:i]
	}
	drive, _, _ := strings.Cut(root, `\`)
	out := []string{
		"SystemRoot=" + root,
		"windir=" + root,
		"SystemDrive=" + drive,
		"PATH=" + system + ";" + root,
		"PATHEXT=.COM;.EXE",
		"PSModulePath=" + system + `\WindowsPowerShell\v1.0\Modules`,
	}
	for _, entry := range current {
		name, _, _ := strings.Cut(entry, "=")
		if slices.Contains(passed, strings.ToUpper(name)) {
			out = append(out, entry)
		}
	}
	return out
}
