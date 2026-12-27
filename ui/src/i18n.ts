import { computed, ref } from 'vue'
import { dateEnUS, dateJaJP, dateZhCN, enUS, jaJP, zhCN } from 'naive-ui'

export type Locale = 'zh-CN' | 'en' | 'ja'
// 'system' follows the browser/OS language and is the default.
export type LocaleSetting = Locale | 'system'

const zh = {
  app: {
    subtitle: 'WSL 端口代理',
    nav: '主导航',
    tabs: { overview: '概览', ports: '端口', config: '配置', logs: '诊断' },
    connected: '服务已连接',
    disconnected: '未连接',
    refresh: '刷新',
    language: '语言',
    system: '跟随系统',
    scan: '扫描 {time}',
    lastScan: '上次扫描 {time}',
    scanError: '扫描异常',
    scanStopped: '扫描停止',
    entryTimeoutHint: 'WSL 正在运行，但没有响应 wslpp。WSL 可能卡住了，其他窗口也可能受影响。可以尝试：先保存 WSL 中的工作，运行 wsl --shutdown，再重新启动 WSL。恢复之前，wslpp 会减少重试；WSL 重新启动后会很快再次检查。',
    unreachable: '暂时无法连接服务',
    configNotApplied: '配置未应用',
    mirroredTitle: '已识别 mirrored 网络',
    mirroredBody: 'mirrored 模式下，wslpp 只转发改号的端口映射，其他端口由 WSL 直接接收。请在“端口”页查看各端口的状态。',
    requestFailed: '请求失败 ({status})',
    connectFailed: '服务连接失败'
  },
  state: { running: '运行中', stopped: '已停止', unknown: '未知', active: '已监听', blocked: '端口受阻', stale: '等待确认', error: '异常', unsupported: '暂不代理' },
  decision: {
    forwarded: '已转发',
    partial: '部分转发：有监听地址未打开',
    blocked: '未转发：Windows 端口被占用，自动重试中',
    ignored: '已忽略（ignore）',
    'udp-disabled': '未转发：UDP 未开启（udpEnabled）',
    'not-predefined': '未转发：不在映射中（onlyPredefined）',
    conflict: '未转发：同号 Windows 端口已被映射占用',
    'not-listening': '已配置映射，但 WSL 中没有监听'
  },
  overview: {
    title: '转发概览',
    description: '查看 WSL 状态和 Windows 端口的实际运行情况。',
    distro: 'WSL 发行版',
    waiting: '等待发现',
    network: '网络',
    noTarget: '暂无目标地址',
    listening: '已监听端口',
    blockedCount: '{n} 个端口受阻'
  },
  network: {
    title: '网络模式检查',
    effective: '实际模式',
    configured: '配置的模式',
    started: 'WSL 启动时间',
    windows: 'Windows 版本',
    wsl: 'WSL 版本',
    loading: '正在检查…',
    unavailable: '无法读取网络模式：{error}',
    unknown: '未知',
    unreadable: '无法读取',
    notRunning: '未运行',
    inferred: '{mode}（推断）',
    inferredHint: 'WSL 中没有 wslinfo 命令，按 NAT 处理。',
    unset: '未设置，使用默认值',
    missing: '未设置，使用默认值（没有 .wslconfig）',
    ambiguous: '无法确定',
    status: {
      match: '实际模式与配置一致。',
      mismatch: '实际模式与配置不一致。',
      'not-running': 'WSL 未运行；下次启动将使用配置的模式。',
      'others-running': '此发行版未运行，但还有其他发行版在运行。执行 wsl --shutdown 之前，WSL 会保持当前模式。',
      unknown: '有信息无法读取，不能判断实际模式与配置是否一致。'
    },
    reason: {
      'restart-needed': '.wslconfig 在 WSL 启动后修改过，改动可能尚未生效。请先保存 WSL 中的工作，再执行 wsl --shutdown。',
      'config-issue': '可能是 .wslconfig 中的上述问题造成的。',
      'windows-version': '可能是 Windows 版本过低：mirrored 需要 Windows 11 22H2（内部版本 22621）或更高。',
      'wsl-version': '可能是 WSL 版本过低：建议使用 2.0.9 或更高版本，可执行 wsl --update 更新。',
      'ipv6-disabled': '注册表停用了 IPv6（DisabledComponents = 0xFF），可能使 WSL 无法启用 mirrored。',
      'network-failed': 'WSL 网络初始化可能失败。请从终端启动 WSL，查看提示。',
      other: '可能是企业策略或系统不支持。请从终端启动 WSL，查看提示。'
    },
    issue: {
      duplicate: '.wslconfig 第 {lines} 行：重复设置了 networkingMode，预计以第一个为准。',
      misplaced: '.wslconfig 第 {lines} 行：networkingMode 不在 [wsl2] 段内，可能不起作用。',
      'old-section': '.wslconfig 第 {lines} 行：networkingMode 位于旧的 [experimental] 段，建议移到 [wsl2]。',
      unrecognized: '.wslconfig 第 {lines} 行：无法识别这个模式，WSL 会按 NAT 处理。',
      continuation: '.wslconfig 第 {lines} 行：行尾的反斜杠把相邻两行连在一起，无法确定设置。'
    }
  },
  switch: {
    button: '切换到 {mode}…',
    title: '切换到 {mode} 模式',
    stops: '切换会重启 WSL：所有发行版中的服务、终端、容器和编辑器远程会话都会中断，未保存的工作会丢失。Docker Desktop 可能需要手动重启。',
    impact: {
      mirrored: '切换到 mirrored 后，wslpp 只转发改号的端口映射（访问限制对它们仍然生效），其他端口由 Hyper-V 防火墙决定谁能访问，原先开放的通常需要另外放行。',
      nat: '切换到 NAT 后，WSL 中监听所有地址的端口会由 wslpp 自动转发并向局域网开放，以后启动的服务也一样。如果只想开放 predefined 中的端口，请先在配置中开启 onlyPredefined。'
    },
    file: '命令只修改 .wslconfig 中的 networkingMode，并保留备份。确认前会列出正在运行的发行版和受影响的端口；如果没有切换成功，会自动还原并再次重启 WSL。',
    switch: '网页不能切换模式。请在普通（非管理员）PowerShell 中运行下面的命令；没有安装 wslpp 时，要先进入 wslpp.exe 所在的目录。',
    restore: '切换后如果 VPN 或网络不正常，用下面的命令退回：',
    noRestart: '加上 --no-restart 则只修改 .wslconfig，由你自行选择时间运行 wsl --shutdown。',
    unfinished: 'wslpp 的模式切换正在进行，或者中途被打断。如果没有在进行，请在普通 PowerShell 中运行下面的命令还原：'
  },
  mapping: {
    udpLimit: 'mirrored 下单个 UDP 报文超过 1472 字节会丢失，发送方收不到错误。',
    oversize: '已丢弃 {n} 个超过 1472 字节的报文。',
    hint: '改号映射由 wslpp 转发，访问限制（allowlist）对它生效。WSL 中的服务看到的来源都是 127.0.0.1，信任本机的服务（如免密码的数据库）会把其他设备也当作本机，请限制来源。检查与连接之间有极短的间隔，期间 Windows 程序若占用目标端口，连接可能进入该程序。',
    state: {
      forwarded: '已转发（改号映射）',
      partial: '部分转发：有监听地址未打开',
      blocked: '未转发：Windows 端口被占用，自动重试中',
      'not-listening': '未打开：WSL 中没有监听',
      'loopback-only': '未打开：服务只监听回环',
      'no-ipv4': '未打开：服务没有监听所有 IPv4 地址',
      conflict: '未打开：Windows 程序占用了目标端口',
      reserved: '不能映射：目标是保留端口',
      chained: '不能映射：会连回 wslpp',
      management: '不能映射：目标是管理端口',
      'ignored-port': '不能映射：在 ignoredPorts 中',
      ignored: '已忽略（ignore）',
      off: '未打开：mirrored 下的映射已关闭',
      'udp-disabled': '未打开：UDP 转发已关闭',
      'ports-unreadable': '未打开：无法读取 WSL 端口',
      'owners-unreadable': '未打开：无法读取 Windows 端口占用'
    },
    note: {
      blocked: 'Windows 端口可能被其他程序或 WSL 中的服务占用，也可能刚释放，wslpp 会继续重试。',
      'loopback-only': '服务只监听 127.0.0.1，为避免扩大开放范围而不转发。让它监听 0.0.0.0 即可。',
      'no-ipv4': '服务可能只监听 IPv6、单个地址或网络接口，也可能无法判断。让它监听 0.0.0.0 即可。',
      conflict: '继续转发会把其他设备连到这个 Windows 程序，因此已停止。',
      reserved: 'Windows 不会把这个端口的流量转给 WSL，换号映射也不行。请让服务换用其他端口。',
      chained: '目标端口同时是另一条映射的 Windows 端口。请让映射直接指向服务的端口。',
      'ignored-port': '.wslconfig 的 ignoredPorts 列出了目标端口，Windows 程序也可能使用它，无法保证连到 WSL。'
    }
  },
  mirrored: {
    empty: 'WSL 中暂无正在监听的端口。',
    portsUnreadable: '无法读取 WSL 端口列表：{error}',
    listenersUnreadable: '无法读取 Windows 端口占用情况，不能判断是否冲突：{error}',
    addressesUnreadable: '无法读取 Windows 网卡地址：{error}',
    owner: 'Windows 监听记录：{process}（PID {pid}），{addresses}',
    unknownProcess: '未知进程',
    loopbackTip: '在本机用局域网 IP 访问 WSL 需要在 .wslconfig 中开启 hostAddressLoopback；未开启时访问失败，不代表其他设备也不能访问。',
    scope: {
      wildcard: '所有地址',
      loopback: '仅本机回环',
      windows: 'Windows 网卡地址',
      internal: '仅 WSL 内部',
      interface: '绑定到单个网络接口',
      unknown: '范围未知'
    },
    family: {
      ipv4: 'IPv4',
      ipv6: '仅 IPv6',
      dual: 'IPv4 + IPv6',
      unknown: '是否含 IPv4 未知'
    },
    verdictText: {
      reserved: '不可达：保留端口',
      'loopback-only': '不可达：只监听回环',
      'internal-only': '不可达：仅 WSL 内部地址',
      conflict: '与 Windows 端口冲突',
      unknown: '未知',
      'firewall-blocked': '被防火墙阻止',
      'firewall-partial': '防火墙对部分来源放行',
      'firewall-allowed': '防火墙规则已放行'
    },
    reason: {
      reserved: '这个端口的入站流量由 Windows 保留，不会转给 WSL，添加防火墙规则也没有用。请让服务换用其他端口。',
      'loopback-only': '服务只监听回环地址。让它监听 0.0.0.0，其他设备才可能访问。',
      'internal-only': '服务只监听 WSL 内部的地址。让它监听 0.0.0.0，其他设备才可能访问。',
      conflict: 'Windows 程序也占用了这个端口。请改用其他端口，或检查 .wslconfig 中的 ignoredPorts。',
      'owner-unknown': 'Windows 一侧也有这个端口的记录，但无法分清是 WSL 自己还是其他程序。',
      'listeners-unreadable': 'Windows 端口占用情况无法完整读取，不能排除冲突。',
      'addresses-unreadable': '无法判断监听地址是否属于 Windows 网卡。',
      'interface-bound': '服务只绑定到 WSL 的一个网络接口，无法判断其他设备能否访问。',
      'limited-address': '服务只在所列的 Windows 网卡地址上监听。',
      'ipv6-only': '服务只接收 IPv6 连接。',
      'same-number': '这个端口在 Windows 上号码相同，可以直接访问，不需要映射；是否放行由防火墙决定。',
      'direct-open': '防火墙也允许其他设备直接连到 WSL 端口 {port}，可以绕过这里的访问限制。如不需要，请撤销对该 WSL 端口的放行。',
      'direct-unknown': '无法确认防火墙是否也允许其他设备直接连到 WSL 端口 {port}。如果允许，就能绕过这里的访问限制。'
    }
  },
  ports: {
    title: '端口',
    description: 'WSL 中的端口，以及其他设备能否使用、允许哪些来源。',
    editRules: '编辑规则',
    protocol: '协议',
    port: '端口',
    portHint: '其他设备连接时使用的端口号。NAT 下由 wslpp 转发到 WSL 端口；mirrored 下由 WSL 直接接收，改号映射仍由 wslpp 转发。',
    handler: '处理者',
    handledBy: { wslpp: 'wslpp 转发', wsl: 'WSL 直接接收', none: '—' },
    state: '状态',
    sources: '允许的来源',
    notes: '说明与操作',
    access: { everyone: '所有来源', limited: '有限制，见说明', local: '仅本机', none: '无', unknown: '未知' },
    sessions: '连接 / 会话 {n}',
    details: '端口详情',
    traffic: '转入 {in} B · 转出 {out} B · 丢弃 {dropped}',
    setSources: '设置来源…',
    allow: '放行…',
    revoke: '撤销放行…',
    mirroredTitle: 'mirrored 模式：WSL 直接接收的端口由防火墙决定谁能访问',
    mirroredBody: 'wslpp 只转发改号的映射，访问限制（allowlist）只对这些映射生效。其他端口的状态根据本机的 Hyper-V 防火墙规则判断，没有从其他设备实测；路由器和第三方防火墙不在检查范围内。',
    firewallUnread: '没有读到防火墙规则，无法判断是否放行。',
    noRule: '没有适用的放行规则，防火墙默认阻止入站连接。',
    onlyProfiles: '只在这些网络类型下放行：{profiles}。',
    profile: { Domain: '域网络', Private: '专用网络', Public: '公用网络' },
    onlyLocal: '只对本机的这些地址放行：{addresses}。',
    except: '有规则阻止：{sources}。',
    byRules: '放行规则：{rules}',
    firewallReason: {
      'any-rules': '放行来自适用于所有虚拟机的规则，通常由 Windows 防火墙规则合并而来。在一台机器（Windows 11 26100、WSL 2.4.11）上确认这类规则会放行 WSL 端口。',
      'rule-unclear': '有一条可能影响此端口的规则无法解释，因此不能判断是否放行。',
      'builtin-unclear': '有一条 Windows 内置规则可能影响此端口，但看不出它的适用范围，因此不能判断是否放行。',
      'settings-unclear': '无法确定防火墙的默认设置。',
      policy: '策略可能让 Windows 忽略在本机添加的防火墙规则。请联系管理员，不要自行添加规则。',
      'default-allow': '防火墙默认允许 WSL 的入站连接。',
      'firewall-off': 'WSL 的 Hyper-V 防火墙已关闭。',
      'profiles-differ': '不同网络类型下的限制不同。'
    },
    unusedAllowlist: '配置中的访问限制（{sources}）对 WSL 直接接收的端口不起作用。要限制来源，请用防火墙规则放行。',
    rulesTitle: 'wslpp 创建的防火墙规则',
    checkedAt: '检查于 {time}',
    recheck: '重新检查',
    firewallState: {
      reading: '正在读取防火墙，稍后自动显示。',
      unreadable: '无法读取防火墙，相关端口显示为“未知”，也无法确认 wslpp 是否创建过规则。放行、撤销和清理命令不受影响，会以管理员身份重新读取。',
      unsupported: '这个系统没有 Hyper-V 防火墙命令。'
    },
    checkManually: '可在管理员 PowerShell 中运行以下命令查看规则：',
    programRule: {
      present: 'Windows 防火墙：允许 wslpp 程序入站的规则存在，用于 wslpp 转发的端口。',
      missing: 'Windows 防火墙：没有找到允许当前 wslpp 程序入站的规则，其他设备可能无法连接 wslpp 转发的端口。前台运行时没有这条规则是正常的；已安装时请先 uninstall 再 install。',
      unknown: 'Windows 防火墙：无法确认允许 wslpp 程序入站的规则是否存在。'
    },
    rule: '规则',
    noRules: 'wslpp 没有创建 Hyper-V 放行规则。',
    ruleDisabled: '规则已停用。',
    ruleUnused: '当前模式不使用这条规则。',
    ruleIdle: '这个端口现在没有服务监听。',
    emptyOffline: '连接服务后显示端口状态。',
    emptyError: '扫描出错，见上方错误信息。',
    emptyStopped: 'WSL 未运行，启动后自动扫描。',
    emptyMode: '当前网络模式为 {mode}，无法列出端口。',
    emptyNone: 'WSL 中暂无对外监听的端口。只监听 127.0.0.1 的服务无法从 Windows 转发，需改为监听 0.0.0.0。'
  },
  portDialog: {
    title: { sources: '{port}：允许的来源', allow: '放行 {port}', revoke: '撤销放行 {port}' },
    everyone: '所有来源',
    limited: '只允许以下来源',
    local: '仅本机',
    familyHint: '只写 IPv4 地址不会允许 IPv6 来源。本机始终可以访问。',
    invalid: '不是 IP 或 CIDR：{value}',
    everyoneWarning: '能连到这台电脑的设备都可以访问，包括在公用网络上。',
    save: '保存',
    cancel: '取消',
    impact: {
      allow: '添加或修改一条 Hyper-V 防火墙规则，允许所列来源访问 WSL 的这一个端口，在所有网络类型下生效。',
      revoke: '删除 wslpp 创建的放行规则。如果还有其他规则放行这个端口，它仍可访问，wslpp 不会改动那些规则。'
    },
    cleansAll: '当前不是 mirrored 模式。这条命令会删除 wslpp 创建的全部 Hyper-V 规则。',
    run: '网页不能修改防火墙。请在 PowerShell 中运行下面的命令，再在弹出的管理员窗口中确认；没有安装 wslpp 时，要先进入 wslpp.exe 所在的目录。',
    powershell: '或者在管理员 PowerShell 中直接运行：',
    fromHint: '运行前请核对 --from 的来源，可重复填写多个 IP 或网段。any 表示所有来源，包括 IPv6 和公用网络。',
    copy: '复制',
    copied: '已复制'
  },
  logs: {
    title: '运行诊断',
    description: '查看扫描、配置和端口启动的最近事件。',
    refresh: '刷新日志',
    empty: '暂无日志。'
  },
  config: {
    title: '代理配置',
    description: '保存时校验；无效内容不会生效，服务继续使用上一份有效配置。',
    form: '表单',
    json: 'JSON',
    save: '保存配置',
    discard: '放弃修改',
    saved: '已保存并生效。端口的实际状态见概览和端口页面。',
    rejected: '配置文件有错误，没有生效：{error}。下面是文件原文，修正后保存即可。',
    jsonLabel: 'JSON 配置',
    notObject: '配置必须是 JSON 对象',
    toFormFailed: 'JSON 无法转换为表单：{error}',
    basic: '基本',
    distro: 'WSL 发行版',
    distroDefault: '跟随 WSL 默认发行版',
    distroDefaultCurrent: '跟随 WSL 默认发行版（当前 {name}）',
    distroUnsupported: '{name}（WSL{version}，不支持）',
    listen: 'Windows 监听地址',
    listenPlaceholder: '0.0.0.0（所有 IPv4 网卡）',
    listenAnyIPv4: '0.0.0.0（所有 IPv4 网卡）',
    listenAnyIPv6: '::（所有 IPv6 网卡）',
    listenHint: '可多选，也可输入某个网卡的 IP 后回车。只选 :: 时不监听 IPv4。',
    listenIPv6Warning: 'IPv6 地址通常没有路由器 NAT 遮挡，转发的端口可能直接暴露在公网。请先在“访问限制”中为端口添加规则；仅含 IPv4 地址的规则会拒绝 IPv6 来源。',
    onlyPredefined: '只转发映射中的端口',
    onlyPredefinedHint: '关闭时，WSL 中发现的端口会自动以同号端口转发。',
    udp: '转发 UDP',
    udpHint: '默认只转发 TCP。',
    mappings: '端口映射',
    mappingsHint: 'Windows 端口 → WSL 端口。例如把 Windows 2222 转到 WSL 的 22（SSH）。NAT 下同号端口无需填写，会自动转发。mirrored 下只有改号的映射生效，且服务看到的来源都是 127.0.0.1，请在下方限制来源；保留端口不能映射。',
    mappingsUdpHint: 'mirrored 下，UDP 映射中超过 1472 字节的单个报文会在 Windows 与 WSL 之间丢失，发送方收不到错误。UDP 映射还需要打开“转发 UDP”。',
    windowsPort: 'Windows 端口',
    wslPort: 'WSL 端口',
    delete: '删除',
    addMapping: '+ 添加映射',
    ignore: '忽略端口',
    ignoreHint: '按 WSL 端口忽略，即使在映射中也不转发。可从正在监听的端口中选择，或输入后回车。',
    listeningOption: '{port}（WSL 正在监听）',
    allow: '访问限制',
    allowHint: '按 Windows 端口限制来源地址。未添加规则的端口不限制；规则来源为空时只允许本机访问。本机（loopback）始终允许。',
    sourcesPlaceholder: '允许的 IP 或网段，如 192.168.1.0/24，回车添加',
    addRule: '+ 添加规则',
    advanced: '高级',
    maxConnections: '每个端口的连接上限',
    defaultValue: '默认 {value}',
    example: '例如 {value}',
    udpIdle: 'UDP 空闲回收（秒）'
  },
  validation: {
    mappingPort: '第 {n} 条端口映射：端口需为 1–65535',
    mappingDuplicate: '端口映射：{protocol} Windows 端口 {port} 重复',
    ignorePort: '忽略 {protocol} 端口：“{value}” 不是有效端口',
    rulePort: '第 {n} 条访问规则：端口需为 1–65535',
    ruleDuplicate: '访问规则：{protocol} 端口 {port} 重复',
    ruleSource: '访问规则 {port}：“{value}” 不是 IP 或 CIDR（不能带 %区域）',
    listen: '监听地址：“{value}” 不是 IP 地址',
    listenOverlap: '监听地址：{value} 已包含同类的其他地址',
    maxConnections: '连接上限需为 1–1024',
    udpIdle: 'UDP 空闲回收需为 1–86400 秒'
  }
}
type Messages = typeof zh

const en: Messages = {
  app: {
    subtitle: 'WSL port proxy',
    nav: 'Main navigation',
    tabs: { overview: 'Overview', ports: 'Ports', config: 'Config', logs: 'Diagnostics' },
    connected: 'Connected',
    disconnected: 'Disconnected',
    refresh: 'Refresh',
    language: 'Language',
    system: 'System',
    scan: 'Scanned {time}',
    lastScan: 'Last scan {time}',
    scanError: 'Scan error',
    scanStopped: 'Scan stopped',
    entryTimeoutHint: 'WSL is running but does not answer wslpp. WSL may be stuck, which can affect other windows too. To try to fix this, save your work in WSL, run wsl --shutdown, then start WSL again. wslpp retries less often until it can read WSL, and checks again soon after WSL restarts.',
    unreachable: 'Cannot reach the service',
    configNotApplied: 'Config not applied',
    mirroredTitle: 'Mirrored networking detected',
    mirroredBody: 'In mirrored mode, wslpp only forwards port mappings that change the number. WSL receives all other ports directly. See Ports for the state of each port.',
    requestFailed: 'Request failed ({status})',
    connectFailed: 'Cannot connect to the service'
  },
  state: { running: 'Running', stopped: 'Stopped', unknown: 'Unknown', active: 'Listening', blocked: 'Port blocked', stale: 'Unconfirmed', error: 'Error', unsupported: 'Not proxied' },
  decision: {
    forwarded: 'Forwarded',
    partial: 'Partly forwarded: a listen address is not open',
    blocked: 'Not forwarded: Windows port in use, retrying',
    ignored: 'Ignored (ignore)',
    'udp-disabled': 'Not forwarded: UDP disabled (udpEnabled)',
    'not-predefined': 'Not forwarded: not mapped (onlyPredefined)',
    conflict: 'Not forwarded: same Windows port used by a mapping',
    'not-listening': 'Mapped, but nothing listens in WSL'
  },
  overview: {
    title: 'Overview',
    description: 'WSL state and what the Windows ports are actually doing.',
    distro: 'WSL distribution',
    waiting: 'Discovering',
    network: 'Network',
    noTarget: 'No target address',
    listening: 'Listening ports',
    blockedCount: '{n} blocked'
  },
  network: {
    title: 'Network mode check',
    effective: 'Mode in use',
    configured: 'Configured mode',
    started: 'WSL started',
    windows: 'Windows version',
    wsl: 'WSL version',
    loading: 'Checking…',
    unavailable: 'Cannot read the network mode: {error}',
    unknown: 'Unknown',
    unreadable: 'Cannot read',
    notRunning: 'Not running',
    inferred: '{mode} (inferred)',
    inferredHint: 'WSL has no wslinfo command, so NAT is assumed.',
    unset: 'Not set, using the default',
    missing: 'Not set, using the default (no .wslconfig)',
    ambiguous: 'Unclear',
    status: {
      match: 'The mode in use matches the configuration.',
      mismatch: 'The mode in use differs from the configuration.',
      'not-running': 'WSL is not running; the configured mode applies the next time it starts.',
      'others-running': 'This distribution is not running, but another one is. WSL keeps its current mode until you run wsl --shutdown.',
      unknown: 'Something could not be read, so the mode in use cannot be compared with the configuration.'
    },
    reason: {
      'restart-needed': '.wslconfig changed after WSL started, so the change may not have taken effect yet. Save your work in WSL, then run wsl --shutdown.',
      'config-issue': 'The .wslconfig problem above may be the cause.',
      'windows-version': 'Windows may be too old: mirrored mode needs Windows 11 22H2 (build 22621) or later.',
      'wsl-version': 'WSL may be too old: 2.0.9 or later is recommended. Run wsl --update.',
      'ipv6-disabled': 'IPv6 is disabled in the registry (DisabledComponents = 0xFF), which may keep WSL from using mirrored mode.',
      'network-failed': 'WSL networking may have failed to start. Open WSL in a terminal and look for a warning.',
      other: 'A company policy or an unsupported system may be the cause. Open WSL in a terminal and look for a warning.'
    },
    issue: {
      duplicate: '.wslconfig line {lines}: networkingMode is set more than once; the first is expected to apply.',
      misplaced: '.wslconfig line {lines}: networkingMode is outside [wsl2] and may have no effect.',
      'old-section': '.wslconfig line {lines}: networkingMode is in the older [experimental] section; prefer [wsl2].',
      unrecognized: '.wslconfig line {lines}: this mode is not recognized, so WSL uses NAT.',
      continuation: '.wslconfig line {lines}: a trailing backslash joins two lines, so the setting is unclear.'
    }
  },
  switch: {
    button: 'Switch to {mode}…',
    title: 'Switch to {mode} mode',
    stops: 'Switching restarts WSL. That ends the services, terminals, containers and remote editor sessions in every distribution, and unsaved work is lost. Docker Desktop may have to be restarted by hand.',
    impact: {
      mirrored: 'In mirrored mode, wslpp only forwards port mappings that change the number, and the allowlist still applies to them. For all other ports the Hyper-V firewall decides who can connect, and ports that were open usually have to be allowed again there.',
      nat: 'In NAT mode wslpp forwards every WSL port that listens on all addresses, which opens it to your network. This includes services you start later. To open only the ports in predefined, turn on onlyPredefined in the config first.'
    },
    file: 'The command only changes networkingMode in .wslconfig and keeps a backup. Before it asks for confirmation, it lists the running distributions and the ports affected. If the switch fails, it puts the file back and restarts WSL once more.',
    switch: 'This page cannot switch the mode. Run the command below in a normal PowerShell window, not as administrator. If wslpp is not installed, go to the folder with wslpp.exe first.',
    restore: 'If a VPN or the network does not work afterwards, go back with:',
    noRestart: 'With --no-restart, only .wslconfig changes, and you choose when to run wsl --shutdown.',
    unfinished: 'A network mode switch by wslpp is still running or was interrupted. If it is not running, go back by running this in a normal PowerShell window:'
  },
  mapping: {
    udpLimit: 'In mirrored mode, UDP datagrams larger than 1472 bytes are lost, and the sender gets no error.',
    oversize: '{n} datagrams larger than 1472 bytes were dropped.',
    hint: 'wslpp forwards mapped ports, and the access limit (allowlist) applies to them. The WSL service sees every client as 127.0.0.1, so a service that trusts this PC, such as a database without a password, trusts other devices too: limit the sources. There is a very short gap between the check and the connection; if a Windows program takes the target port in it, the connection may reach that program.',
    state: {
      forwarded: 'Forwarded (port mapping)',
      partial: 'Partly forwarded: a listen address is not open',
      blocked: 'Not forwarded: Windows port in use, retrying',
      'not-listening': 'Closed: nothing listens in WSL',
      'loopback-only': 'Closed: only listens on loopback',
      'no-ipv4': 'Closed: not listening on all IPv4 addresses',
      conflict: 'Closed: a Windows program uses the target port',
      reserved: 'Cannot map: reserved port',
      chained: 'Cannot map: would lead back to wslpp',
      management: 'Cannot map: management port',
      'ignored-port': 'Cannot map: listed in ignoredPorts',
      ignored: 'Ignored (ignore)',
      off: 'Closed: mappings are off in mirrored mode',
      'udp-disabled': 'Closed: UDP forwarding is off',
      'ports-unreadable': 'Closed: WSL ports unreadable',
      'owners-unreadable': 'Closed: Windows port use unreadable'
    },
    note: {
      blocked: 'Another program or a service in WSL may use the Windows port, or it was only just released. wslpp keeps trying.',
      'loopback-only': 'The service only listens on 127.0.0.1. It is not forwarded, so that it does not become more open than intended. Have it listen on 0.0.0.0.',
      'no-ipv4': 'The service may only listen on IPv6, one address or one interface, or this could not be determined. Have it listen on 0.0.0.0.',
      conflict: 'Forwarding would connect other devices to this Windows program, so it is stopped.',
      reserved: 'Windows never passes this port to WSL, not even through a mapping. Have the service use another port.',
      chained: 'The target is also the Windows port of another mapping. Point the mapping at the port of the service itself.',
      'ignored-port': 'ignoredPorts in .wslconfig lists the target, so Windows programs may use it too, and the connection might not reach WSL.'
    }
  },
  mirrored: {
    empty: 'Nothing is listening in WSL.',
    portsUnreadable: 'Cannot read the WSL port list: {error}',
    listenersUnreadable: 'Cannot read which ports Windows uses, so conflicts cannot be ruled out: {error}',
    addressesUnreadable: 'Cannot read the Windows adapter addresses: {error}',
    owner: 'Listed on Windows: {process} (PID {pid}), {addresses}',
    unknownProcess: 'unknown process',
    loopbackTip: 'Reaching WSL from this PC through its own LAN IP needs hostAddressLoopback in .wslconfig. Without it that test fails, which says nothing about other devices.',
    scope: {
      wildcard: 'all addresses',
      loopback: 'loopback only',
      windows: 'Windows adapter address',
      internal: 'inside WSL only',
      interface: 'one network interface',
      unknown: 'scope unknown'
    },
    family: {
      ipv4: 'IPv4',
      ipv6: 'IPv6 only',
      dual: 'IPv4 + IPv6',
      unknown: 'IPv4 support unknown'
    },
    verdictText: {
      reserved: 'Unreachable: reserved port',
      'loopback-only': 'Unreachable: loopback only',
      'internal-only': 'Unreachable: WSL-internal address',
      conflict: 'Conflicts with a Windows port',
      unknown: 'Unknown',
      'firewall-blocked': 'Blocked by the firewall',
      'firewall-partial': 'Firewall allows some sources',
      'firewall-allowed': 'Allowed by firewall rules'
    },
    reason: {
      reserved: 'Windows keeps inbound traffic on this port and never passes it to WSL, so a firewall rule does not help. Make the service use another port.',
      'loopback-only': 'The service only listens on loopback. Bind it to 0.0.0.0 so that other devices have a chance to connect.',
      'internal-only': 'The service only listens on an address inside WSL. Bind it to 0.0.0.0 so that other devices have a chance to connect.',
      conflict: 'A Windows program uses this port too. Use another port, or check ignoredPorts in .wslconfig.',
      'owner-unknown': 'Windows also lists this port, but it is unclear whether that is WSL itself or another program.',
      'listeners-unreadable': 'The Windows port list could not be read in full, so a conflict cannot be ruled out.',
      'addresses-unreadable': 'It is unclear whether the listen address belongs to a Windows adapter.',
      'interface-bound': 'The service is bound to one WSL network interface, so it is unclear whether other devices can connect.',
      'limited-address': 'The service only listens on the Windows adapter addresses shown.',
      'ipv6-only': 'The service only accepts IPv6 connections.',
      'same-number': 'The port has the same number on Windows, so it needs no mapping. The firewall decides who can connect.',
      'direct-open': 'The firewall also lets other devices connect to WSL port {port} directly, past the access limit here. If that is not intended, undo what allows that WSL port.',
      'direct-unknown': 'It is unclear whether the firewall also lets other devices connect to WSL port {port} directly. If it does, they can get past the access limit here.'
    }
  },
  ports: {
    title: 'Ports',
    description: 'Ports in WSL, whether other devices can use them, and who may connect.',
    editRules: 'Edit rules',
    protocol: 'Protocol',
    port: 'Port',
    portHint: 'The port number other devices connect to. With NAT, wslpp forwards it to the WSL port. In mirrored mode, WSL receives it directly, except for mappings that change the number, which wslpp forwards.',
    handler: 'Handled by',
    handledBy: { wslpp: 'wslpp forwards', wsl: 'WSL directly', none: '—' },
    state: 'State',
    sources: 'Who may connect',
    notes: 'Details and actions',
    access: { everyone: 'Everyone', limited: 'Limited, see details', local: 'This PC only', none: 'Nobody', unknown: 'Unknown' },
    sessions: '{n} connections / sessions',
    details: 'Port details',
    traffic: 'In {in} B · Out {out} B · Dropped {dropped}',
    setSources: 'Set sources…',
    allow: 'Allow…',
    revoke: 'Undo allow…',
    mirroredTitle: 'Mirrored mode: the firewall decides about ports that WSL receives',
    mirroredBody: 'wslpp only forwards mappings that change the number, and the allowlist only applies to those. For other ports, the state only reflects the Hyper-V firewall rules on this PC. It was not tested from another device, and routers and third-party firewalls are not checked.',
    firewallUnread: 'The firewall rules were not read, so it is unclear whether this port is allowed.',
    noRule: 'No rule allows this port, and the firewall blocks inbound connections by default.',
    onlyProfiles: 'Allowed only on these network types: {profiles}.',
    profile: { Domain: 'domain', Private: 'private', Public: 'public' },
    onlyLocal: 'Allowed only at these addresses of this PC: {addresses}.',
    except: 'A rule blocks: {sources}.',
    byRules: 'Allowed by: {rules}',
    firewallReason: {
      'any-rules': 'This comes from a rule for all virtual machines, usually merged from Windows Firewall. On one machine (Windows 11 26100, WSL 2.4.11) such a rule was seen to open a WSL port.',
      'rule-unclear': 'A rule that may affect this port cannot be interpreted, so it is unclear whether the port is allowed.',
      'builtin-unclear': 'A built-in Windows rule that may affect this port has no readable scope, so it is unclear whether the port is allowed.',
      'settings-unclear': 'The default firewall setting could not be determined.',
      policy: 'A policy may make Windows ignore firewall rules added on this PC. Ask your administrator instead of adding a rule.',
      'default-allow': 'The firewall allows inbound connections to WSL by default.',
      'firewall-off': 'The Hyper-V firewall is turned off for WSL.',
      'profiles-differ': 'The limits differ between network types.'
    },
    unusedAllowlist: 'The access limit in the config ({sources}) has no effect on a port that WSL receives directly. Use a firewall rule to limit who can connect.',
    rulesTitle: 'Firewall rules added by wslpp',
    checkedAt: 'Checked at {time}',
    recheck: 'Check again',
    firewallState: {
      reading: 'Reading the firewall. The result will appear shortly.',
      unreadable: 'The firewall could not be read, so the affected ports are shown as unknown, and so is whether wslpp has added rules. The commands to allow, revoke and clean still work, because they read it again as administrator.',
      unsupported: 'This system has no Hyper-V firewall commands.'
    },
    checkManually: 'To see the rules yourself, run this in PowerShell as administrator:',
    programRule: {
      present: 'Windows Firewall: the rule that lets devices connect to the wslpp program exists. Ports forwarded by wslpp use it.',
      missing: 'Windows Firewall: there is no rule that lets devices connect to this wslpp program, so ports forwarded by wslpp may be unreachable. This is normal in the foreground. If wslpp is installed, run uninstall and then install.',
      unknown: 'Windows Firewall: it is unclear whether the rule for the wslpp program exists.'
    },
    rule: 'Rule',
    noRules: 'wslpp has added no Hyper-V firewall rules.',
    ruleDisabled: 'The rule is disabled.',
    ruleUnused: 'The current network mode does not use this rule.',
    ruleIdle: 'Nothing listens on this port now.',
    emptyOffline: 'Port state is shown once the service is connected.',
    emptyError: 'Scan failed; see the error above.',
    emptyStopped: 'WSL is not running; scanning resumes when it starts.',
    emptyMode: 'Network mode is {mode}; ports cannot be listed.',
    emptyNone: 'Nothing in WSL is listening externally. Services bound to 127.0.0.1 cannot be forwarded from Windows; bind them to 0.0.0.0.'
  },
  portDialog: {
    title: { sources: '{port}: who may connect', allow: 'Allow {port}', revoke: 'Undo allow for {port}' },
    everyone: 'Everyone',
    limited: 'Only these sources',
    local: 'This PC only',
    familyHint: 'IPv4 entries do not allow IPv6 sources. This PC can always connect.',
    invalid: 'Not an IP or CIDR: {value}',
    everyoneWarning: 'Every device that can reach this PC may connect, on public networks too.',
    save: 'Save',
    cancel: 'Cancel',
    impact: {
      allow: 'Adds or changes one Hyper-V firewall rule that lets the listed sources reach this one WSL port, on every network type.',
      revoke: 'Removes the rule wslpp added. If another rule also allows this port, it stays open; wslpp leaves other rules alone.'
    },
    cleansAll: 'The network mode is not mirrored. This command removes every Hyper-V rule wslpp added.',
    run: 'This page cannot change the firewall. Run the command below in PowerShell, then confirm in the administrator window that opens. If wslpp is not installed, go to the folder with wslpp.exe first.',
    powershell: 'Or run this directly in PowerShell as administrator:',
    fromHint: 'Check the --from sources before you run it. Repeat --from for more IPs or subnets. any means every source, including IPv6 and public networks.',
    copy: 'Copy',
    copied: 'Copied'
  },
  logs: {
    title: 'Diagnostics',
    description: 'Recent scan, config and port events.',
    refresh: 'Refresh logs',
    empty: 'No logs yet.'
  },
  config: {
    title: 'Proxy config',
    description: 'Validated on save; invalid changes never take effect and the last valid config stays in use.',
    form: 'Form',
    json: 'JSON',
    save: 'Save',
    discard: 'Discard changes',
    saved: 'Saved and applied. See Overview and Ports for the actual port state.',
    rejected: 'The config file has an error and was not applied: {error}. Its text is shown below; fix it and save.',
    jsonLabel: 'JSON config',
    notObject: 'Config must be a JSON object',
    toFormFailed: 'JSON cannot be shown as a form: {error}',
    basic: 'General',
    distro: 'WSL distribution',
    distroDefault: 'Follow the WSL default distribution',
    distroDefaultCurrent: 'Follow the WSL default distribution (now {name})',
    distroUnsupported: '{name} (WSL{version}, unsupported)',
    listen: 'Windows listen address',
    listenPlaceholder: '0.0.0.0 (all IPv4 interfaces)',
    listenAnyIPv4: '0.0.0.0 (all IPv4 interfaces)',
    listenAnyIPv6: ':: (all IPv6 interfaces)',
    listenHint: 'Pick one or more, or type an interface IP and press Enter. With only :: selected, IPv4 is not listened on.',
    listenIPv6Warning: 'IPv6 addresses usually have no router NAT in front of them, so forwarded ports may be reachable from the internet. Add access restrictions for your ports first; a rule with only IPv4 addresses rejects IPv6 clients.',
    onlyPredefined: 'Only forward mapped ports',
    onlyPredefinedHint: 'When off, ports found in WSL are forwarded on the same port number automatically.',
    udp: 'Forward UDP',
    udpHint: 'Only TCP is forwarded by default.',
    mappings: 'Port mappings',
    mappingsHint: 'Windows port → WSL port, e.g. Windows 2222 to WSL 22 (SSH). With NAT, same-number ports are forwarded automatically. In mirrored mode, only mappings that change the number work, and the service sees every client as 127.0.0.1, so limit the sources below. Reserved ports cannot be mapped.',
    mappingsUdpHint: 'In mirrored mode, UDP mappings lose datagrams larger than 1472 bytes between Windows and WSL, and the sender gets no error. UDP mappings also need Forward UDP to be on.',
    windowsPort: 'Windows port',
    wslPort: 'WSL port',
    delete: 'Delete',
    addMapping: '+ Add mapping',
    ignore: 'Ignored ports',
    ignoreHint: 'WSL ports that are never forwarded, even when mapped. Pick a listening port or type one and press Enter.',
    listeningOption: '{port} (listening in WSL)',
    allow: 'Access restrictions',
    allowHint: 'Limit source addresses per Windows port. Ports without a rule are unrestricted; a rule with no sources allows this PC only. Loopback is always allowed.',
    sourcesPlaceholder: 'Allowed IP or CIDR, e.g. 192.168.1.0/24, press Enter',
    addRule: '+ Add rule',
    advanced: 'Advanced',
    maxConnections: 'Connection limit per port',
    defaultValue: 'Default {value}',
    example: 'e.g. {value}',
    udpIdle: 'UDP idle timeout (seconds)'
  },
  validation: {
    mappingPort: 'Mapping {n}: ports must be 1–65535',
    mappingDuplicate: 'Mappings: {protocol} Windows port {port} is used twice',
    ignorePort: 'Ignored {protocol} ports: “{value}” is not a valid port',
    rulePort: 'Rule {n}: port must be 1–65535',
    ruleDuplicate: 'Access rules: {protocol} port {port} is used twice',
    ruleSource: 'Rule {port}: “{value}” is not an IP or CIDR (leave out any %zone)',
    listen: 'Listen address: “{value}” is not an IP address',
    listenOverlap: 'Listen address: {value} already includes the other addresses of its family',
    maxConnections: 'Connection limit must be 1–1024',
    udpIdle: 'UDP idle timeout must be 1–86400 seconds'
  }
}

const ja: Messages = {
  app: {
    subtitle: 'WSL ポートプロキシ',
    nav: 'メインナビゲーション',
    tabs: { overview: '概要', ports: 'ポート', config: '設定', logs: '診断' },
    connected: '接続済み',
    disconnected: '未接続',
    refresh: '更新',
    language: '言語',
    system: 'システム設定',
    scan: 'スキャン {time}',
    lastScan: '最終スキャン {time}',
    scanError: 'スキャン異常',
    scanStopped: 'スキャン停止',
    entryTimeoutHint: 'WSL は実行中ですが、wslpp に応答しません。WSL が停止状態に陥っている可能性があり、ほかのウィンドウにも影響することがあります。対処するには、WSL での作業を保存して wsl --shutdown を実行し、WSL を起動し直してみてください。読み取れるようになるまで wslpp は再試行の間隔を空け、WSL の再起動後はすぐに再確認します。',
    unreachable: 'サービスに接続できません',
    configNotApplied: '設定が適用されていません',
    mirroredTitle: 'mirrored ネットワークを検出しました',
    mirroredBody: 'mirrored モードでは、wslpp は番号を変えるマッピングのみを転送し、その他のポートは WSL が直接受信します。各ポートの状態は「ポート」画面で確認できます。',
    requestFailed: 'リクエストに失敗しました ({status})',
    connectFailed: 'サービスに接続できません'
  },
  state: { running: '実行中', stopped: '停止', unknown: '不明', active: '待ち受け中', blocked: 'ポート使用中', stale: '確認待ち', error: 'エラー', unsupported: '対象外' },
  decision: {
    forwarded: '転送中',
    partial: '一部のみ転送：開けない待ち受けアドレスがあります',
    blocked: '未転送：Windows ポートが使用中のため再試行中',
    ignored: '除外（ignore）',
    'udp-disabled': '未転送：UDP が無効（udpEnabled）',
    'not-predefined': '未転送：マッピング対象外（onlyPredefined）',
    conflict: '未転送：同じ番号の Windows ポートをマッピングが使用中',
    'not-listening': 'マッピング済みですが、WSL で待ち受けていません'
  },
  overview: {
    title: '転送の概要',
    description: 'WSL の状態と Windows ポートの実際の動作を確認します。',
    distro: 'WSL ディストリビューション',
    waiting: '検出中',
    network: 'ネットワーク',
    noTarget: '転送先アドレスなし',
    listening: '待ち受け中のポート',
    blockedCount: '{n} 件が使用中'
  },
  network: {
    title: 'ネットワークモードの確認',
    effective: '実際のモード',
    configured: '設定されたモード',
    started: 'WSL の起動時刻',
    windows: 'Windows のバージョン',
    wsl: 'WSL のバージョン',
    loading: '確認中…',
    unavailable: 'ネットワークモードを読み取れません：{error}',
    unknown: '不明',
    unreadable: '読み取れません',
    notRunning: '停止中',
    inferred: '{mode}（推定）',
    inferredHint: 'WSL に wslinfo コマンドがないため、NAT とみなしています。',
    unset: '未設定（既定値を使用）',
    missing: '未設定（既定値を使用、.wslconfig なし）',
    ambiguous: '判断できません',
    status: {
      match: '実際のモードは設定と一致しています。',
      mismatch: '実際のモードが設定と異なります。',
      'not-running': 'WSL は停止中です。次回の起動時に設定されたモードが使われます。',
      'others-running': 'このディストリビューションは停止中ですが、別のディストリビューションが実行中です。wsl --shutdown を実行するまで、WSL は現在のモードを維持します。',
      unknown: '読み取れない情報があるため、実際のモードと設定を比較できません。'
    },
    reason: {
      'restart-needed': '.wslconfig は WSL の起動後に変更されており、まだ反映されていない可能性があります。WSL での作業を保存してから wsl --shutdown を実行してください。',
      'config-issue': '上記の .wslconfig の問題が原因の可能性があります。',
      'windows-version': 'Windows のバージョンが古い可能性があります。mirrored には Windows 11 22H2（ビルド 22621）以降が必要です。',
      'wsl-version': 'WSL のバージョンが古い可能性があります。2.0.9 以降を推奨します。wsl --update で更新できます。',
      'ipv6-disabled': 'レジストリで IPv6 が無効（DisabledComponents = 0xFF）のため、WSL が mirrored を使用できない可能性があります。',
      'network-failed': 'WSL のネットワーク初期化に失敗した可能性があります。ターミナルから WSL を起動し、警告を確認してください。',
      other: '企業ポリシーまたはシステムの非対応が原因の可能性があります。ターミナルから WSL を起動し、警告を確認してください。'
    },
    issue: {
      duplicate: '.wslconfig {lines} 行目：networkingMode が重複しています。最初の設定が使われる見込みです。',
      misplaced: '.wslconfig {lines} 行目：networkingMode が [wsl2] の外にあり、効果がない可能性があります。',
      'old-section': '.wslconfig {lines} 行目：networkingMode が旧 [experimental] セクションにあります。[wsl2] への移動を推奨します。',
      unrecognized: '.wslconfig {lines} 行目：このモードは認識できないため、WSL は NAT を使用します。',
      continuation: '.wslconfig {lines} 行目：行末のバックスラッシュで 2 行が連結され、設定を判断できません。'
    }
  },
  switch: {
    button: '{mode} に切り替え…',
    title: '{mode} モードに切り替え',
    stops: '切り替えると WSL が再起動します。すべてのディストリビューションのサービス、ターミナル、コンテナー、エディターのリモート接続が終了し、保存していない作業は失われます。Docker Desktop は手動での再起動が必要な場合があります。',
    impact: {
      mirrored: 'mirrored モードでは、wslpp は番号を変えるマッピングのみを転送します（アクセス制限は引き続き適用されます）。その他のポートは Hyper-V ファイアウォールが接続の可否を決め、公開していたポートは通常あらためて許可が必要です。',
      nat: 'NAT モードでは、WSL ですべてのアドレスを待ち受けるポートを wslpp が自動的に転送し、LAN に公開します。後から起動したサービスも同様です。predefined のポートだけを公開するには、先に設定で onlyPredefined を有効にしてください。'
    },
    file: 'コマンドは .wslconfig の networkingMode だけを変更し、バックアップを残します。確認の前に、実行中のディストリビューションと影響を受けるポートを表示します。切り替えに失敗した場合は元に戻し、WSL をもう一度再起動します。',
    switch: 'この画面からモードは切り替えられません。次のコマンドを、管理者ではない通常の PowerShell で実行してください。インストールしていない場合は、先に wslpp.exe のあるフォルダーへ移動してください。',
    restore: '切り替え後に VPN やネットワークが正常に動作しない場合は、次のコマンドで元に戻せます。',
    noRestart: '--no-restart を付けると .wslconfig だけを変更し、wsl --shutdown は都合のよいときに自分で実行できます。',
    unfinished: 'wslpp によるモードの切り替えが実行中か、途中で中断されました。実行中でない場合は、通常の PowerShell で次のコマンドを実行して元に戻してください。'
  },
  mapping: {
    udpLimit: 'mirrored では 1472 バイトを超える UDP データグラムは失われ、送信側にエラーは返りません。',
    oversize: '1472 バイトを超えるデータグラムを {n} 個破棄しました。',
    hint: 'マッピングしたポートは wslpp が転送し、アクセス制限（allowlist）が適用されます。WSL のサービスからは接続元がすべて 127.0.0.1 に見えるため、この PC を信頼するサービス（パスワードなしのデータベースなど）は他のデバイスも信頼します。接続元を制限してください。確認から接続までのごく短い間に Windows プログラムが転送先ポートを使い始めると、そのプログラムに接続される可能性があります。',
    state: {
      forwarded: '転送中（マッピング）',
      partial: '一部のみ転送：開いていないアドレスあり',
      blocked: '未転送：Windows ポートが使用中、再試行中',
      'not-listening': '閉鎖中：WSL で待ち受けなし',
      'loopback-only': '閉鎖中：ループバックのみで待ち受け',
      'no-ipv4': '閉鎖中：全 IPv4 アドレスで待ち受けていない',
      conflict: '閉鎖中：Windows プログラムが転送先ポートを使用中',
      reserved: 'マッピング不可：予約ポート',
      chained: 'マッピング不可：wslpp 自身に戻る',
      management: 'マッピング不可：管理用ポート',
      'ignored-port': 'マッピング不可：ignoredPorts に記載',
      ignored: '無視（ignore）',
      off: '閉鎖中：mirrored でのマッピングは無効',
      'udp-disabled': '閉鎖中：UDP 転送がオフ',
      'ports-unreadable': '閉鎖中：WSL ポートを読み取れない',
      'owners-unreadable': '閉鎖中：Windows のポート使用状況を読み取れない'
    },
    note: {
      blocked: '他のプログラムや WSL のサービスが Windows ポートを使用しているか、解放された直後の可能性があります。再試行を続けます。',
      'loopback-only': 'サービスは 127.0.0.1 のみで待ち受けています。公開範囲を広げないよう転送しません。0.0.0.0 で待ち受けるようにしてください。',
      'no-ipv4': 'IPv6、単一のアドレス、または単一のインターフェイスのみで待ち受けているか、判別できません。0.0.0.0 で待ち受けるようにしてください。',
      conflict: '転送すると他のデバイスがこの Windows プログラムに接続するため、停止しています。',
      reserved: 'Windows はこのポートの通信を WSL に渡しません。マッピングでも回避できません。サービスのポートを変更してください。',
      chained: '転送先は別のマッピングの Windows ポートでもあります。サービス自体のポートを指定してください。',
      'ignored-port': '.wslconfig の ignoredPorts に転送先が含まれ、Windows プログラムも使用する可能性があるため、WSL に届く保証がありません。'
    }
  },
  mirrored: {
    empty: 'WSL で待ち受けているポートはありません。',
    portsUnreadable: 'WSL のポート一覧を読み取れません：{error}',
    listenersUnreadable: 'Windows のポート使用状況を読み取れないため、競合の有無を判断できません：{error}',
    addressesUnreadable: 'Windows アダプターのアドレスを読み取れません：{error}',
    owner: 'Windows の待ち受け記録：{process}（PID {pid}）、{addresses}',
    unknownProcess: '不明なプロセス',
    loopbackTip: 'この PC から自身の LAN IP で WSL に接続するには、.wslconfig で hostAddressLoopback を有効にする必要があります。無効のときに失敗しても、他のデバイスから接続できないとは限りません。',
    scope: {
      wildcard: 'すべてのアドレス',
      loopback: 'ループバックのみ',
      windows: 'Windows アダプターのアドレス',
      internal: 'WSL 内部のみ',
      interface: '単一のネットワークインターフェイス',
      unknown: '範囲不明'
    },
    family: {
      ipv4: 'IPv4',
      ipv6: 'IPv6 のみ',
      dual: 'IPv4 + IPv6',
      unknown: 'IPv4 対応は不明'
    },
    verdictText: {
      reserved: '到達不可：予約ポート',
      'loopback-only': '到達不可：ループバックのみ',
      'internal-only': '到達不可：WSL 内部アドレスのみ',
      conflict: 'Windows のポートと競合',
      unknown: '不明',
      'firewall-blocked': 'ファイアウォールで遮断',
      'firewall-partial': '一部の接続元のみ許可',
      'firewall-allowed': 'ファイアウォールのルールで許可'
    },
    reason: {
      reserved: 'このポートへの受信は Windows が予約しており、WSL には渡されません。ファイアウォールのルールを追加しても効果はないため、サービス側で別のポートを使用してください。',
      'loopback-only': 'サービスはループバックでのみ待ち受けています。他のデバイスから接続するには、0.0.0.0 で待ち受ける必要があります。',
      'internal-only': 'サービスは WSL 内部のアドレスでのみ待ち受けています。他のデバイスから接続するには、0.0.0.0 で待ち受ける必要があります。',
      conflict: 'Windows のプログラムもこのポートを使用しています。別のポートを使うか、.wslconfig の ignoredPorts を確認してください。',
      'owner-unknown': 'Windows 側にもこのポートの記録がありますが、WSL 自身か別のプログラムかを区別できません。',
      'listeners-unreadable': 'Windows のポート使用状況をすべて読み取れないため、競合の可能性を否定できません。',
      'addresses-unreadable': '待ち受けアドレスが Windows アダプターのものか判断できません。',
      'interface-bound': 'サービスは WSL の 1 つのネットワークインターフェイスに限定されており、他のデバイスから接続できるか判断できません。',
      'limited-address': 'サービスは表示された Windows アダプターのアドレスでのみ待ち受けています。',
      'ipv6-only': 'サービスは IPv6 接続のみ受け付けます。',
      'same-number': 'Windows でも同じ番号のため、マッピングは不要です。接続の可否はファイアウォールが決めます。',
      'direct-open': 'ファイアウォールは WSL ポート {port} への直接接続も許可しており、ここでのアクセス制限を回避できます。不要な場合は、その WSL ポートの許可を取り消してください。',
      'direct-unknown': 'ファイアウォールが WSL ポート {port} への直接接続も許可しているか確認できません。許可されている場合、ここでのアクセス制限を回避できます。'
    }
  },
  ports: {
    title: 'ポート',
    description: 'WSL のポートと、他のデバイスから使用できるか、どの接続元を許可するかを確認します。',
    editRules: 'ルールを編集',
    protocol: 'プロトコル',
    port: 'ポート',
    portHint: '他のデバイスが接続するポート番号です。NAT では wslpp が WSL のポートへ転送します。mirrored では WSL が直接受信し、番号を変えるマッピングのみ wslpp が転送します。',
    handler: '処理',
    handledBy: { wslpp: 'wslpp が転送', wsl: 'WSL が直接受信', none: '—' },
    state: '状態',
    sources: '許可する接続元',
    notes: '説明と操作',
    access: { everyone: 'すべて', limited: '制限あり（説明を参照）', local: 'この PC のみ', none: 'なし', unknown: '不明' },
    sessions: '接続 / セッション {n}',
    details: 'ポートの詳細',
    traffic: '受信 {in} B · 送信 {out} B · 破棄 {dropped}',
    setSources: '接続元を設定…',
    allow: '許可…',
    revoke: '許可を取り消す…',
    mirroredTitle: 'mirrored モード：WSL が直接受信するポートはファイアウォールが可否を決めます',
    mirroredBody: 'wslpp は番号を変えるマッピングのみを転送し、アクセス制限（allowlist）はそれらにのみ適用されます。その他のポートの状態は、この PC の Hyper-V ファイアウォールのルールのみから判断したもので、他のデバイスからの接続は試していません。ルーターや他社製ファイアウォールは確認の対象外です。',
    firewallUnread: 'ファイアウォールのルールを読み取れていないため、許可されているか判断できません。',
    noRule: '許可するルールがなく、ファイアウォールは既定で受信接続を遮断します。',
    onlyProfiles: '次の種類のネットワークでのみ許可：{profiles}。',
    profile: { Domain: 'ドメイン', Private: 'プライベート', Public: 'パブリック' },
    onlyLocal: 'この PC の次のアドレスでのみ許可：{addresses}。',
    except: 'ルールで遮断：{sources}。',
    byRules: '許可しているルール：{rules}',
    firewallReason: {
      'any-rules': 'すべての仮想マシンを対象とするルールによる許可です。通常は Windows ファイアウォールのルールが統合されたもので、1 台のマシン（Windows 11 26100、WSL 2.4.11）で WSL のポートを許可することを確認しました。',
      'rule-unclear': 'このポートに影響する可能性のあるルールを解釈できないため、許可されているか判断できません。',
      'builtin-unclear': 'このポートに影響する可能性のある Windows 組み込みルールの適用範囲が読み取れないため、許可されているか判断できません。',
      'settings-unclear': 'ファイアウォールの既定の設定を判断できません。',
      policy: 'ポリシーにより、この PC で追加したファイアウォールのルールが無視される可能性があります。ルールを追加せず、管理者に問い合わせてください。',
      'default-allow': 'ファイアウォールは WSL への受信接続を既定で許可しています。',
      'firewall-off': 'WSL の Hyper-V ファイアウォールは無効です。',
      'profiles-differ': 'ネットワークの種類によって制限が異なります。'
    },
    unusedAllowlist: '設定のアクセス制限（{sources}）は、WSL が直接受信するポートには効果がありません。接続元を制限するには、ファイアウォールのルールを使用してください。',
    rulesTitle: 'wslpp が追加したファイアウォールのルール',
    checkedAt: '確認時刻 {time}',
    recheck: '再確認',
    firewallState: {
      reading: 'ファイアウォールを読み取り中です。まもなく表示されます。',
      unreadable: 'ファイアウォールを読み取れないため、該当するポートは「不明」と表示され、wslpp が追加したルールの有無も確認できません。許可・取り消し・クリーンアップのコマンドは管理者として読み取り直すため、そのまま使えます。',
      unsupported: 'このシステムには Hyper-V ファイアウォールのコマンドがありません。'
    },
    checkManually: 'ルールを確認するには、管理者の PowerShell で次のコマンドを実行してください：',
    programRule: {
      present: 'Windows ファイアウォール：wslpp プログラムへの受信を許可するルールがあります。wslpp が転送するポートに使われます。',
      missing: 'Windows ファイアウォール：この wslpp プログラムへの受信を許可するルールがないため、wslpp が転送するポートに他のデバイスから接続できない可能性があります。フォアグラウンド実行では正常です。インストール済みの場合は uninstall の後に install を実行してください。',
      unknown: 'Windows ファイアウォール：wslpp プログラムのルールがあるか確認できません。'
    },
    rule: 'ルール',
    noRules: 'wslpp が追加した Hyper-V ファイアウォールのルールはありません。',
    ruleDisabled: 'このルールは無効です。',
    ruleUnused: '現在のモードではこのルールは使われません。',
    ruleIdle: 'このポートで待ち受けているサービスは現在ありません。',
    emptyOffline: 'サービスに接続するとポートの状態が表示されます。',
    emptyError: 'スキャンに失敗しました。上のエラーを確認してください。',
    emptyStopped: 'WSL は停止中です。起動すると自動でスキャンします。',
    emptyMode: 'ネットワークモードが {mode} のため、ポートを一覧表示できません。',
    emptyNone: 'WSL で外部向けに待ち受けているポートはありません。127.0.0.1 のみで待ち受けるサービスは Windows から転送できないため、0.0.0.0 で待ち受けてください。'
  },
  portDialog: {
    title: { sources: '{port}：許可する接続元', allow: '{port} を許可', revoke: '{port} の許可を取り消す' },
    everyone: 'すべての接続元',
    limited: '次の接続元のみ',
    local: 'この PC のみ',
    familyHint: 'IPv4 アドレスだけでは IPv6 の接続元は許可されません。この PC からは常に接続できます。',
    invalid: 'IP または CIDR ではありません：{value}',
    everyoneWarning: 'この PC に到達できるすべてのデバイスが接続できます。パブリックネットワークも含まれます。',
    save: '保存',
    cancel: 'キャンセル',
    impact: {
      allow: 'Hyper-V ファイアウォールのルールを 1 件追加または変更し、指定した接続元に WSL のこのポートだけを許可します。すべての種類のネットワークで有効です。',
      revoke: 'wslpp が追加したルールを削除します。他のルールでも許可されている場合は引き続き接続でき、wslpp はそれらのルールを変更しません。'
    },
    cleansAll: '現在は mirrored モードではありません。このコマンドは wslpp が追加した Hyper-V ルールをすべて削除します。',
    run: 'この画面からファイアウォールは変更できません。次のコマンドを PowerShell で実行し、開いた管理者ウィンドウで確認してください。インストールしていない場合は、先に wslpp.exe のあるフォルダーへ移動してください。',
    powershell: 'または、管理者の PowerShell で直接実行：',
    fromHint: '実行前に --from の接続元を確認してください。複数の IP やサブネットは --from を繰り返して指定します。any は IPv6 とパブリックネットワークを含むすべての接続元を意味します。',
    copy: 'コピー',
    copied: 'コピーしました'
  },
  logs: {
    title: '診断',
    description: 'スキャン、設定、ポート起動の最近のイベントです。',
    refresh: 'ログを更新',
    empty: 'ログはまだありません。'
  },
  config: {
    title: 'プロキシ設定',
    description: '保存時に検証します。無効な内容は反映されず、直前の有効な設定が使われ続けます。',
    form: 'フォーム',
    json: 'JSON',
    save: '設定を保存',
    discard: '変更を破棄',
    saved: '保存して反映しました。実際のポート状態は概要とポートの画面で確認できます。',
    rejected: '設定ファイルにエラーがあり、反映されていません：{error}。以下はファイルの原文です。修正して保存してください。',
    jsonLabel: 'JSON 設定',
    notObject: '設定は JSON オブジェクトである必要があります',
    toFormFailed: 'JSON をフォームに変換できません：{error}',
    basic: '基本',
    distro: 'WSL ディストリビューション',
    distroDefault: 'WSL の既定ディストリビューションに従う',
    distroDefaultCurrent: 'WSL の既定ディストリビューションに従う（現在 {name}）',
    distroUnsupported: '{name}（WSL{version}、非対応）',
    listen: 'Windows 待ち受けアドレス',
    listenPlaceholder: '0.0.0.0（すべての IPv4 インターフェイス）',
    listenAnyIPv4: '0.0.0.0（すべての IPv4 インターフェイス）',
    listenAnyIPv6: '::（すべての IPv6 インターフェイス）',
    listenHint: '複数選択できます。特定のアダプターの IP を入力して Enter でも追加できます。:: だけを選ぶと IPv4 では待ち受けません。',
    listenIPv6Warning: 'IPv6 アドレスは通常ルーターの NAT で保護されないため、転送したポートがインターネットから直接アクセスされる可能性があります。先に「アクセス制限」でルールを追加してください。IPv4 アドレスのみのルールは IPv6 の接続元を拒否します。',
    onlyPredefined: 'マッピングしたポートのみ転送',
    onlyPredefinedHint: 'オフの場合、WSL で検出したポートを同じ番号で自動的に転送します。',
    udp: 'UDP を転送',
    udpHint: '既定では TCP のみ転送します。',
    mappings: 'ポートマッピング',
    mappingsHint: 'Windows ポート → WSL ポート。例：Windows 2222 を WSL の 22（SSH）へ。NAT では同じ番号のポートは自動で転送されるため入力不要です。mirrored では番号を変えるマッピングのみ有効で、サービスからは接続元がすべて 127.0.0.1 に見えるため、下で接続元を制限してください。予約ポートはマッピングできません。',
    mappingsUdpHint: 'mirrored の UDP マッピングでは、1472 バイトを超えるデータグラムが Windows と WSL の間で失われ、送信側にエラーは返りません。UDP マッピングには「UDP を転送」もオンにする必要があります。',
    windowsPort: 'Windows ポート',
    wslPort: 'WSL ポート',
    delete: '削除',
    addMapping: '+ マッピングを追加',
    ignore: '除外するポート',
    ignoreHint: 'WSL のポート番号で除外し、マッピングにあっても転送しません。待ち受け中のポートから選ぶか、入力して Enter を押します。',
    listeningOption: '{port}（WSL で待ち受け中）',
    allow: 'アクセス制限',
    allowHint: 'Windows ポートごとに送信元アドレスを制限します。ルールのないポートは制限しません。送信元が空のルールはこの PC からのみ許可します。ループバックは常に許可されます。',
    sourcesPlaceholder: '許可する IP またはネットワーク（例 192.168.1.0/24）、Enter で追加',
    addRule: '+ ルールを追加',
    advanced: '詳細',
    maxConnections: 'ポートごとの接続上限',
    defaultValue: '既定 {value}',
    example: '例：{value}',
    udpIdle: 'UDP アイドル解放（秒）'
  },
  validation: {
    mappingPort: 'マッピング {n}：ポートは 1–65535 で指定してください',
    mappingDuplicate: 'マッピング：{protocol} の Windows ポート {port} が重複しています',
    ignorePort: '除外する {protocol} ポート：「{value}」は有効なポートではありません',
    rulePort: 'ルール {n}：ポートは 1–65535 で指定してください',
    ruleDuplicate: 'アクセス制限：{protocol} のポート {port} が重複しています',
    ruleSource: 'ルール {port}：「{value}」は IP または CIDR ではありません（%ゾーンは付けないでください）',
    listen: '待ち受けアドレス：「{value}」は IP アドレスではありません',
    listenOverlap: '待ち受けアドレス：{value} は同じ種類の他のアドレスを含んでいます',
    maxConnections: '接続上限は 1–1024 で指定してください',
    udpIdle: 'UDP アイドル解放は 1–86400 秒で指定してください'
  }
}

const messages: Record<Locale, Messages> = { 'zh-CN': zh, en, ja }

export const naiveLocales = {
  'zh-CN': { locale: zhCN, date: dateZhCN },
  en: { locale: enUS, date: dateEnUS },
  ja: { locale: jaJP, date: dateJaJP }
} as const

const storageKey = 'wslpp.locale'

export function detectLocale(languages: readonly string[]): Locale {
  for (const language of languages) {
    const l = language.toLowerCase()
    if (l.startsWith('zh')) return 'zh-CN'
    if (l.startsWith('ja')) return 'ja'
    if (l.startsWith('en')) return 'en'
  }
  return 'en'
}
function systemLocale(): Locale {
  if (typeof navigator === 'undefined') return 'en'
  return detectLocale(navigator.languages?.length ? navigator.languages : [navigator.language])
}
function readSetting(): LocaleSetting {
  try {
    const value = localStorage.getItem(storageKey)
    if (value === 'zh-CN' || value === 'en' || value === 'ja') return value
  } catch { /* storage unavailable: follow the system */ }
  return 'system'
}

const setting = ref<LocaleSetting>(readSetting())
const locale = computed<Locale>(() => (setting.value === 'system' ? systemLocale() : setting.value))

export function setLocale(next: LocaleSetting) {
  setting.value = next
  try {
    if (next === 'system') localStorage.removeItem(storageKey)
    else localStorage.setItem(storageKey, next)
  } catch { /* the choice still applies for this page */ }
}

function lookup(code: Locale, key: string): string {
  let value: unknown = messages[code]
  for (const part of key.split('.')) {
    if (typeof value !== 'object' || value === null || !Object.prototype.hasOwnProperty.call(value, part)) return key
    value = (value as Record<string, unknown>)[part]
  }
  return typeof value === 'string' ? value : key
}

export type Translate = (key: string, params?: Record<string, string | number>) => string
export function translate(key: string, params?: Record<string, string | number>): string {
  let value = lookup(locale.value, key)
  for (const [name, replacement] of Object.entries(params || {})) value = value.replaceAll(`{${name}}`, String(replacement))
  return value
}

export function useI18n() {
  return { locale, setting, setLocale, t: translate }
}
