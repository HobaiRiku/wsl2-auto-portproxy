# wsl2-auto-portproxy

wslpp (wsl2-auto-portproxy) forwards ports from WSL 2 to Windows. It finds the ports that are listening in your WSL distribution and opens the same ports on Windows, so other devices on your network can reach them. Ports are added and removed automatically as services start and stop.

![wslpp web interface](docs/images/overview.png)

## Features

- Automatic TCP forwarding, plus opt-in UDP forwarding
- Custom port mappings and ignored ports, applied without a restart
- Client IP allowlist per port
- Web interface (English / 中文 / 日本語)
- Runs in the background from Windows startup, with no password needed by default

## Requirements

- Windows on x64 or ARM64, with a WSL 2 distribution using the default NAT networking. In any other mode, such as [mirrored](#do-you-need-wslpp), wslpp pauses forwarding.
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
.\wslpp.exe install    # start now and with Windows; asks for UAC, not a password
.\wslpp.exe status
.\wslpp.exe stop       # stays stopped, even after a reboot, until start
.\wslpp.exe start
.\wslpp.exe uninstall  # keeps config and logs
```

`install` creates a scheduled task that runs wslpp under your Windows account, because WSL distributions belong to the user who installed them. **It does not ask for or store your password.** From startup, the task checks every 5 minutes and starts wslpp again if it has exited.

`install` also adds a Windows Firewall rule that lets other devices reach the forwarded ports. The program goes in `%ProgramData%\wslpp\bin`, and its config and logs in `%ProgramData%\wslpp\data`.

Background mode is new in 2.0. Please [report an issue](https://github.com/HobaiRiku/wsl2-auto-portproxy/issues) if it does not start or cannot see your distribution. Include the output of `.\wslpp.exe doctor`, which shows the account and distributions wslpp can see.

### Optional: install as a Windows service

Use this only if you specifically want a Windows service instead of a scheduled task. **This is the only mode that needs your password**, because Windows requires it to run a service under your account.

```powershell
.\wslpp.exe install --service  # asks for UAC and your Windows password
.\wslpp.exe start              # the service is not started by install
```

- For a Microsoft account, enter its online password. A Windows Hello PIN does not work.
- wslpp passes the password to Windows and does not save it in its own files. If you change your password later, update it in the service's properties too.
- `stop` lasts only until the next reboot, when the service starts again.

To switch between the two modes, run `uninstall` first.

### Upgrade

Unzip the new version and run this from its folder:

```powershell
.\wslpp.exe update
```

It replaces the installed program, restarts it, and restores the previous version if the new one does not start properly.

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

## Security

Forwarded ports listen on all IPv4 interfaces by default, and the firewall rule added by `install` applies to public networks too. Anyone who can reach your PC can reach those services. Limit access with `allowlist`, `listenAddress` or `onlyPredefined`, and don't expose ports to the internet unless you mean to.

IPv6 is off by default because IPv6 addresses are often reachable from the internet, with no router NAT in between. Before adding `"::"` to `listenAddress`, add an `allowlist` entry for each forwarded port, or make sure your router blocks inbound IPv6. The firewall rule added by `install` allows IPv6 as well.

IPv4 and IPv6 are opened separately. If one is taken by another program, or this PC has no IPv6, the other keeps working, and the web interface and `wslpp status` show the reason.

## Do you need wslpp?

You may not, depending on what you need:

- **Access from this PC only:** WSL already makes its ports available on Windows at `localhost`, through `wslhost.exe`. This is controlled by [`localhostForwarding`](https://learn.microsoft.com/en-us/windows/wsl/wsl-config) in `.wslconfig`, which is on by default. wslpp is for access from other devices.
- **Windows 11 22H2 or later:** WSL's [mirrored networking mode](https://learn.microsoft.com/en-us/windows/wsl/networking#mirrored-mode-networking) allows direct access from your local network. You may need to allow inbound connections in the Hyper-V firewall.
- **[WSLHostPatcher](https://github.com/CzBiX/WSLHostPatcher):** a third-party tool that patches `wslhost.exe` to listen on all interfaces, with no separate proxy process. It must be run each time WSL starts, and antivirus software may flag it.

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
