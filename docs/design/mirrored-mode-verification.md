# mirrored 模式实机验证清单

配合 [mirrored 设计](mirrored-mode-design.md) 使用。按“最可能推翻设计”排序；第 2、5 项不符则不实现功能 B；其余各项写明了不符时的处理。第 12–15 项对应模式检查、切换与统一管理，第 16 项是第 2 期 `port` 命令的验收。各项中的“预期”是设计所依赖的结果；已测过的以下表为准。

## 已有结果

2026-12-27，Windows 11 26100.9711、WSL 2.4.11，一台机器，没有使用其他设备，也没有改动防火墙。

| 项 | 结果 |
| --- | --- |
| 1 | 符合 |
| 2 | 本机部分符合；局域网访问和真实来源 IP 未测 |
| 3 | 符合。释放通常在 1 秒内，有一次 38.9 秒，因此必须保留重试 |
| 4 | 符合：同号或 `ignoredPorts` 端口不能作为映射目标 |
| 5 | 符合：WSL 的监听不出现在 Windows 监听表中 |
| 6 | 部分环境下读不到防火墙，此时显示“未知”。普通桌面窗口未测 |
| 7 | 未测 |
| 8 | 符合 |
| 9 | 1472 字节以内符合；1473 字节起收不到 |
| 10 | 符合：`::1` 不通 |
| 11 | 本机连 `127.0.0.1:5004` 被拒绝，改号映射绕不开保留端口；放行规则与局域网部分未测 |
| 12 | 符合；睡眠后的偏差未测 |
| 13 | 未测 |
| 14 | 符合 |
| 15 | 未测 |
| 16 | 未测 |
| 20 | 未测 |

## 准备

需要：Windows 11 22H2+、WSL 2.0.9+、发行版内有 `python3` 和 `ss`、同一局域网的另一台设备。测试端口为 18022、18080、18666。

- **普通窗口**：普通 PowerShell。
- **管理员窗口**：以管理员身份运行的 PowerShell。
- **WSL 窗口**：WSL 终端，整个过程保持打开，避免 WSL 自动停止。

先保存并关闭 WSL 中的工作，`wsl --shutdown` 会停止所有发行版。退出正在运行的 wslpp。

1. 普通窗口，记录环境并备份配置：

```powershell
$log = "$HOME\wslpp-mirrored.txt"
Start-Transcript $log
cmd /c ver
(Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion').UBR
wsl.exe --version
$cfg = "$HOME\.wslconfig"
if (Test-Path $cfg) { Copy-Item $cfg "$cfg.wslpp-test.bak" } else { 'no .wslconfig' }
notepad $cfg
```

2. 在已有的 `[wsl2]` 段内设置下面的值，没有则新建。暂时移除 `ignoredPorts`、`hostAddressLoopback`、`firewall` 以使用默认值：

```ini
[wsl2]
networkingMode=mirrored
```

3. 重启 WSL 并确认模式，预期输出 `mirrored`：

```powershell
wsl.exe --shutdown
wsl.exe -- wslinfo --networking-mode
```

4. 普通窗口，定义测试用转发函数。它打印来源地址，再转到本机回环；按 Ctrl+C 停止：

```powershell
function Start-TestRelay([int]$Listen, [int]$Target) {
  $l = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Any, $Listen)
  $l.Start()
  "listening on $Listen"
  try {
    while ($true) {
      if (-not $l.Pending()) { Start-Sleep -Milliseconds 100; continue }
      $c = $l.AcceptTcpClient()
      "from $($c.Client.RemoteEndPoint)"
      try {
        $u = [Net.Sockets.TcpClient]::new('127.0.0.1', $Target)
        $a = $c.GetStream().CopyToAsync($u.GetStream())
        $b = $u.GetStream().CopyToAsync($c.GetStream())
        [void]$b.Wait(5000)
        $u.Close()
      } catch { "error: $_" }
      $c.Close()
    }
  } finally { $l.Stop() }
}
```

5. 管理员窗口，让局域网能访问 Windows 的 18666：

```powershell
New-NetFirewallRule -Name wslpp-test-18666 -DisplayName 'wslpp test 18666' -Direction Inbound -Action Allow -Protocol TCP -LocalPort 18666 -RemoteAddress LocalSubnet
```

## 1. Windows 的监听是否出现在 WSL 的 ss 中

普通窗口 A 运行 `Start-TestRelay 18666 18022`，再开普通窗口 B：

```powershell
wsl.exe -- ss -H -l -n -t
Get-NetTCPConnection -State Listen -LocalPort 18666 | Format-Table LocalAddress, LocalPort, OwningProcess
```

预期：`ss` 中没有 18666，Windows 一侧有。
不符时：诊断须按 Windows 监听表排除自有端口；代理的循环检查不受影响。保持窗口 A 运行。

## 2. 改号转发与真实来源 IP

WSL 窗口：

```bash
python3 -m http.server 18022 --bind 0.0.0.0
```

普通窗口 B：

```powershell
curl.exe --max-time 5 -I http://127.0.0.1:18022/
curl.exe --max-time 5 -I http://127.0.0.1:18666/
```

另一台设备（`<WIN_IP>` 换成 Windows 的局域网 IP）：

```bash
curl --max-time 5 -I http://<WIN_IP>:18666/
curl --max-time 5 -I http://<WIN_IP>:18022/
```

预期：本机两次和局域网的 18666 都返回 200；局域网的 18022 超时。窗口 A 对局域网请求打印的是**另一台设备的 IP**；WSL 窗口记录的来源是 `127.0.0.1`。
不符时：18666 不通或看不到真实 IP，则 B 或 allowlist 不成立。18022 能连通，说明已有放行规则或默认放行，先查清原因再继续。

## 3. 同号端口与释放时间

保持 WSL 的 18022 运行，普通窗口 B：

```powershell
function Test-Bind([string]$Ip, [int]$Port) {
  $l = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Parse($Ip), $Port)
  try { $l.Start(); "$Ip`:$Port bind OK" } catch { "$Ip`:$Port $($_.Exception.InnerException.Message)" } finally { $l.Stop() }
}
Test-Bind 0.0.0.0 18022
Test-Bind 127.0.0.1 18022
```

预期：两次都失败。
WSL 窗口按 Ctrl+C，改为 `python3 -m http.server 18022 --bind 127.0.0.1`，重复两条 `Test-Bind`，记录结果。
然后再按 Ctrl+C 停掉服务，立即测量释放时间，最多等 2 分钟：

```powershell
$t = [Diagnostics.Stopwatch]::StartNew()
while ($t.Elapsed.TotalSeconds -lt 120) { $r = Test-Bind 0.0.0.0 18022; if ($r -like '*OK') { break }; Start-Sleep 1 }
"$r after $([int]$t.Elapsed.TotalSeconds)s"
```

不符时：WSL 监听期间 `127.0.0.1` 仍能绑定成功，说明 Windows 程序可抢走转发目标，B 必须依赖第 5 项的占用检查。

## 4. ignoredPorts 下的同号端口

1. 按 Ctrl+C 停止窗口 A 的转发函数。在 `.wslconfig` 加入以下内容，然后 `wsl.exe --shutdown`，重新打开 WSL 窗口：

```ini
[experimental]
ignoredPorts=18022
```

2. 窗口 A 运行 `Start-TestRelay 18022 18080`，此时 18080 无人监听。
3. WSL 窗口运行 `python3 -m http.server 18022 --bind 0.0.0.0`。
4. 普通窗口 B：

```powershell
curl.exe --max-time 5 -I http://127.0.0.1:18022/
wsl.exe -- curl --max-time 5 -I http://127.0.0.1:18022/
```

预期：WSL 能启动 18022；Windows 的请求进入窗口 A（打印 `from`），而不是 WSL。这证明同号或 `ignoredPorts` 端口不能作为映射目标。记录 WSL 内的请求到达哪一边。
恢复：停止两边程序，删除 `ignoredPorts` 一行，`wsl.exe --shutdown`，重新打开 WSL 窗口。

## 5. Windows 监听表能否区分两边的占用

WSL 窗口运行 `python3 -m http.server 18022 --bind 0.0.0.0`，普通窗口 B：

```powershell
Get-NetTCPConnection -State Listen -LocalPort 18022 -ErrorAction SilentlyContinue | Format-Table LocalAddress, LocalPort, OwningProcess
netstat.exe -ano | Select-String ':18022\s'
```

预期：没有记录，或所属 PID 固定且可识别。若有 PID，执行 `Get-Process -Id <PID>` 并记录名称。
停止 WSL 的服务，等第 3 项测得的释放时间过去，窗口 A 运行 `Start-TestRelay 18022 18080`，重复上面的命令。
预期：出现普通 PowerShell 进程的 PID，与前一种情况可以明确区分。完成后停止窗口 A。
不符时：两种情况无法区分，则 B 不能防止把流量转给 Windows 程序，不应发布。

## 6. 读取 Hyper-V 防火墙

普通窗口与管理员窗口各执行一次，比较输出：

```powershell
$wsl = '{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}'
Get-NetFirewallHyperVVMSetting -PolicyStore ActiveStore -Name $wsl | Format-List *
Get-NetFirewallHyperVProfile -PolicyStore ActiveStore | Format-List *
(Get-NetFirewallHyperVRule -PolicyStore ActiveStore -VMCreatorId $wsl | Measure-Object).Count
(Measure-Command { Get-NetFirewallHyperVRule -PolicyStore ActiveStore }).TotalSeconds
```

预期：管理员窗口能读到设置和规则，`DefaultInboundAction` 为 `Block`，`LoopbackEnabled` 为 `True`。记录普通窗口能否读到。
不符时：A 的防火墙结论降级为“未知”，由用户在管理员窗口检查。

## 7. 单端口放行与来源限制

WSL 窗口运行 `python3 -m http.server 18080 --bind 0.0.0.0`。先从另一台设备访问 18080，预期超时。管理员窗口（`<CLIENT_IP>` 换成另一台设备的 IP）：

```powershell
$wsl = '{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}'
New-NetFirewallHyperVRule -Name wslpp-tcp-18080 -DisplayName 'wslpp: WSL TCP 18080' -Direction Inbound -Action Allow -VMCreatorId $wsl -Protocol TCP -LocalPorts 18080 -RemoteAddresses <CLIENT_IP>
Get-NetFirewallHyperVRule -Name wslpp-tcp-18080 | Format-List *
```

预期：另一台设备可访问 18080，WSL 记录其真实 IP。普通窗口执行同一条 `New-` 命令（把名称改为 `wslpp-tcp-18081`）应因权限失败。

验证修改来源限制，换成一个不使用的地址，再从另一台设备访问，预期超时：

```powershell
Set-NetFirewallHyperVRule -Name wslpp-tcp-18080 -RemoteAddresses 192.0.2.1
Get-NetFirewallHyperVRule -Name wslpp-tcp-18080 | Format-List *
```

验证按归属清理，只删除符合名称的规则。**不要运行不带参数的 `Remove-NetFirewallHyperVRule`，它会删除全部规则。**

```powershell
$mine = @(Get-NetFirewallHyperVRule | Where-Object { $_.Name -match '^wslpp-(tcp|udp)-\d{1,5}$' })
$mine | Format-Table Name, DisplayName
foreach ($r in $mine) { Remove-NetFirewallHyperVRule -Name $r.Name }
```

预期：列出并删除的只有 `wslpp-tcp-18080`。

最后验证 Windows 防火墙规则的合并，管理员窗口：

```powershell
New-NetFirewallRule -Name wslpp-test-18080 -DisplayName 'wslpp test 18080' -Direction Inbound -Action Allow -Protocol TCP -LocalPort 18080 -RemoteAddress LocalSubnet
Get-NetFirewallHyperVRule -PolicyStore ActiveStore | Where-Object { $_.LocalPorts -contains '18080' } | Format-List *
```

预期：另一台设备可访问 18080。记录 `ActiveStore` 是否列出这条合并规则；若没有，A 必须另外读取 Windows 防火墙规则。

恢复：

```powershell
Remove-NetFirewallRule -Name wslpp-test-18080
```

## 8. ss 如何显示双栈与仅 IPv6

WSL 窗口：

```bash
python3 - <<'PY'
import socket, subprocess
def listen(port, only):
    s = socket.socket(socket.AF_INET6)
    s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, only)
    s.bind(("::", port)); s.listen()
    return s
a, b = listen(18080, 0), listen(18022, 1)
subprocess.run(["ss", "-H", "-l", "-n", "-t", "-e"])
PY
```

预期：18080 显示为 `*:18080`；18022 显示为 `[::]:18022` 且带 `v6only:1`。

## 9. 回环 UDP 双向收发

WSL 窗口：

```bash
python3 -c 'import socket; s=socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.bind(("0.0.0.0",18022)); [s.sendto(d,a) for d,a in iter(lambda: s.recvfrom(65535), None)]'
```

普通窗口 B：

```powershell
$u = [Net.Sockets.UdpClient]::new()
$u.Client.ReceiveTimeout = 5000
$u.Connect('127.0.0.1', 18022)
[void]$u.Send([byte[]](1, 2, 3), 3)
$ep = [Net.IPEndPoint]::new([Net.IPAddress]::Any, 0)
$u.Receive([ref]$ep); "reply from $ep"
$u.Close()
```

预期：收到 `1 2 3`，来源为 `127.0.0.1:18022`。不符则不做 UDP。

## 10. ::1

WSL 窗口运行 `python3 -m http.server 18022 --bind ::1`，普通窗口 B：

```powershell
curl.exe --max-time 5 -g -I 'http://[::1]:18022/'
```

预期：失败。若成功，只记录，首版仍只用 `127.0.0.1`。

## 11. 不转给 Linux 的端口

WSL 窗口运行 `python3 -m http.server 5004 --bind 0.0.0.0`。管理员窗口：

```powershell
New-NetFirewallHyperVRule -Name wslpp-tcp-5004 -DisplayName 'wslpp: WSL TCP 5004' -Direction Inbound -Action Allow -VMCreatorId '{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}' -Protocol TCP -LocalPorts 5004 -RemoteAddresses <CLIENT_IP>
```

另一台设备访问 `<WIN_IP>:5004`，预期仍不通。Windows 本机执行 `curl.exe --max-time 5 -I http://127.0.0.1:5004/`，实测被拒绝：改号映射也连不到这个端口，因此不提供“改号绕开”的建议。

恢复：

```powershell
Remove-NetFirewallHyperVRule -Name wslpp-tcp-5004
```

## 12. 实际模式、配置与生效时间

WSL 保持运行。普通窗口，此时配置和实际都是 `mirrored`：

```powershell
function Show-Mode {
  $up = [double]((wsl.exe -- cat /proc/uptime) -split ' ')[0]
  "effective:  $(wsl.exe -- wslinfo --networking-mode)"
  "vm started: $((Get-Date).AddSeconds(-$up))"
  "file saved: $((Get-Item "$HOME\.wslconfig").LastWriteTime)"
}
Show-Mode
notepad "$HOME\.wslconfig"
```

把 `networkingMode` 改为 `nat` 并保存，**不重启**，再运行 `Show-Mode`。
预期：实际仍为 `mirrored`，保存时间晚于启动时间。随后运行 `wsl.exe --shutdown` 和 `Show-Mode`，预期实际变为 `nat`，保存时间早于启动时间。
再让电脑睡眠几分钟，唤醒后运行 `Show-Mode`，记录启动时间的偏差。
不符时：不能用时间判断“尚未重启”，只能显示“配置与实际不一致”。

## 13. 启用失败时的表现

不修改注册表或策略，用无法识别的值模拟。把 `networkingMode` 改为 `wslpp-test`，然后：

```powershell
wsl.exe --shutdown
wsl.exe -- wslinfo --networking-mode 2>&1
"exit $LASTEXITCODE"
```

预期：实际为 `nat`，并可能有警告。记录警告原文，以及它是否混入 `wslinfo` 的输出：若混入，解析时只能取最后一行并校验取值。

## 14. 重复设置以哪一个为准

把相关部分改为以下内容，执行 `wsl.exe --shutdown` 和 `wsl.exe -- wslinfo --networking-mode`：

```ini
[wsl2]
networkingMode=mirrored # wslpp test
networkingMode=nat
```

预期：`mirrored`，即第一个生效，且行尾注释不影响取值。然后改为只在旧位置设置，重复检查，预期也是 `mirrored`：

```ini
[experimental]
networkingMode=mirrored
```

不符时：记录结果。重复设置本来就不自动修改；若旧位置无效，则 D 应报告该行不起作用，E 改为写入 `[wsl2]`。

## 15. 切换的影响与 NAT 下的 Hyper-V 规则

1. 恢复为 `[wsl2]` 下的 `networkingMode=mirrored`，重启 WSL。若安装了 Docker Desktop，先启动它和一个测试容器。
2. 普通窗口记录运行中的发行版，关闭后确认全部停止，再看 Docker Desktop 是否自行恢复：

```powershell
wsl.exe --list --running
wsl.exe --shutdown
wsl.exe --list --running
Start-Sleep 60
wsl.exe --list --running
```

预期：第二次没有运行中的发行版。记录 60 秒后的列表；若 Docker Desktop 已自动启动 WSL，切换流程须在写好配置之后才关闭 WSL（设计已如此）。

3. 按第 7 项再建一条放行 `<CLIENT_IP>` 的 `wslpp-tcp-18080` 规则，把模式改为 `nat` 并重启 WSL。WSL 窗口运行 `python3 -m http.server 18080 --bind 0.0.0.0`，不启动 wslpp，从另一台设备访问 18080。

预期：不通，说明 NAT 下遗留的 Hyper-V 规则不会让端口可达。
4. 普通窗口启动 wslpp（`.\wslpp.exe`），再从另一台设备访问 18080。

预期：无需任何放行即可访问（前台运行时若 Windows 弹出防火墙提示，先允许并记录）。这是切换到 NAT 前必须提醒用户的变化。完成后停止 wslpp，并删除规则：

```powershell
Remove-NetFirewallHyperVRule -Name wslpp-tcp-18080
```

## 16. 第 2 期：`port` 命令与防火墙判定

**每一条防火墙改动都要先得到所有者批准。** 只使用测试端口 TCP 18080 和 UDP 18081，来源只填另一台测试设备的 IP（下文 `<CLIENT_IP>`），不使用 `any`，也不改任何默认设置。

开始前在管理员窗口保存规则，结束后对比：

```powershell
function Save-Rules($f) { Get-NetFirewallHyperVRule -PolicyStore PersistentStore | Sort-Object Name | ForEach-Object { "$($_.Name)|$($_.Enabled)|$($_.Action)|$($_.VMCreatorId)|$($_.Protocol)|$($_.LocalPorts -join ',')|$($_.RemoteAddresses -join ',')" } | Set-Content $f }
Save-Rules "$HOME\wslpp-hv-before.txt"
```

命令中的 `wslpp.exe` 为本期测试版，前台运行一份并设好 `--home`，不替换已安装的版本。WSL 为 mirrored 模式，WSL 内运行 `python3 -m http.server 18080 --bind 0.0.0.0`。

| 步 | 操作 | 新增或改动的规则 | 来源范围 | 预期 | 还原 |
| --- | --- | --- | --- | --- | --- |
| 1 | 普通窗口：`wslpp port list`；网页“端口”页 | 无 | — | 18080 为“被防火墙阻止”；检查时间会更新；读不到防火墙时为“未知”，不能是“已放行” | 无需 |
| 2 | `wslpp port allow 18080 --protocol tcp --from <CLIENT_IP>`，UAC 后先答 N | 无 | — | 提示未确认、没有改动；规则列表不变 | 无需 |
| 3 | 同一命令，答 y | 新增 `wslpp-tcp-18080`：WSL、入站、允许、TCP 18080、所有网络类型 | 仅 `<CLIENT_IP>` | 另一台设备能访问，WSL 记录其真实 IP；第三台设备（若有）不能访问；端口页显示来源为 `<CLIENT_IP>` | 第 5 步 |
| 4 | `wslpp port allow 18080 --protocol tcp --from 192.0.2.1` | 修改同一条规则的来源 | 仅 192.0.2.1（文档保留地址，无设备） | 规则数不变，另一台设备不再能访问 | 第 5 步 |
| 5 | `wslpp port revoke 18080 --protocol tcp` | 删除 `wslpp-tcp-18080` | — | 只删除这一条；另一台设备不能访问 | 即还原 |
| 6 | `wslpp port allow 18081 --protocol udp --from <CLIENT_IP>` | 新增 `wslpp-udp-18081`：WSL、入站、允许、UDP 18081 | 仅 `<CLIENT_IP>` | UDP 回显服务能收到另一台设备的报文 | 第 8 步 |
| 7 | 管理员 PowerShell 手工新增两条相似规则：`New-NetFirewallHyperVRule -Name wslpp-tcp-18080-manual -DisplayName test -Direction Inbound -Action Allow -VMCreatorId '{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}' -Protocol TCP -LocalPorts 18080 -RemoteAddresses 192.0.2.1`，以及同参数但 `-Name wslpp-tcp-18082 -VMCreatorId '{9E288F02-CE00-4D9E-BE2B-14CE463B0298}'` | `wslpp-tcp-18080-manual`；`wslpp-tcp-18082`（非 WSL） | 仅 192.0.2.1 | `wslpp port allow 18082 …` 拒绝执行，说明规则不是 wslpp 创建的 | 第 9 步 |
| 8 | `wslpp port clean` | 删除 `wslpp-udp-18081` | — | 列出并删除的只有这一条，第 7 步的两条仍在；再运行一次提示没有可删除的规则 | 即还原 |
| 9 | 逐条按名称删除：`Remove-NetFirewallHyperVRule -Name wslpp-tcp-18080-manual`、`Remove-NetFirewallHyperVRule -Name wslpp-tcp-18082` | 删除第 7 步的两条 | — | 规则恢复原状 | 即还原 |
| 10 | 验证合并规则是否对 WSL 起作用：`New-NetFirewallRule -Name wslpp-test-18080 -DisplayName 'wslpp test 18080' -Direction Inbound -Action Allow -Protocol TCP -LocalPort 18080 -RemoteAddress <CLIENT_IP>` | Windows 防火墙规则 `wslpp-test-18080`，并合并出一条 `VMCreatorId` 为 `Any` 的同名 Hyper-V 规则 | 仅 `<CLIENT_IP>` | 记录另一台设备能否访问，以及端口页的说明。这一步决定 `Any` 规则的文案 | `Remove-NetFirewallRule -Name wslpp-test-18080` |

卸载清理要替换已安装版本，本次不测；建议在没有安装 wslpp 的机器或虚拟机上，先完成第 6 步再运行 `wslpp uninstall`，预期只删除 `wslpp-udp-18081`。

结束后对比，预期没有输出：

```powershell
Save-Rules "$HOME\wslpp-hv-after.txt"
Compare-Object (Get-Content "$HOME\wslpp-hv-before.txt") (Get-Content "$HOME\wslpp-hv-after.txt")
```

若中途中断，在管理员窗口按名称逐条删除上表中的规则；**不要运行不带参数的 `Remove-NetFirewallHyperVRule`**。

## 17. 第 3 期：模式切换命令

2026-12-27 的结果（Windows 11 26100.9711、WSL 2.4.11，开始时为 NAT，配置中没有 `networkingMode`）：

| 内容 | 结果 |
| --- | --- |
| 切换到 mirrored | 通过，确认后约 8 秒完成 |
| 提权窗口运行、确认时输入别的内容 | 都拒绝，没有写入 |
| 文件被其他程序占用 | 替换失败，文件不变 |
| `--no-restart`，再 `restore` | 只改文件；还原后逐字节一致 |
| WSL 没有以目标模式启动 | 自动还原并再次重启，文件逐字节一致 |
| `restore` 途中按 Ctrl+C | 说明了状态和备份；`network status` 显示未完成；再次 `restore` 完成 |
| `port` 命令（TCP、UDP）：放行、换来源、撤销 | 与另一台设备的实际连接结果一致 |
| 启动后首次进入发行版 | 都在几秒内，没有遇到半分钟的等待 |

发现两个问题，都已修改，**修改后还没有在真机上验证**：

1. 替换后 `.wslconfig` 多出显式条目 `(A;;FA;;;BA)`。用同一方式写临时文件、但只移动而不替换的备份文件没有这一条，因此它是 `ReplaceFileW` 这一步产生的；为什么会产生，文档没有说明，没有查明。该组原本就有相同的继承权限，访问范围没有变化。多次替换后仍只有一条。
2. `set --no-restart` 后马上运行 `network status`，没有提示需要重启。

待验证（普通窗口，不重启 WSL）：

```powershell
$cfg = "$HOME\.wslconfig"
(Get-Acl $cfg).Sddl; (Get-FileHash $cfg).Hash
.\wslpp.exe network set mirrored --no-restart
(Get-Acl $cfg).Sddl
.\wslpp.exe network status
.\wslpp.exe network restore
(Get-Acl $cfg).Sddl; (Get-FileHash $cfg).Hash
```

预期：三次的 SDDL 完全相同，两次的哈希相同；`network status` 提示保存工作后运行 `wsl --shutdown`。原来没有 `.wslconfig` 时跳过本项。
另外在 Windows 上运行 `go test ./internal/netswitch`，其中 `TestReplaceKeepsTheSecurityDescriptor` 会对只有继承条目、混合、受保护等情况比较替换前后的安全描述符。

## 18. 第 4 期：TCP 改号映射

**未执行。需所有者批准后再做。** 不改 Hyper-V 规则。前台运行测试版并设好独立的 `--home`，不替换已安装的版本；若已安装版本正在运行，先停止它，避免端口冲突。WSL 为 mirrored 模式，另一台设备的 IP 记为 `<CLIENT_IP>`。

需要一条临时的 Windows 防火墙规则（管理员窗口），测试后按名称删除：

```powershell
New-NetFirewallRule -Name wslpp-test-18666 -DisplayName 'wslpp test 18666' -Direction Inbound -Action Allow -Protocol TCP -LocalPort 18666 -RemoteAddress <CLIENT_IP>
```

测试版的配置：

```json
{
  "schemaVersion": 1,
  "predefined": { "tcp": ["18666:18022", "18667:18023", "18668:5004", "18024:18024"] },
  "allowlist": { "tcp": { "18666": ["<CLIENT_IP>"] } }
}
```

WSL 窗口：`python3 -m http.server 18022 --bind 0.0.0.0`，另开一个窗口运行 `python3 -m http.server 18023 --bind 127.0.0.1`。

| 步 | 操作 | 预期 |
| --- | --- | --- |
| 1 | `wslpp port list`；网页“端口”页 | 18666 已转发；18667 为只监听回环；18668 为保留端口；18024 不出现映射行；页面和命令都提示服务看到的来源是 `127.0.0.1` |
| 2 | 另一台设备访问 `http://<PC_IP>:18666` | 成功。WSL 服务记录的来源为 `127.0.0.1` |
| 3 | 另一台设备直接访问 `http://<PC_IP>:18022` | 失败（Hyper-V 防火墙没有放行） |
| 4 | `wslpp port allow 18666 --protocol tcp --from 192.0.2.1`，另一台设备再访问 | 不弹 UAC，只改配置；访问失败。这证明 wslpp 看到的是真实来源 IP（第 2 项遗留的部分） |
| 5 | 改回 `--from <CLIENT_IP>`，再访问 | 成功 |
| 6 | `wslpp port revoke 18666 --protocol tcp` | 另一台设备失败；本机 `curl.exe http://127.0.0.1:18666` 成功。之后改回第 5 步 |
| 7 | 停止 18022 的服务，约 3 秒后看状态 | 显示没有监听，Windows 的 18666 已释放（`Get-NetTCPConnection -LocalPort 18666 -State Listen` 没有结果） |
| 8 | 普通窗口用 `[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 18022).Start()` 占用 18022，再看状态 | 显示被 Windows 程序占用；另一台设备连不上 18666。释放后重新启动 WSL 服务，映射恢复；释放可能延迟数十秒 |
| 9 | 用浏览器或 `curl.exe` 下载一个大文件时，编辑配置中的其他项 | 下载不中断 |
| 10 | `wsl --shutdown`（先保存所有发行版中的工作） | 映射关闭；wslpp 不启动 WSL |

另外在 Windows 上运行 `go test ./lib/service`，其中有占用查询的 Windows 专用测试。

还原：停止测试版并删除它的 `--home` 目录；管理员窗口运行 `Remove-NetFirewallRule -Name wslpp-test-18666`。若运行测试版时 Windows 弹出防火墙提示，选择取消，并在事后删除由此产生的 `wslpp.exe` 规则。这类阻止规则优先于放行规则，会使第 2 步失败。

## 19. 第 5 期：UDP 改号映射

**未执行。需所有者批准后再做。** 准备同第 18 项，临时防火墙规则换成 UDP（管理员窗口），测试后运行 `Remove-NetFirewallRule -Name wslpp-test-18666-udp`：

```powershell
New-NetFirewallRule -Name wslpp-test-18666-udp -DisplayName 'wslpp test 18666 UDP' -Direction Inbound -Action Allow -Protocol UDP -LocalPort 18666 -RemoteAddress <CLIENT_IP>
```

配置中加入 `"udpEnabled": true`、`"predefined": { "udp": ["18666:18022"] }` 和 `"allowlist": { "udp": { "18666": ["<CLIENT_IP>"] } }`。WSL 窗口运行第 9 项的回显程序。另一台设备上发送并等待回复，`N` 为字节数：

```bash
python3 -c 'import socket,sys; s=socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.settimeout(3); s.sendto(b"x"*int(sys.argv[2]),(sys.argv[1],18666)); print(len(s.recvfrom(65535)[0]))' <PC_IP> N
```

| 步 | 操作 | 预期 |
| --- | --- | --- |
| 1 | `wslpp port list`；网页“端口”页和映射表单 | 18666/UDP 已转发；三处都写明 1472 字节的限制 |
| 2 | N = 10、1472 | 收到同样长度的回复 |
| 3 | N = 1473、4000 | 超时。网页显示丢弃的超长报文数为 2，日志只有一条警告 |
| 4 | 确定丢失的方向：在 WSL 中改用收到任何报文都回 1473 字节的程序，另一台设备发 10 字节 | 记录是否收到。收不到说明 WSL 到 Windows 方向也会丢失 |
| 5 | 来源改为 192.0.2.1 后重复第 2 步 | 超时，且没有弹出 UAC |
| 6 | 改回来源并让另一台设备每 100 毫秒发一个报文；停止 WSL 回显程序，再用 `[Net.Sockets.UdpClient]::new([Net.IPEndPoint]::new([Net.IPAddress]::Loopback, 18022))` 占用端口 | Windows 程序收不到报文；状态变为没有监听或被 Windows 程序占用 |
| 7 | `udpEnabled` 改为 false | 状态为 UDP 转发已关闭，Windows 的 UDP 18666 释放；`port allow 18666 --protocol udp …` 拒绝并说明 |

第 6 步中，若 Windows 程序在上一次检查后的 500 毫秒内占用端口，可能收到少量报文，属已知的极短间隔。

## 20. 后台以普通权限运行

**未执行。需所有者批准后再做。** 对应 [ADR 003](adr-003-background-task-rights.md)。除注明外都不重启 WSL。

| 步 | 操作 | 预期 |
| --- | --- | --- |
| 1 | 记录现有任务定义、程序和配置的哈希并备份，然后用新版 `update` | 升级完成且能读到 WSL；配置哈希不变；任务的登录类型为 `Interactive`，运行级别为 `Limited` |
| 2 | 查看 wslpp 进程的完整性级别和会话 | 中等级别；与桌面相同的会话，不是 0 |
| 3 | 在 WSL 中运行一个 Windows 程序，例如 `whoami.exe` | 正常；与 wslpp 升级前后都一样 |
| 4 | 普通窗口执行第 6 项的防火墙读取，再打开端口页 | 记录能否读到。读不到时端口为“未知”，规则存在与否也为“未知”，不出现“已放行”或“被阻止” |
| 5 | 提权窗口运行 `wslpp doctor`、`wslpp network status` | 不运行 WSL 命令，并说明原因 |
| 6 | 普通窗口运行 `wslpp port allow`、`revoke`、`clean`，经 UAC 批准 | 与第 16 项一致 |
| 7 | 配置中映射一个 1024 以下且空闲的端口 | 能监听 |
| 8 | 保存一次配置，查看日志是否继续写入 | 旧文件和新文件都能写 |
| 9 | 结束 wslpp 进程，等待最多 5 分钟 | 自动恢复 |
| 10 | 注销后再登录；锁屏后从另一台设备访问 | 注销后停止，登录后自动启动；锁屏时继续转发 |

退回：用新版 `uninstall`，再用旧版 `install`。不要用旧版的 `update`。

## 全部恢复

停止 WSL 和 PowerShell 中的测试程序。管理员窗口：

```powershell
Get-NetFirewallRule -Name 'wslpp-test-*' -ErrorAction SilentlyContinue | Remove-NetFirewallRule
foreach ($n in 'wslpp-tcp-18080', 'wslpp-tcp-18081', 'wslpp-udp-18081', 'wslpp-tcp-18080-manual', 'wslpp-tcp-18082', 'wslpp-tcp-5004') { Get-NetFirewallHyperVRule -Name $n -ErrorAction SilentlyContinue | ForEach-Object { Remove-NetFirewallHyperVRule -Name $n } }
```

普通窗口，恢复原配置。若准备时显示 `no .wslconfig`，则删除测试时新建的文件：

```powershell
$cfg = "$HOME\.wslconfig"
if (Test-Path "$cfg.wslpp-test.bak") { Move-Item -Force "$cfg.wslpp-test.bak" $cfg } else { Remove-Item $cfg }
wsl.exe --shutdown
wsl.exe -- wslinfo --networking-mode
Stop-Transcript
```

预期：输出测试前的网络模式。若第 15 项中 Windows 弹出防火墙提示并新建了 `wslpp.exe` 规则，在“允许应用通过防火墙”中移除。反馈时附上 `wslpp-mirrored.txt`、各项结果和 WSL 窗口输出；日志含用户名、计算机名和局域网 IP，公开前请先删去。
