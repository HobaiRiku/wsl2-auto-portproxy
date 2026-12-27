# mirrored 网络模式支持与统一端口管理：设计

状态：第 1 期（只读检查）、第 2 期（放行端口、统一端口管理）和第 3 期（模式切换命令）已实现，并在一台真机上验证（见验证清单第 17 项）；第 3 期在真机测试后又改了安全描述符的还原，这一处尚未在真机验证。第 4 期（TCP 改号）和第 5 期（UDP 改号）已实现，尚未在真机验证，步骤见验证清单第 18、19 项。2026-12-27 按真机结果修订。

“现状”一节记录的是设计时的代码（`5a04939`）。实机步骤和已有结果见 [验证清单](mirrored-mode-verification.md)。

## 结论

| 功能 | 可行性 | 前提 |
| --- | --- | --- |
| A 端口可达性诊断 | 可行 | 端口占用可以区分；读不到 Hyper-V 防火墙时降级为“未知 + 可复制的检查命令” |
| B 改号与来源限制（TCP） | 本机条件已通过 | 发布前须从另一台设备确认真实来源 IP（清单第 2 项）。只代理显式映射，同号一律不代理 |
| B 的 UDP | 可行但有硬限制，排在 TCP 之后 | 所有者已决定要做。单个报文超过 1472 字节会丢失（清单第 9 项），界面、命令和 README 都要写明 |
| C 放行单个端口 | 可行 | 微软文档已给出命令且支持来源地址；只提供 CLI + UAC，网页只给命令 |
| D 模式检查 | 可行 | 实际模式和配置都能读到；不一致的原因部分只能推断，界面须写明“可能” |
| E 模式切换 | 可行 | 改文件不需要管理员权限；只提供 CLI，切换后由 CLI 启动目标发行版确认，失败自动还原 |
| F 统一端口管理 | 可行 | 两种模式用同一组操作，底层机制不同；依赖 A、C |

mirrored 下默认不需要代理：同号端口由局域网直接访问 WSL。wslpp 只补原生没有的部分：说明为什么访问不到、改端口号并限制来源、安全地放行端口、检查和切换模式。

证据标记：**[文档]** 微软或 Go 文档已证实；**[代码]** 本仓库或 Go 标准库代码已证实；**[实机 n]** 以 Win11 上的测试为准，n 为清单编号；已有结果写在该行，只在一台机器上测过（Windows 11 26100、WSL 2.4.11）。microsoft/WSL 的源码、测试只作参考，写作“参考”，不当作证据。

## 现状

- 探测脚本在非 NAT 模式提前退出，不取端口（`lib/service/scanner.go` 的 `probeScript`、`Scan`）。[代码]
- Controller 只在 `NetworkMode == "nat"` 时规划，否则停掉全部代理（`internal/controller/controller.go` 的 `Reconcile`）；UI 只显示一条提示。[代码]
- `ParseLinuxPorts` 丢弃只监听 `127.0.0.1` 的端口，也不保留监听地址，无法用于诊断。[代码]
- `install` 按程序路径加了一条 Windows 防火墙规则，对所有网络配置文件生效。[代码]
- 管理 API 无登录，只校验 loopback 与 Host/Origin。Origin 为空的请求会放行，因此任意本机程序都能调用。[代码]
- 后台任务以 `OwnerSID` 对应的账户在登录后运行，只有普通权限（[ADR 003](adr-003-background-task-rights.md)），数据目录由 `--home` 指向 `%ProgramData%\wslpp\data`；wslpp 从未读取过 `.wslconfig`。[代码]

## 关键事实与假设

| # | 内容 | 依据 |
| --- | --- | --- |
| 1 | mirrored 需 Windows 11 22H2+，可从局域网直接连到 WSL，但需放行 Hyper-V 防火墙入站 | [文档：networking][net] |
| 2 | Windows 与 WSL 可用 `127.0.0.1` 互连；Linux 连 Windows 时 `::1` 不支持 | [文档][net] |
| 3 | Windows 经 `::1` 连 Linux 全部超时，按不支持设计 | [实机 10]，符合 |
| 4 | 主机与 WSL 间的回环流量不需要 Hyper-V 规则（`LoopbackEnabled`，WSL 默认开启） | [文档：Hyper-V firewall][hv] |
| 5 | Windows 已占用的端口，Linux 默认不能绑定，除非列入 `ignoredPorts` | [文档：wsl-config][cfg]（由 `ignoredPorts` 说明得出） |
| 6 | 反方向：Linux 已监听的端口，Windows 不能再绑定，任何地址都不行 | [实机 3]，符合；参考 WSL 测试 `GuestPortCantBeBoundByHost` |
| 7 | Windows 上的监听不会出现在 WSL 的 `ss` 中 | [实机 1]，符合；`ss` 读的是 Linux 内核的 socket，微软文档没有直接说明 |
| 8 | 发往 Windows 所占端口的局域网流量进入 Windows 程序，且能看到真实来源 IP | [实机 2]，**未测** |
| 9 | UDP 68、TCP 135/1900/2869/3702/5004/5357/5358 的入站流量不会转给 Linux；从本机 `127.0.0.1` 连 5004 也被拒绝，所以改号映射绕不开 | [文档：troubleshooting][ts]、[实机 11] |
| 10 | `hostAddressLoopback` 默认关闭，此时本机不能用自己的局域网 IP 与 WSL 互连；只支持 IPv4 | [文档][cfg] |
| 11 | Hyper-V 默认阻止入站；`AllowHostPolicyMerge` 默认开启，Windows 防火墙中只含五元组条件的规则也会作用于 WSL。这些规则以同一 ID 出现在 Hyper-V 规则列表中，`VMCreatorId` 为 `Any` | [文档：VMSetting][vms]、[实机 6]；是否真的放行 WSL **未测**（清单第 7 项） |
| 12 | wslpp 自己的 Windows 防火墙规则带程序条件，不会合并给 WSL | [代码] + [文档][vms] |
| 13 | Go 在 Windows 上做 TCP 监听时不设置 `SO_REUSEADDR`，也不设置 `SO_EXCLUSIVEADDRUSE`；后者意味着同账户的其他程序仍可绑定同端口的具体地址 | [代码：Go `sockopt_windows.go`]、[文档：端口独占][excl]；ADR 002 已决定不设独占 |
| 14 | `.wslconfig` 位于 `%UserProfile%`，对该用户的所有 WSL 2 发行版生效；整个 WSL 虚拟机停止再启动后才生效 | [文档][cfgfile] |
| 15 | `wsl --shutdown` 立即终止所有运行中的发行版和虚拟机 | [文档][basic] |
| 16 | `networkingMode` 为未知值时使用 NAT；NAT 启动失败时会回退到 Consomme（WSL 2.3.25+） | [文档][cfgfile] |
| 17 | 企业策略可禁止自定义网络模式，也可改变默认模式 | [文档：Intune][intune] |
| 18 | mirrored 条件不满足时 WSL 回退到 NAT，网络初始化失败时变为 `none` | [实机 13]；参考 WSL 源码，条件含 Windows 版本、内核、`DisabledComponents = 0xFF` |
| 19 | 同一设置重复出现时以第一个为准；旧位置 `[experimental]` 下的 `networkingMode` 仍有效 | [实机 14]；参考 WSL 源码 |
| 20 | 后台任务使用所有者登录后的会话，能读取该账户可读的文件；主目录在断开的网络位置时仍会失败 | [ADR 003](adr-003-background-task-rights.md) |
| 21 | 读取 Hyper-V 防火墙可能失败，因此结论须允许“未知”。返回的规则为空时也按读不到处理：Windows 有内置规则，空列表可能只是没有权限 | [实机 6] |
| 22 | WSL 的监听不出现在 Windows 监听表中，因此能分清两边的占用 | [实机 5] |
| 23 | WSL 停止监听后，Windows 端口通常 1 秒内释放，但测到过一次 38.9 秒 | [实机 3] |
| 24 | Windows 到 WSL 的回环 UDP，单个报文 1472 字节以内可往返，1473 字节起收不到 | [实机 9] |
| 25 | 实测机器上 171 条生效规则中，161 条的 `VMCreatorId` 是 `Any`，只有 10 条专属 WSL | [实机 6] |

## 功能 A：端口可达性诊断

### 采集

1. mirrored 下同样执行 `ss`，但不取 `eth0` 地址。新增保留监听地址的解析函数，NAT 的 `ParseLinuxPorts` 改为在其上过滤，行为不变。
2. 地址分类：通配；回环（`127.0.0.0/8`、`::1`）；Windows 网卡也有的地址（可达，但仅限该地址）；其他地址（如 Docker 网桥、DNS 隧道的 `10.255.255.254`，标为“仅 WSL 内部”）。
3. IPv6 通配是否同时接收 IPv4 必须区分，否则 B 会误选目标。`ss` 对双栈与仅 IPv6 的显示差异见 [实机 8]。
4. Windows 监听表用 `iphlpapi` 的 `GetExtendedTcpTable` / `GetExtendedUdpTable`，随扫描读取。`golang.org/x/sys` v0.31 没有封装，需自行声明。WSL 的端口不会出现在表中（事实 22）。目前只有一个 WSL 版本的证据，所以 svchost、System 等系统进程的占用仍显示“未知”，不改成冲突。
5. 防火墙状态用固定的 PowerShell 脚本读取 `ActiveStore` 中 WSL 的 VMSetting、Profile 与 Rule，输出 JSON。启动 PowerShell 开销大，不随 2 秒扫描执行：仅在有人查看页面时读取，单飞，结果缓存 60 秒。
6. 规则必须同时取 `VMCreatorId` 为 WSL 和 `Any` 的（事实 25）。相关的 Windows 防火墙规则已合并在这份列表里：实测机器上，全部 7 条已启用且只含五元组条件的 Windows 规则都在其中，因此不再单独读取 Windows 规则库。

### 判定

每个端口给出一个结论和全部原因，按下表自上而下取第一个作为结论。

| 结论 | 条件 | 给出的解决办法 |
| --- | --- | --- |
| 不可达：保留端口 | 命中事实 9 | 让服务换用其他端口。改号映射绕不开保留端口，不作为建议 |
| 不可达：只监听回环 | 仅有 `127.0.0.0/8` 或 `::1` | 让服务监听 `0.0.0.0`；不提供自动改法 |
| 不可达：仅 WSL 内部地址 | 见采集第 2 条 | 同上 |
| 冲突 | 同协议同端口在 Windows 也有监听 | 显示占用的 PID；提示检查 `ignoredPorts`，改用其他端口 |
| 被防火墙阻止 | 没有适用的放行规则，且默认入站为 Block | `wslpp port allow …`，以及等价的 `New-NetFirewallHyperVRule` |
| 部分来源可达 | 放行规则限制了来源、本机地址或配置文件，或有阻止规则只针对部分来源 | 显示限制内容 |
| 防火墙已放行 | 规则或默认动作允许 | 提示“未从局域网实测”；只由 `Any` 规则放行时，另外说明这类规则在一台机器（Windows 11 26100、WSL 2.4.11）上确认会放行 WSL 端口 |
| 未知 | 读取失败、无权限、规则列表为空或规则无法解释 | 给出需在管理员 PowerShell 中运行的检查命令 |

- 规则按 `RulePriority` 从小到大、同级阻止优先判断；未设置时按文档默认值，阻止为 1、放行为 2，因此阻止优先。文档没有说明 0 的含义。真机上 159 条未指定优先级的放行规则都显示 0，据此**推断** 0 表示未设置；如果它其实表示最先判断，按现在的做法只会把端口判得更严。只要有一条可能改变结论的规则无法解释，结论就是“未知”，不能当作“已放行”。
- 完全忽略内置的受限接口规则：名称以 `MPSSVC_CONSTRAINED_INTERFACE_RULE_` 开头且 `PolicyStoreSourceType` 为 `Hardcoded` 的两条规则（一条放行 `LocalSubnet`，一条阻止其余来源）。它们只对受限接口生效，但属性里看不出这个条件；真机实测同子网设备连不上（Windows 11 26100、WSL 2.4.11）。只是名称相似但来源不是 `Hardcoded` 的规则仍照常计入。
- 来源全部是回环地址的规则（如内置的 `MPSSVC_LOOPBACK_RULE_IN`）与其他设备无关，不论是否内置都忽略。来源里混有其他地址时，只去掉回环部分。
- 名称以 `MPSSVC_DEFAULT_RULE_INBOUND_` 开头且来源为 `Hardcoded` 的规则（每个配置文件一条，优先级 65335）就是默认动作，按默认动作处理。它与读到的默认设置矛盾、又没有更靠前的规则决定结论时，结论为“未知”。
- 其他来源为 `Hardcoded` 的规则看不出适用范围，不据此判为“已放行”，按“未知”处理。
- 不显示“局域网可达”：wslpp 在本机发起的测试不经过外部入站路径，无法证明这一点；路由器和第三方防火墙也不在检查范围内。
- 固定提示：`hostAddressLoopback` 未开启时，在本机用局域网 IP 测试会失败，不代表其他设备不可达。
- **Linux 绑定失败的端口不会出现在 `ss` 里**，所以无法直接列出“因 Windows 占用而没起来”的服务。对配置过映射但没有监听的端口，若 Windows 正占用它，则把占用者写进原因。
- `.wslconfig` 只作线索：可读取 `ignoredPorts`、`hostAddressLoopback`、`firewall` 来补充说明，但它可能在 `wsl --shutdown` 之前尚未生效，不能单独决定结论。
- 企业策略可能忽略本机规则（`AllowLocalFirewallRules = False` [文档][hv]），此时不建议添加规则，提示联系管理员。
- 网页只展示后端由“协议枚举 + 整数端口 + 已校验网段”拼出的命令，不拼接进程名、发行版名等外部文本。

界面见功能 F。`doctor` 输出同样的结论。

## 功能 B：改号与来源限制

### 行为

`"666:22"`：wslpp 在 Windows 监听 666，转到 `127.0.0.1:22`。仅当 WSL 的 22 正以 IPv4 可用的方式监听时才打开 666。

- **只处理显式映射**，等同于 `onlyPredefined` 恒为真；自动发现的端口只进入诊断。`ignore` 照旧优先。
- 666 由 Windows 程序监听，走 Windows 防火墙；22 无需加 Hyper-V 规则（事实 4）。两者组合正好是“只开放受限制的 666”。
- `listenAddress`、`maxConnections`、UDP 开关含义不变。`allowlist` 仍以 Windows 端口为键，前提是事实 8。

### 会不会形成循环

不会，且不依赖事实 7 成立：

1. 自动发现的端口不再代理，即使 666 被误扫成 WSL 端口，也没有规则会转发它。
2. 规划时拒绝目标端口等于任一同协议映射监听端口的规则（如 `666:22` 加 `22:80`）。`22:22` 这样的同号映射从不打开，所以不计入：`22:22` 加 `666:22` 时，666 照常转发。此外也拒绝指向管理端口的 TCP 规则。
3. 事实 7 若不成立，影响的是诊断会列出 wslpp 自己的端口，需按 PID 排除；代理仍安全。

### 同号端口为何不能代理

Linux 已占用 22，Windows 再绑定 22 会失败（事实 6）。若把 22 列入 `ignoredPorts`，Windows 可能绑定成功，但此时 `127.0.0.1:22` 指向哪一边没有保证，可能连回 wslpp 自己。同号端口本来就能直接访问，限制来源应使用功能 C。`ignoredPorts` 中的端口也因此不作为映射目标。[实机 4]

### 目标变成回环后的新风险

| 风险 | 处理 |
| --- | --- |
| WSL 的服务退出后，Windows 程序占用同一端口，wslpp 会把局域网流量送进**只对本机开放的 Windows 程序** | 每次扫描及每次拨号前查 Windows 监听表，目标被 Windows 占用则停止并显示原因；mirrored 不使用 15 秒 stale 宽限，扫描失败即停止新连接。检查与拨号间仍有极短竞态，写入文档 |
| 服务看到的来源变成 `127.0.0.1`，会绕过“信任本机”的规则（如数据库免密） | README 与映射表单提示；用 allowlist 限制 |
| 可以触及只监听 `127.0.0.1` 的 WSL 服务，而 NAT 下不能 | 不代理（已决定），标为“只监听回环”，保持旧配置的开放范围 |
| 22 已在 Hyper-V 防火墙放行时，可绕过 666 的 allowlist 直连 22 | 诊断发现两者并存时警告 |
| wslpp 占住 666，WSL 程序无法再绑定 666 | 目标停止监听即释放 666；在映射说明中写明 |

占用检查的前提已成立：WSL 的端口不出现在 Windows 监听表中（事实 22）。

实现细节（第 4 期）：

- 目标端口只要有任何 Windows 进程占用就算冲突，包括系统进程。
- 除了监听 `0.0.0.0` 的服务，若同一端口另有程序监听 `127.0.0.1`，连接会进入后者，因此也不打开。
- 读不到 WSL 端口列表或 Windows 监听表时，映射保持关闭。
- 扫描失败时立即拒绝新连接，已建立的连接最多保留 15 秒；扫描恢复后继续，否则全部停止。
- 从 `.wslconfig` 读取 `ignoredPorts`；读不到时不据此拒绝，由上面的占用检查把关。

### 其他限制

- **`::1`**：拨号固定用 `127.0.0.1`。只监听 IPv6 的 WSL 服务标为不支持。
- **`hostAddressLoopback`**：B 不依赖它。只绑定某个局域网 IP 的服务需要它才能从本机连到，首版不代理。
- **释放延迟**：WSL 释放端口可能滞后数十秒（事实 23）。绑定失败时必须保留现有的退避重试，不能一次失败就放弃；状态显示“端口尚被占用”。
- **保留端口**：目标为保留端口的映射不会通（事实 9），规划时拒绝并说明。
- **UDP**：所有者决定要做，排在 TCP 之后（第 5 期）。现有每客户端会话模型可直接复用；UDP 端口占用检查与 TCP 分开。**单个报文超过 1472 字节会丢失**（事实 24），且发送方得不到错误，因此映射表单、`port` 命令的输出和 README 都要写明，不能只写在文档里。客户端发来的超长报文由 wslpp 丢弃、计数，每条监听记一次日志；WSL 发回的超长报文若在到达 wslpp 前丢失，则无法计数。实机只测了往返，没有查明是哪个方向丢失。目标占用检查的结果最多沿用 500 毫秒，不逐个报文检查。
- **端口保留**：参考 [issue 12228](https://github.com/microsoft/WSL/issues/12228)，WSL 可能占用一段临时端口，映射端口建议避开高位端口。

### 与 IPv6 监听工作的交界

分工以 ADR 002（`adr-002-ipv6-listen.md`）为准（本文写作时仍是 `HobaiRiku/ipv6-listen` 上未提交的草稿，合并后须复核）。

- 对方负责 Windows 监听侧：`listenAddress` 列表、每个地址一条独立路由、`partial` 状态、两族 allowlist 规则、UDP 回包源地址。
- 本设计只新增 mirrored 的**目标侧**：目标恒为 `127.0.0.1`，与客户端用 IPv4 还是 IPv6 无关。监听、退避、allowlist 全部复用，不另写。
- 循环检查只比较协议和端口，忽略监听地址，因此同时覆盖两族。

## 功能 C：放行单个端口

### 已查明

- `New-NetFirewallHyperVRule` 支持 `-RemoteAddresses`，可填 IPv4/IPv6 的单个地址、子网、范围；另有 `-Protocol`、`-LocalPorts`、`-Profiles`、`-Name`。没有 `-Group` 或 `-Description`。[文档][new]
- `Set-NetFirewallHyperVRule` 能改来源、端口和协议，但没有 `-Enabled`、`-Action`、`-Direction`、`-Profiles`。[文档：Set][setr]
- 创建规则需管理员 PowerShell [文档][net]。读取可能失败（事实 21）。
- 最低版本：Hyper-V 防火墙为 Windows 11 22H2；WSL 2.0.9+ 默认开启 [文档][net]。规则按配置文件生效需 22621.2352+ [文档：Firewall CSP][csp]。实现按 `Get-Command` 检测能力，不只比较版本号。
- 默认 Block 规则优先于 Allow（`RulePriority` 分别为 1、2）。[文档][new]

### 行为

- 入口是功能 F 的 `wslpp port allow/revoke`。`--from` 必填，可重复；对所有来源开放必须写 `--from any`，并提示这包含 IPv6 与公用网络。
- 网页生成命令时优先用该端口已有的 allowlist，否则填当前专用网段。命令带上可直接运行的程序路径；路径是固定文本，不使用实际路径，因为后者可能含有对 PowerShell 有意义的字符。
- 任何 `/0` 网段都拒绝，必须明确写 `any`。
- 执行前打印完整规则，再触发 UAC。已有自己的规则时用 `Set-NetFirewallHyperVRule` 修改来源 [文档：Set][setr]，不先删后建，避免中途失败时丢失规则。如果这条规则已被改成停用、阻止或限定配置文件，`Set-` 改不回来，此时拒绝并提示先 `revoke`。
- 只创建单端口规则，不提供修改 `DefaultInboundAction` 的选项。
- 对映射的目标端口执行时，警告这会绕过映射端口的 allowlist。

mirrored 下 wslpp 不在同号端口的数据路径上，**已有的 `allowlist["8080"]` 对直连的 8080 不起作用**。诊断必须对此显示警告，并给出等价的 `--from` 命令。

### 提权边界

写防火墙只有一个入口：用户自己在终端运行 `wslpp port …`，经现有 `Elevate` 弹出 UAC。E、F 遵守同样的边界。

- 网页和 API 不新增任何写防火墙或触发提权的接口，只返回只读状态和命令文本。否则任意本机程序都能借无登录 API 弹出 UAC，或把规则混进用户信任的操作。
- 不加提权助手、服务或计划任务。也不注册 `wslpp://` 之类的链接协议，网站和本机程序都能触发它。
- **提权进程只信任命令行参数，不读 `config.json`、不访问 API**：这两者都能被低权限程序改写。未提权的前端先判断该用哪种机制，再把协议、端口、来源作为明确参数交给隐藏的提权子命令，提权后再次显示将要执行的内容。
- 参数在提权后重新解析：协议为枚举，端口为 1–65535，地址经 `net/netip` 解析后重新格式化。数据经标准输入以 JSON 传给固定脚本，不拼进脚本文本。固定脚本自己再检查一次名称格式和归属。
- 用系统目录 API 得到 `powershell.exe` 的绝对路径，加 `-NoProfile -NonInteractive`，并把 `PSModulePath` 固定为系统模块目录，避免用户环境变量让提权进程加载别处的模块。`COR_PROFILER` 一类变量能让 .NET 进程加载任意 DLL，所以只向 PowerShell 传递白名单内的环境变量。
- 确认放在提权后的窗口里：普通程序改不了那里显示的内容。未提权的窗口只先打印将要执行的规则。
- 首选从 `%ProgramData%\wslpp\bin` 运行，该目录对普通用户只读 [代码]。从下载目录运行与现有 `install` 风险相同。

### 归属与清理

规则名固定为 `wslpp-tcp-8080`，显示名 `wslpp: WSL TCP 8080`。归属条件为：名称完全匹配 `^wslpp-(tcp|udp)-\d{1,5}$`、`VMCreatorId` 为 WSL、方向入站。用户自建规则不会被触碰。

- `-Name` 不支持通配符 [文档]，所以先枚举 `PersistentStore`，按上述条件过滤，再逐条按 `-Name` 删除。**`Remove-NetFirewallHyperVRule` 不带参数会删除全部规则** [文档：Remove][rm]，代码须在名单为空时直接返回。
- `uninstall` 在注销任务或服务后、删除部署记录前清理；防火墙读不到或规则删不掉时，提示错误并继续完成卸载，否则防火墙一直读不到就永远卸不掉；提示中给出剩余规则名（读到时）、列出规则和按名称删除的命令。系统没有该命令时跳过。
- 清理不放进 `removeInstalled`：它也用于安装失败回滚，会误删用户之前放行的规则。
- 没有部署记录时（只在前台运行过），`uninstall` 也做这一步清理；`wslpp port clean` 可单独清理。

## 功能 D：模式检查

### 读取

| 项目 | 来源 |
| --- | --- |
| 实际模式 | 目标发行版运行时用现有探测的 `wslinfo --networking-mode`。没有该命令时现有代码按 NAT 处理，界面须标为“推断” |
| 配置的模式 | 所属用户的 `.wslconfig`；没有该项则显示“未设置，使用默认值” |
| WSL 启动时间 | 探测中增加读取 `/proc/uptime`，由当前时间倒推 |
| Windows 版本 | `RtlGetVersion`；低于 22621 不满足 mirrored [文档][cfgfile] |
| WSL 版本 | `wsl --version`，输出会本地化，只取第一行的版本号；命令不支持时提示 `wsl --update` |

微软文档没有写 mirrored 的最低 WSL 版本，只写明 2.0.9 起默认启用 Hyper-V 防火墙。本设计以 2.0.9 为自动切换的下限。

发行版未运行时**不为检查而启动它**，显示“WSL 未运行；下次启动将使用配置的模式”。

### 不一致时的说明

自上而下取第一个匹配项。除第一行外都是推断，用“可能”表述，并附上建议。

| 情况 | 说明 |
| --- | --- |
| `.wslconfig` 修改时间晚于 WSL 启动时间 | 改动尚未生效，需重启 WSL |
| 配置重复、位置不对或值无法识别 | 指出行号；未知值按 NAT 处理 |
| Windows 或 WSL 版本不足 | 显示当前版本与要求 |
| 注册表 `DisabledComponents` 为 `0xFF` | IPv6 被停用，可能导致 mirrored 回退 |
| 实际为 `none` | 网络初始化可能失败，建议从终端启动 WSL 查看提示 |
| 其他 | 可能是企业策略或系统不支持；给出在终端查看 WSL 提示的命令 |

睡眠会使启动时间有偏差，两者相差不足 1 分钟时不下“尚未生效”的结论。[实机 12] 例外：切换记录表明文件的当前内容是 wslpp 写入的（哈希一致，且记录为“已改、未重启”或“已还原”），此时只要修改晚于 WSL 启动就提示需要重启。

### 界面与命令

概览的“网络”卡片显示实际模式、配置的模式和不一致原因；命令为 `wslpp network status`，内容也并入 `doctor`。

### `.wslconfig` 归属

- 后台任务以 WSL 所属账户运行，因此该账户的主目录就是正确位置 [代码]。Go 的 `os.UserHomeDir` 只读环境变量 `USERPROFILE` [代码：Go]，不够可靠，改用进程令牌的 `GetUserProfileDirectory`。
- 后台任务能取得正确目录并读到文件 [实机 6]。主目录在断开的网络位置时读不到（事实 20），显示“无法读取”，不能当作“未设置”。
- 后台只读此文件，写入只在 E 的 CLI 中进行。

## 功能 E：模式切换

```powershell
wslpp network set mirrored
wslpp network set nat
wslpp network set mirrored --no-restart
wslpp network restore
```

### 流程

1. **检查身份**：不提权运行。已安装后台任务时，当前账户的 SID 必须等于部署记录的 `OwnerSID`，否则拒绝，避免改到管理员或其他用户的 `.wslconfig`。
2. **检查条件**：按功能 D 检查版本。不满足或读不到版本时拒绝切到 mirrored。
3. **列出影响**，不做任何修改：
   - 将改动的那一行；
   - `wsl --list --running` 中的所有发行版，标出 `docker-desktop`，说明其中的服务、终端、容器和编辑器远程会话都会中断，未保存的工作会丢失；
   - 切到 mirrored：不再转发的端口、需要另外放行的端口，以及不再起作用的 allowlist；
   - **切到 NAT：未设 `onlyPredefined` 时，WSL 中监听通配地址的端口会按默认规则自动向局域网开放**，逐个列出其中原先未放行的端口。
4. **确认**：输入目标模式名才继续。非交互环境须加 `--yes`，否则拒绝。确认内容包含“失败时自动还原并再次重启”。
5. **备份并写入**，规则见下。使用 `--no-restart` 时到此为止，提示自行运行 `wsl --shutdown`；之后由功能 D 显示是否生效。如果 WSL 实际已在用目标模式，只改文件，不重启。
6. **重启**：再次读取运行列表，若多出发行版则重新确认，拒绝时还原文件且不重启（用了 `--yes` 时只列出，不再确认）；然后执行 `wsl --shutdown`。
7. **确认生效**：启动目标发行版并执行 `wslinfo --networking-mode`，同时原样显示 WSL 输出的警告。只启动目标发行版，其他的列出名称由用户自行启动；Docker Desktop 可能需要手动重启。
   最长等 **3 分钟**，不用原定的 60 秒：真机上见过发行版已在运行、首次进入仍要约 27 秒的情况（原因未证实），加上虚拟机冷启动，60 秒容易误判，而误判的代价是再中断一次。等待期间只用一条命令，不中途结束重来，每 30 秒提示一次；立即报错的命令最多试 3 次。满 3 分钟后先询问继续等待还是还原，用了 `--yes` 时直接还原。
8. **失败回退**：实际模式不符、无法启动或超时，则还原配置、再次 `wsl --shutdown` 并确认原模式。若还原后仍失败，停止操作，打印 `.wslconfig` 当前的状态、备份路径和手动命令。`wsl --shutdown` 本身失败时，还原文件后先查实际模式，仍是原模式就不再重启。

**中途被打断**：改文件之前先把记录写入磁盘，状态为 `changing`；正常结束后才改为其他状态。重启之前按 Ctrl+C 会还原文件；重启之后按 Ctrl+C 则停下并打印状态，不再重启。窗口关闭或断电后，`network status`、`doctor` 和网页会提示有未完成的切换；此时可以用 `restore` 退回，或再次执行同一个 `set` 完成它，换成另一个模式则会被拒绝。

模式生效但 VPN 或局域网不正常属于用户判断，用 `wslpp network restore` 退回，流程与切换相同，同样需要确认（输入 `restore`）。与切换不同的是，还原后若确认不了模式，不会再切回去：那正是用户要离开的状态。

后台 wslpp 无需停止：WSL 停止后它会释放端口，重新扫描后按新模式工作。它不会主动启动 WSL，但扫描与停止之间存在已记录的竞态，重启后仍以第 7 步的实际结果为准。

### 修改文件的规则

- 按字节处理，只替换 `networkingMode` 的值。键名大小写、空格、行尾注释、其他行、BOM 和各行的换行符都保持原样。
- 支持 UTF-8（有无 BOM）和带 BOM 的 UTF-16。其他编码没有 BOM，但要改的部分都是 ASCII，其余字节不解码、不改动。
- 没有该键时加在 `[wsl2]` 之后；没有该段时加在文件末尾，沿用文件的主要换行符；没有文件时新建。
- **键重复、同时出现在 `[wsl2]` 和 `[experimental]`、使用续行，或无法确定编码时，不自动修改**，显示行号和手动改法。只在 `[experimental]` 出现一次时就地修改。
- 切回 NAT 时写 `nat`，不删除该行；策略或默认值可能不是 NAT。`ignoredPorts` 等只在 mirrored 有效的设置保留不动。
- 写入前再次比较内容，若已被 WSL Settings 或编辑器改动则放弃。用 `ReplaceFileW` 替换，文档说它会保留原文件的 DACL [文档][replace]，但真机上替换后多出一条“管理员组完全控制”的显式条目（[实机 17]，原因未知），因此替换后把安全描述符（所有者、组、DACL，含继承标记和保护标记）写回成替换前的样子并核对；写不回时提示用户，不当作切换失败；现有 `atomicfile` 会换成新文件的 ACL，不适用。调用时传入旧文件的备用名：不传的话，替换中途失败可能使原文件消失 [文档][replace]。文件是符号链接时修改其目标。

### 备份与还原

- 备份放在同目录，名为 `.wslconfig.wslpp-<时间>.bak`，保留最近 3 份。`%USERPROFILE%\.wslpp\network-switch.json` 记录原先是否有文件、改动前后的哈希、原来的值和实际模式。
- 还原时，若文件仍是 wslpp 写入的内容，则逐字节还原；原先没有文件则删除。
- 若之后又被改过，则只把 `networkingMode` 改回原值（原先没有就删除该行），不覆盖后来的修改；改之前另存一份备份。
- 文件不见了（例如替换时断电），则用备份重建。备份的哈希对不上时不使用。

### 安全

`wsl --shutdown` 和改 `.wslconfig` 都不需要管理员权限，但会中断用户全部工作，因此同样不提供 API。网页显示影响说明和可复制的命令。

## 功能 F：统一的端口管理

### 概念

两种模式只用三个概念，端口号一律指**其他设备连接的端口**（与 `allowlist` 的键一致）：

| 概念 | NAT | mirrored 直连端口 | mirrored 改号映射 |
| --- | --- | --- | --- |
| 谁在处理 | wslpp 转发 | WSL 直接接收 | wslpp 转发 |
| 放行 | 转发且 allowlist 允许 | Hyper-V 规则 | 映射且 allowlist 允许 |
| 限制来源 | `allowlist` | 规则的 `-RemoteAddresses` | `allowlist` |
| 撤销 | `allowlist` 设为空列表，仅本机可用 | 删除 wslpp 的规则，本机仍可用 | 同 NAT |
| 需要 UAC | 否 | 是 | 否 |
| 未设置时 | **所有来源可访问** | **不可访问** | 所有来源可访问 |

最后一行的差异来自现有 NAT 行为和系统默认，本设计不改变，只在界面标明并在切换时提醒。

### 命令

```powershell
wslpp port list
wslpp port allow 8080 --protocol tcp --from 192.168.1.0/24
wslpp port revoke 8080 --protocol tcp
wslpp port clean
```

- `allow` 先判断机制并显示将做的事。NAT 或映射端口经现有配置接口修改 `allowlist`，保留 revision 冲突检查；`ignore` 或 `onlyPredefined` 使端口未转发时，一并列出要改的字段并确认。`udpEnabled` 关闭时拒绝执行并说明：打开它会同时转发其他 UDP 端口，须由用户自己决定。`--from any` 对应删除该端口的 allowlist 条目。
- 直连端口走功能 C。模式未知或 WSL 未运行时拒绝执行，不猜测机制。保留端口拒绝放行，因为规则不会起作用。
- `revoke` 只撤销 wslpp 自己的设置。若仍被用户自建规则、合并的 Windows 防火墙规则或默认放行允许，明确显示“仍可访问”及规则名，不代为删除。
- 地址规则两种机制一致：只写 IPv4 不会允许 IPv6；`any` 包含两族。IPv4-mapped 地址先转为 IPv4，拒绝 zone。
- mirrored 下的 UDP 映射，`port list` 和 `port allow` 会提示 1472 字节的限制。`udpEnabled` 关闭时，UDP 映射不打开。
- `clean` 不需要后台运行，也不看网络模式；列出并删除 wslpp 创建的全部 Hyper-V 规则，不动配置，也不动 `install` 的程序规则。

### 界面

把概览的“发现的端口”与“端口转发”两张表合为“端口”页的一张：端口与协议、WSL 端口与监听地址、处理者、访问状态、允许的来源、原因与操作。

- NAT 和映射端口：可直接编辑来源、撤销，沿用配置接口。
- mirrored 直连端口：同样的按钮打开命令框，显示命令、影响和复制按钮，不执行。执行后刷新即可看到结果。
- 页面下方“wslpp 创建的规则”列出 `install` 的程序规则与各条 Hyper-V 规则，标出对应端口已不在监听的规则。NAT 下 Hyper-V 规则显示为“当前模式不使用”。
- 程序规则缺失时提示，因为它同时影响 NAT 转发和映射；前台运行没有这条规则属正常情况，提示可能被 Windows 防火墙拦截。
- 防火墙信息显示检查时间和刷新按钮。

- NAT 下 `port revoke` 改的是 allowlist，因此遗留的 Hyper-V 规则给出的命令是 `port clean`。

## 配置影响

wslpp 的 `config.json` 不新增字段，`schemaVersion` 不变。

| 字段 | mirrored 下的含义 |
| --- | --- |
| `predefined` | 改号映射生效；同号条目显示“可直接访问，无需代理” |
| `onlyPredefined` | 无影响，始终只代理映射 |
| `ignore` | 对应 WSL 端口不代理，诊断仍列出 |
| `allowlist` | 只对 wslpp 监听的端口有效，其他条目显示警告 |

循环等检查只在 mirrored 规划时进行，不放进 `Config.Validate`，以免 NAT 下合法的配置（如 `666:22` 加 `22:80`）被拒绝。

`.wslconfig` 只由 `wslpp network set/restore` 修改，且只改 `networkingMode`。

升级影响：mirrored 用户若保留了旧映射，升级后这些端口会自动打开（已决定），须写入发布说明。

## 涉及文件

| 文件 | 改动 |
| --- | --- |
| `lib/service/scanner.go`、`service.go` | mirrored 采集、保留监听地址 |
| 新增 `lib/service/listeners_windows.go` 与非 Windows 版本 | Windows TCP/UDP 监听表 |
| 新增 `internal/reachability/` | 纯函数判定，不依赖 Windows |
| 新增 `internal/hvfirewall/` | 规则模型、参数校验、归属判断；PowerShell 执行部分按平台拆分 |
| `internal/controller/controller.go` | mirrored 规划、循环检查、占用检查、状态输出 |
| `lib/proxy/proxy.go`、`udp.go` | 拨号前检查的可选回调 |
| `internal/api/api.go` | 只读的模式与诊断字段、可复制的切换命令；读取防火墙的 GET |
| 新增 `internal/wslconfig/` | `.wslconfig` 解析、按字节修改、切换记录；不依赖 Windows |
| 新增 `internal/netswitch/` | 切换与还原流程、备份、文件替换（按平台拆分）；所有外部操作以函数注入 |
| 新增 `internal/netmode/` | 版本检查、不一致原因、未完成的切换 |
| `cmd/root.go` | `network`、`port` 命令，`doctor` 输出；`Elevate` 改为传入明确参数 |
| `internal/windowsservice/windows.go`、`uninstall.go` | 卸载清理 |
| `ui/src/App.vue`、`api.ts`、`i18n.ts`、`ConfigEditor.vue` | 模式卡片、合并后的端口页、命令复制、警告，三种语言 |
| `README.md` | 与 `HobaiRiku/readme-mirrored` 分支的 mirrored 说明合并后更新 |

## 测试方案

- 跨平台单元测试：`ss` 样例（通配、双栈、仅 IPv6、回环、具体地址）；判定表逐行；规则合并与优先级；同号、链式、管理端口的拒绝；旧 NAT 用例保持不变。
- Controller：mirrored 只规划映射；目标消失、扫描失败、目标被 Windows 占用时停止；NAT 与 mirrored 互切时释放旧端口。
- 代理：拨号前检查失败时不连接目标；allowlist 沿用现有用例。
- 防火墙：参数校验的恶意输入；归属过滤不匹配相似名称；空名单不调用删除；API 路由表中没有写操作。
- `.wslconfig`：按字节对比的样例集，含 CRLF/LF 混用、BOM、UTF-16、非 UTF-8 注释、行尾注释、无末尾换行、重复键、旧位置；修改后再还原必须逐字节相同；加入模糊测试，断言除目标值外的字节不变。
- 切换流程：注入每一步失败，验证还原、再次重启和最终提示；未确认、非交互、账户不符、文件中途被改时不写文件也不执行 `wsl --shutdown`。
- 模式说明：不一致原因表逐行；发行版未运行时不启动它。
- 统一操作：同一 `allow`/`revoke` 在三种机制下的结果；模式未知时拒绝。
- Windows CI 能否执行 Hyper-V 规则命令未确认，且没有 mirrored 环境，因此只测脚本生成和解析；真实行为按验证清单执行并记录。

## 分期与工作量

工作量为相对大小，按建议顺序排列。

| 期 | 内容 | 工作量 | 理由 |
| --- | --- | --- | --- |
| 0 | 实机清单第 1–6 项 | 小 | 已完成，局域网部分除外 |
| 1（已完成） | D 模式检查；A 的端口列表、监听地址、保留端口、冲突 | 中 | 只读，风险最低，是其余各项的基础 |
| 2（已完成） | C + F：防火墙判定、`port` 命令、合并端口页、卸载清理 | 大 | 解决最常见的“局域网连不上”；两者一起做，避免命令改名 |
| 3（已完成） | E 模式切换 | 中 | 需要 D 确认结果、F 列出放行影响 |
| 4（已实现，待真机验证） | B：TCP | 中偏大 | 前提已成立；发布前补测局域网来源 IP。绑定失败须保留重试 |
| 5（已实现，待真机验证） | B：UDP | 小 | 所有者已决定要做；依赖第 4 期。界面、命令和 README 写明 1472 字节的限制 |

全部排在 NAT IPv6 监听合并之后。第 1 期开始前先按合并结果复核 `Plan`、`partial` 状态和 allowlist 语义；第 2 期会重排 IPv6 工作也改动的界面，不宜并行。

## 已决定

按安全要求确定：网页对 mirrored 直连端口和模式切换只给命令，不能一键执行。

所有者决定（2026-12-27）：

- UDP 改号要做，排在 TCP 改号之后，并写明 1472 字节的限制。
- 升级后，mirrored 用户已有的改号映射**自动生效**：映射是用户明确写下的，在 NAT 下也已开放。发布说明和 README 中提示。
- **不允许**映射到只监听 `127.0.0.1` 的 WSL 服务，避免扩大旧配置的开放范围。

后两条在代码中集中写在 `internal/controller/mirrored.go` 的 `ownerChoice`。

## 最大的不确定点

1. **`Any` 规则是否真的放行 WSL。** 已在一台机器（Windows 11 26100、WSL 2.4.11）上确认：普通 Windows 防火墙规则合并出的 `VMCreatorId=Any` 规则会放行 mirrored 下的 WSL 端口（验收清单第 16 项第 10 步）。是否在其他 Windows/WSL 版本上同样成立仍未知，文案据此只说“防火墙规则已放行”。
2. **`wslpp port allow` 创建的规则能否让其他设备连上**，以及修改、撤销、清理在真机上的表现（清单第 7、16 项）。
3. **普通桌面窗口能否读取防火墙。** 读不到时显示“未知”。

[net]: https://learn.microsoft.com/en-us/windows/wsl/networking#mirrored-mode-networking
[cfg]: https://learn.microsoft.com/en-us/windows/wsl/wsl-config#experimental-settings
[ts]: https://learn.microsoft.com/en-us/windows/wsl/troubleshooting#issues-with-steering-the-inbound-traffic-received-by-the-windows-host-to-the-wsl-virtual-machine
[hv]: https://learn.microsoft.com/en-us/windows/security/operating-system-security/network-security/windows-firewall/hyper-v-firewall
[vms]: https://learn.microsoft.com/en-us/powershell/module/netsecurity/set-netfirewallhypervvmsetting
[cfgfile]: https://learn.microsoft.com/en-us/windows/wsl/wsl-config#wslconfig
[basic]: https://learn.microsoft.com/en-us/windows/wsl/basic-commands#shutdown
[intune]: https://learn.microsoft.com/en-us/windows/wsl/intune
[replace]: https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-replacefilew
[setr]: https://learn.microsoft.com/en-us/powershell/module/netsecurity/set-netfirewallhypervrule
[new]: https://learn.microsoft.com/en-us/powershell/module/netsecurity/new-netfirewallhypervrule
[rm]: https://learn.microsoft.com/en-us/powershell/module/netsecurity/remove-netfirewallhypervrule
[csp]: https://learn.microsoft.com/en-us/windows/client-management/mdm/firewall-csp
[excl]: https://learn.microsoft.com/en-us/windows/win32/winsock/using-so-reuseaddr-and-so-exclusiveaddruse
