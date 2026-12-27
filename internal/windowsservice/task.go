package windowsservice

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"strings"
	"unicode/utf16"
)

// The default deployment is a Task Scheduler task that runs while the WSL
// owner is signed in, with the same standard user rights as the programs that
// account starts itself. It needs no password.
const (
	modeService = "service"
	modeTask    = "task"
)

func escapeXML(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// taskXML describes the task. It starts at sign-in, and every five minutes the
// time trigger starts it again if it has exited: IgnoreNew skips runs while one
// is active. Stop therefore disables the task as well as ending it.
func taskXML(d Deployment) string {
	args := []string{"run", "--background", "--home", d.Home, "--listen", d.Listen}
	for i, arg := range args {
		args[i] = escapeArg(arg)
	}
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>WSL Port Proxy: Windows to WSL TCP/UDP forwarding</Description>
  </RegistrationInfo>
  <Triggers>
    <TimeTrigger>
      <Repetition>
        <Interval>PT5M</Interval>
        <StopAtDurationEnd>false</StopAtDurationEnd>
      </Repetition>
      <StartBoundary>2020-01-01T00:00:00</StartBoundary>
      <Enabled>true</Enabled>
    </TimeTrigger>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>` + escapeXML(d.OwnerSID) + `</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + escapeXML(d.OwnerSID) + `</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <IdleSettings>
      <StopOnIdleEnd>false</StopOnIdleEnd>
      <RestartOnIdle>false</RestartOnIdle>
    </IdleSettings>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + escapeXML(d.Executable) + `</Command>
      <Arguments>` + escapeXML(strings.Join(args, " ")) + `</Arguments>
      <WorkingDirectory>` + escapeXML(d.Home) + `</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`
}

// utf16File is a UTF-16 text file with a byte order mark.
func utf16File(s string) []byte {
	data := []byte{0xFF, 0xFE}
	for _, c := range utf16.Encode([]rune(s)) {
		data = binary.LittleEndian.AppendUint16(data, c)
	}
	return data
}

// taskUpdate replaces the program together with the definition that starts it.
// Each program runs only with its own definition: earlier ones ran the task
// without the owner being signed in.
type taskUpdate struct {
	write             func(program []byte) error
	register          func(definition []byte) error
	next, old         []byte
	nextTask, oldTask []byte
}

func (u taskUpdate) current() bool {
	return bytes.Equal(u.next, u.old) && bytes.Contains(u.oldTask, utf16File("<LogonType>InteractiveToken<")[2:])
}
func (u taskUpdate) restore() error {
	if err := u.write(u.old); err != nil {
		return err
	}
	return u.register(u.oldTask)
}
func (u taskUpdate) replace() error {
	if err := u.write(u.next); err != nil {
		return err
	}
	return u.register(u.nextTask)
}
