# wsl2-auto-portproxy

wslpp (wsl2-auto-portproxy) forwards ports from WSL 2 to Windows. It finds the ports that are listening in your WSL distribution and opens the same ports on Windows, so other devices on your network can reach them. Ports are added and removed automatically as services start and stop.

On Windows 11 22H2 or later, try WSL's built-in mirrored networking mode first, and use wslpp if it doesn't suit you. See [Do you need wslpp?](#do-you-need-wslpp)

![wslpp web interface](docs/images/overview.png)

## Features

- Automatic TCP forwarding, plus opt-in UDP forwarding
- Custom port mappings and ignored ports, applied without a restart
- Client IP allowlist per port
- In mirrored mode: shows what the firewall does with each WSL port, allows single ports on request, and forwards port mappings
- Switches WSL between NAT and mirrored mode, checks the result, and goes back if it fails
- Web interface (English / 中文 / 日本語)
- Runs in the background while you are signed in to Windows, with no password needed

## Requirements

- Windows on x64 or ARM64, with a WSL 2 distribution using the default NAT networking. In [mirrored mode](#use-wslpp-in-mirrored-mode), wslpp only forwards port mappings, and helps with the firewall for all other ports. Other modes are not supported.
- The `ip` and `ss` commands in that distribution. Both come from `iproute2`, which many distributions preinstall.
- Services in WSL must listen on `0.0.0.0`, `[::]` or the distribution's `eth0` address. Services that only listen on `127.0.0.1` are not forwarded.

wslpp watches one distribution: your WSL default, or the one set by [`distro`](#configuration).

## Install

Download `wslpp_<version>_windows_amd64.zip` (or `arm64`) from [Releases](https://github.com/HobaiRiku/wsl2-auto-portproxy/releases) and unzip it.

To try it in the foreground, run:

```powershell
.\wslpp.exe
```

Then open the web interface at http://127.0.0.1:47831/, or run `.\wslpp.exe ui` in another terminal. The web interface has no login and only accepts connections from the same PC.

### Run in the background

Stop any foreground wslpp with Ctrl+C, then:

```powershell
.\wslpp.exe install    # start now and at every sign-in; asks for UAC, not a password
.\wslpp.exe status
.\wslpp.exe stop       # stays stopped, even after a reboot, until start
.\wslpp.exe start
.\wslpp.exe uninstall  # keeps config and logs, removes the firewall rules wslpp added
```

`install` creates a scheduled task that runs wslpp under your Windows account, because WSL distributions belong to the user who installed them. **It does not ask for or store your password.** The task runs while you are signed in to Windows, also when the screen is locked. Signing out stops it. It checks every 5 minutes and starts wslpp again if it has exited. A console window can appear briefly at sign-in.

Run `uninstall` and `update` from the folder you unzipped, not with the installed copy: Windows cannot replace or delete a program that is running.

The task has standard user rights, and wslpp does not run WSL commands as administrator. If you start wslpp yourself, use a window that is not run as administrator. Accounts for which Windows runs every program as administrator, such as the built-in Administrator, are not supported.

`install` also adds a Windows Firewall rule that lets other devices reach the forwarded ports. The program goes in `%ProgramData%\wslpp\bin`, and its config and logs in `%ProgramData%\wslpp\data`.

Background mode is new in 2.0. Please [report an issue](https://github.com/HobaiRiku/wsl2-auto-portproxy/issues) if it does not start or cannot see your distribution. Include the output of `.\wslpp.exe doctor`, which shows the account and distributions wslpp can see.

### Optional: install as a Windows service

Use this only if you specifically want a Windows service instead of a scheduled task. It is not available for administrator accounts, because their services always run as administrator. **This is the only mode that needs your password**, because Windows requires it to run a service under your account.

```powershell
.\wslpp.exe install --service  # asks for UAC and your Windows password
.\wslpp.exe start              # the service is not started by install
```

- For a Microsoft account, enter its online password. A Windows Hello PIN does not work.
- wslpp passes the password to Windows and does not save it in its own files. If you change your password later, update it in the service's properties too.
- `stop` lasts only until the next reboot, when the service starts again.

To switch between the two modes, run `uninstall` first.

### If uninstall cannot remove the firewall rules

`uninstall` also removes the Hyper-V firewall rules added by `wslpp port allow`. If it cannot read or change that firewall, it prints a warning, with the names of the remaining rules if it knows them, and still removes everything else. The remaining rules keep their ports open, so check them yourself.

wslpp names its rules `wslpp-tcp-<port>` and `wslpp-udp-<port>`. List them in PowerShell as administrator:

```powershell
Get-NetFirewallHyperVRule -PolicyStore PersistentStore | Where-Object { $_.Name -cmatch '^wslpp-(tcp|udp)-[1-9][0-9]{0,4}$' -and $_.VMCreatorId -eq '{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}' -and $_.Direction -eq 'Inbound' } | Format-Table Name, Protocol, LocalPorts, RemoteAddresses
```

Then remove each one by its name, for example:

```powershell
Remove-NetFirewallHyperVRule -Name 'wslpp-tcp-8080'
```

**Always give `-Name`.** Without it, this command deletes every Hyper-V firewall rule on the PC.

### Upgrade

Unzip the new version and run this from its folder:

```powershell
.\wslpp.exe update
```

It replaces the installed program, restarts it, and restores the previous version if the new one does not start properly. Run it while you are signed in to Windows. If this version is installed already but not running, `update` sets it up again and starts it.

Earlier 2.0 versions started before sign-in. The update changes the scheduled task, so wslpp now starts when you sign in. If you installed an earlier version with `--service` under an administrator account, run `uninstall` and then `install` without `--service`.

To go back to an earlier version, run `uninstall` with the new version first, then `install` with the old one. Your config is kept. Do not use the old version's `update`, because it does not know the new scheduled task.

### Build from source

You need Go 1.24+, Node.js 22+ with pnpm or Corepack, and GNU make. On Windows, you also need Git for Windows, which provides the shell that make uses.

```bash
make build
```

The result is `build/bin/wslpp.exe`, with the web interface included.

## Configuration

Edit the config in the web interface, or edit the file directly:

- Foreground: `%USERPROFILE%\.wslpp\config.json`
- Installed: `%ProgramData%\wslpp\data\config.json`. The first `install` copies your foreground config here.

Every field is optional. For example:

```json
{
  "onlyPredefined": true,
  "predefined": {
    "tcp": ["666:22"]
  },
  "ignore": {
    "tcp": [445]
  },
  "allowlist": {
    "tcp": {
      "666": ["192.168.1.0/24", "10.0.0.5"]
    }
  },
  "udpEnabled": false
}
```

| Field | Description |
| --- | --- |
| `predefined` | Port mappings, written as `"windows:wsl"`. `"666:22"` forwards Windows port 666 to WSL port 22. Ports without a mapping keep the same number. |
| `onlyPredefined` | If `true`, forward only the ports in `predefined`. Default: `false`. |
| `ignore` | **WSL** ports that are never forwarded, even if they are in `predefined`. |
| `allowlist` | IPs or CIDR ranges allowed to connect, by **Windows** port (`666` in the example, not `22`). Ports not listed are open to everyone, and an empty list allows only this PC. This PC can always connect through loopback. IPv4 and IPv6 are matched separately: a list with only IPv4 entries blocks all other IPv6 clients. Write IPv6 link-local addresses without the `%zone`. |
| `udpEnabled` | If `true`, also forward UDP. Default: `false`. |
| `distro` | WSL distribution to watch, such as `"Ubuntu"`. Default: the WSL default distribution. |
| `listenAddress` | Windows IP address to listen on, or a list of them. Default: `0.0.0.0` (all IPv4 interfaces). Use `["0.0.0.0", "::"]` to add all IPv6 interfaces, and read [Security](#security) first. In a list, `"::"` is IPv6 only; the single string `"::"` means both, as in earlier versions. |
| `maxConnections` | Maximum simultaneous connections per port and listen address, 1–1024. Default: 128. |
| `udpIdleSeconds` | Seconds before an idle UDP session is closed, 1–86400. Default: 60. |

`predefined`, `ignore` and `allowlist` each accept `tcp` and `udp`.

If an edit makes the config invalid, wslpp keeps using the last valid one. If the config is already invalid when wslpp starts, nothing is forwarded until you fix it.

## How it works

Every 2 seconds, wslpp checks whether the distribution is running, then reads its IP address and listening ports. It opens the matching ports on Windows and relays traffic to WSL. If another program already uses a Windows port, wslpp shows it as blocked and keeps retrying.

When the distribution is stopped, wslpp closes its ports and waits. It does not start WSL for you, including after a reboot.

If WSL is running but does not answer, wslpp shows the reason and retries less often, so that it does not hold up other programs using WSL. If this lasts, save your work, run `wsl --shutdown`, and start WSL again.

## Manage ports from the command line

These commands need a running wslpp, except `clean`. The port is always the one other devices connect to.

```powershell
.\wslpp.exe port list
.\wslpp.exe port allow 8080 --protocol tcp --from 192.168.1.0/24
.\wslpp.exe port revoke 8080 --protocol tcp
.\wslpp.exe port clean
```

| | NAT | Mirrored mode |
| --- | --- | --- |
| `allow` | Changes `allowlist`, and `ignore` or `predefined` if they keep the port from being forwarded | Adds a Hyper-V firewall rule for this one port |
| `revoke` | Limits the port to this PC | Removes the rule wslpp added |
| Asks for | Confirmation | UAC, then confirmation |
| Without `allow` | **Open to everyone** | Usually blocked by the firewall |

- `--from` takes an IP address or subnet and can be repeated. `--from any` opens the port to every IPv4 and IPv6 source, on public networks too. IPv4 entries do not allow IPv6 sources.
- In mirrored mode, a [mapped port](#port-mappings-in-mirrored-mode) works as in the NAT column, because wslpp forwards it.
- `revoke` only undoes what wslpp did. If another rule still allows the port, it says so and leaves that rule alone.
- `clean` removes every Hyper-V rule wslpp added, in any network mode. `uninstall` does the same; [if it can't](#if-uninstall-cannot-remove-the-firewall-rules), it tells you and continues.
- `allow` and `revoke` refuse to run while WSL is stopped, because the network mode is then unknown.

The web interface shows the same information. It can change the allowlist, but never the firewall: for that, it shows a command to copy.

## Security

Forwarded ports listen on all IPv4 interfaces by default, and the firewall rule added by `install` applies to public networks too. Anyone who can reach your PC can reach those services. Limit access with `allowlist`, `listenAddress` or `onlyPredefined`, and don't expose ports to the internet unless you mean to.

IPv6 is off by default because IPv6 addresses are often reachable from the internet, with no router NAT in between. Before adding `"::"` to `listenAddress`, add an `allowlist` entry for each forwarded port, or make sure your router blocks inbound IPv6. The firewall rule added by `install` allows IPv6 as well.

IPv4 and IPv6 are opened separately. If one is taken by another program, or this PC has no IPv6, the other keeps working, and the web interface and `wslpp status` show the reason.

## Do you need wslpp?

**For access from this PC only, no.** In the default NAT mode, WSL already makes its ports available on Windows at `localhost`. This is controlled by [`localhostForwarding`](https://learn.microsoft.com/en-us/windows/wsl/wsl-config#main-wsl-settings) in `.wslconfig`, which is on by default. It does not give other devices access.

**For access from other devices**, there are two main options:

- **Mirrored mode** replaces WSL's NAT network. Your Windows network interfaces are mirrored into Linux, so other devices connect to WSL directly.
- **NAT + wslpp** keeps WSL's default network. wslpp listens on Windows and relays traffic to WSL.

In mirrored mode, WSL receives its ports itself, so wslpp does not forward them. It can still [show and allow ports, and map a port to a different number](#use-wslpp-in-mirrored-mode) there.

### Mirrored mode compared with NAT + wslpp

| | Mirrored mode | NAT + wslpp |
| --- | --- | --- |
| Windows version | Windows 11 22H2 or later | Any Windows with WSL 2, on x64 or ARM64 |
| Access from other devices | Direct, at your PC's address | Relayed by wslpp, at your PC's address |
| Firewall | Allow inbound ports in the Hyper-V firewall, by hand or with `wslpp port allow` | `install` adds one Windows Firewall rule for wslpp |
| IPv6 and multicast | Supported | Relays to WSL over IPv4, and listens on IPv4 by default (IPv6 with [`listenAddress`](#configuration)); no multicast |
| Different port number on Windows | No built-in setting; run wslpp with `predefined` | Yes, with `predefined` |
| Limit client IPs per port | Yes, with Hyper-V firewall rules (`allowlist` for ports mapped by wslpp) | Yes, with `allowlist` |
| Extra background process | None | wslpp |

### Drawbacks of mirrored mode

- **Shared ports:** a port already used on Windows can block a Linux program from using the same one. [`ignoredPorts`](https://learn.microsoft.com/en-us/windows/wsl/wsl-config#experimental-settings) lifts this for the ports you list, but is meant for traffic that stays inside Linux.
- **Reserved ports:** inbound traffic on UDP 68 and TCP 135, 1900, 2869, 3702, 5004, 5357 and 5358 [never reaches Linux](https://learn.microsoft.com/en-us/windows/wsl/troubleshooting).
- **Docker Desktop:** Microsoft lists a [known issue](https://learn.microsoft.com/en-us/windows/wsl/troubleshooting#docker-container-issues-in-wsl2-with-mirrored-networking-mode-enabled-when-running-under-the-default-networking-namespace) where containers with published ports (`-p`) fail to be created. The workarounds are `--network host` or adding the port to `ignoredPorts`.
- **VPNs:** mirrored mode is meant to improve VPN compatibility, but Microsoft lists [some VPN versions](https://learn.microsoft.com/en-us/windows/wsl/troubleshooting#wsl-connectivity-issues-with-vpns-when-mirrored-networking-mode-is-on) as incompatible.
- **Localhost:** `localhostForwarding` is ignored. Windows and Linux can still reach each other at `127.0.0.1`, but not at `::1` from Linux to Windows. Using your PC's own LAN address between them needs [`hostAddressLoopback`](https://learn.microsoft.com/en-us/windows/wsl/wsl-config#experimental-settings).
- **All distributions:** `.wslconfig` applies to every WSL 2 distribution, so you can't use mirrored mode for just one.

These limits may change. Microsoft's [networking](https://learn.microsoft.com/en-us/windows/wsl/networking#mirrored-mode-networking) and [troubleshooting](https://learn.microsoft.com/en-us/windows/wsl/troubleshooting) pages have the current details.

### Enable mirrored mode

wslpp can do steps 1 and 2 for you; see [Switch the network mode](#switch-the-network-mode). By hand:

1. Add this to `%UserProfile%\.wslconfig`:

   ```ini
   [wsl2]
   networkingMode=mirrored
   ```

2. Restart WSL. This stops all running distributions:

   ```powershell
   wsl --shutdown
   ```

3. Allow each port you need in the [Hyper-V firewall](https://learn.microsoft.com/en-us/windows/security/operating-system-security/network-security/windows-firewall/hyper-v-firewall), with [`wslpp port allow`](#use-wslpp-in-mirrored-mode) or from PowerShell as administrator. This example allows TCP port 8080 from one subnet only:

   ```powershell
   New-NetFirewallHyperVRule -Name "WSL-8080" -DisplayName "WSL 8080" -Direction Inbound -VMCreatorId '{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}' -Protocol TCP -LocalPorts 8080 -RemoteAddresses '192.168.1.0/24'
   ```

   The GUID is WSL's `VMCreatorId`. Microsoft also documents setting `DefaultInboundAction` to `Allow`, but that opens every port that has no blocking rule.

As with wslpp, services must listen on `0.0.0.0` or another non-loopback address to be reachable from other devices. To go back to NAT, remove the `networkingMode` line and run `wsl --shutdown` again, or use `wslpp network set nat`.

### Switch the network mode

Run these in a normal terminal, not as administrator:

```powershell
.\wslpp.exe network set mirrored
.\wslpp.exe network set nat
.\wslpp.exe network restore
```

`set` changes `networkingMode` in `%UserProfile%\.wslconfig`, restarts WSL, starts one distribution and checks which mode WSL really uses. **Restarting WSL ends all work in every distribution, including Docker Desktop. Save it first.**

- Nothing is changed before you type the mode's name. Until then, the command lists the running distributions and the ports affected.
- **Switching to NAT opens ports.** wslpp forwards every WSL port that listens on all addresses, unless `onlyPredefined` is set.
- If WSL does not start in the new mode, wslpp puts `.wslconfig` back and restarts WSL once more. The first start can take a minute or more; wslpp waits three minutes, then asks whether to go on waiting.
- `restore` takes the last switch back, for example when a VPN stops working. The file gets exactly its earlier content. If you edited it in the meantime, only `networkingMode` goes back.
- `--no-restart` only changes the file; the mode changes after your next `wsl --shutdown`. `--yes` skips the question, for scripts. After three minutes without an answer from WSL, it goes back by itself.
- Backups are next to `.wslconfig`, named `.wslconfig.wslpp-<time>.bak`. The last three are kept.
- If a switch is interrupted, for example by a closed window or a power failure, `wslpp network status` and the web interface say so. Run `network restore` to go back, or the same `set` again to finish it.
- wslpp does not edit a file in which the setting is unclear, such as one that has it twice. It shows the lines instead.

The web interface explains the effects and shows these commands, but cannot run them.

### Use wslpp in mirrored mode

For ports that WSL receives itself, `allowlist` has no effect. The web interface and `wslpp port list` show each port listening in WSL and what may keep other devices out: services that only listen on loopback or inside WSL, reserved ports, ports also used by a Windows program, and the Hyper-V firewall.

- **The result comes from the rules on this PC and is not tested from another device.** Routers and third-party firewalls are not checked. If wslpp cannot read the firewall, which may need administrator rights that it does not have, the port is shown as unknown. `port allow`, `port revoke` and `port clean` still work, because they ask for administrator rights.
- Some rules apply to all virtual machines, usually because Windows Firewall rules are merged into the Hyper-V firewall. wslpp counts them; on one machine (Windows 11 26100, WSL 2.4.11) such a rule was confirmed to open a WSL port.
- `wslpp port allow` creates rules named like `wslpp-tcp-8080`, and only changes or removes rules that it added.

#### Port mappings in mirrored mode

wslpp forwards the mappings in `predefined` that change the number. For example, `"666:22"` lets other devices use port 666 for SSH while port 22 stays closed in the Hyper-V firewall. `allowlist` applies to port 666 as in NAT mode, and no Hyper-V rule is needed. **Mappings left in the config from NAT mode are opened too.** UDP mappings also need `udpEnabled`.

- **The WSL service sees every client as `127.0.0.1`.** A service that trusts this PC, such as a database that needs no password locally, then trusts every device that can reach the mapping. Limit the clients with `allowlist`.
- `allowlist` only covers the mapped port. If the firewall also lets devices connect to the WSL port directly, they get past it. wslpp shows a warning when it sees this, and a note when it cannot tell.
- A mapping is only open while the service listens on `0.0.0.0` (or on `[::]` including IPv4) in WSL. A service that only listens on `127.0.0.1` is not forwarded, as in NAT mode.
- A mapping closes when a Windows program uses the WSL port number, so that other devices are not connected to that program. wslpp checks this at every scan and before every TCP connection. For UDP it checks again at most half a second apart while datagrams arrive. In the short gap after a check, traffic could still reach the program.
- **UDP datagrams larger than 1472 bytes are lost** between Windows and WSL in mirrored mode, and the sender gets no error. wslpp drops such datagrams from clients, counts them and writes this to its log once. Large replies from WSL can be lost without wslpp noticing. This was measured on one machine (Windows 11 26100, WSL 2.4.11).
- Not possible: mappings with the same number on both sides (not needed, WSL has the port on Windows already), to a [reserved port](#drawbacks-of-mirrored-mode), to a port in `ignoredPorts`, or to the Windows port of another mapping.
- While a mapping is open, a WSL program cannot use its Windows port number.

#### Check the network mode

To see which network mode WSL uses, and why it may differ from `.wslconfig`, run this in your own terminal. It only reads settings and never starts WSL:

```powershell
.\wslpp.exe network status
```

`wslpp doctor` includes the same check and the port list.

### Which to choose

Choose mirrored mode if you have Windows 11 22H2 or later, need IPv6 or multicast, or don't want another program running, and none of the drawbacks affect you. Choose NAT + wslpp if you have an older Windows version, need mapped UDP ports with large datagrams, want new ports opened automatically, or run into a mirrored mode problem.

Another option is [WSLHostPatcher](https://github.com/CzBiX/WSLHostPatcher), a third-party tool that patches `wslhost.exe` to listen on all interfaces. It must be run each time WSL starts, and antivirus software may flag it.

## Code signing policy

wslpp releases are not code-signed yet. We plan to use the free code signing that [SignPath Foundation](https://signpath.org/) offers to open source projects. Until then, you can compare a download with `SHA256SUMS` on the [release page](https://github.com/HobaiRiku/wsl2-auto-portproxy/releases).

Only programs that GitHub Actions builds from the source code in this repository will be signed.

| Role | Members |
| --- | --- |
| Committers and reviewers | [HobaiRiku](https://github.com/HobaiRiku) |
| Approvers, who approve the signing of each release | [HobaiRiku](https://github.com/HobaiRiku) |

Changes proposed by anyone else are reviewed by a committer before they are merged.

### Privacy

This program will not transfer any information to other networked systems unless specifically requested by the user or the person installing or operating it.

- wslpp has no telemetry, usage statistics or crash reports, and does not check for updates.
- Its purpose is to relay network traffic between WSL and the devices that connect to the forwarded ports. It does not store or log the content of that traffic or the addresses of these devices. Which ports are forwarded, and to whom, is up to you; see [Security](#security).
- The web interface is served by wslpp itself, accepts connections only from the same PC, and loads nothing from the internet.
- The config and logs stay on your PC. The logs contain the ports and addresses that wslpp listens on and forwards to, and error messages.

## Design notes

See [docs/design](docs/design) (in Chinese) for the architecture plan and implementation status.

## License

[MIT](LICENSE)
