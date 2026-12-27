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
    unreachable: '暂时无法连接服务',
    configNotApplied: '配置未应用',
    mirroredTitle: '已识别 mirrored 网络',
    mirroredBody: '此版本在 mirrored 模式下不转发端口，端口映射和访问限制都不生效。其他设备能否访问 WSL 端口还取决于防火墙，wslpp 尚未检查防火墙。',
    requestFailed: '请求失败 ({status})',
    connectFailed: '服务连接失败'
  },
  state: { running: '运行中', stopped: '已停止', unknown: '未知', active: '已监听', blocked: '端口受阻', stale: '等待确认', error: '异常', unsupported: '暂不代理' },
  decision: {
    forwarded: '已转发',
    partial: '部分转发：有监听地址未打开，原因见“端口”页',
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
    blockedCount: '{n} 个端口受阻',
    discovered: 'WSL 中发现的端口',
    discoveredHint: 'WSL 里监听 0.0.0.0 / eth0 的端口，以及配置规则对每个端口的处理结果。“已转发”只表示 Windows 端口已监听，不代表后端服务正常。',
    protocol: '协议',
    wslPort: 'WSL 端口',
    decision: '处理结果',
    windowsPort: 'Windows 端口',
    emptyOffline: '连接服务后显示。',
    emptyError: '扫描出错，见上方错误信息。',
    emptyStopped: 'WSL 未运行，启动后自动扫描。',
    emptyMode: '当前网络模式为 {mode}，不扫描转发端口。',
    emptyNone: 'WSL 中暂无对外监听的端口。只监听 127.0.0.1 的服务无法从 Windows 转发，需改为监听 0.0.0.0。'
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
  mirrored: {
    title: 'WSL 端口（mirrored）',
    hint: 'WSL 中所有正在监听的端口，以及目前能发现的问题。wslpp 不检查防火墙，也没有从其他设备实测，因此“未发现问题”不代表其他设备能访问。',
    address: 'WSL 监听地址',
    verdict: '检查结果',
    details: '说明',
    empty: 'WSL 中暂无正在监听的端口。',
    noScan: '还没有成功的扫描结果。',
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
      'firewall-not-checked': '未发现问题，防火墙未检查',
      'not-listening': '已配置映射，但 WSL 中没有监听'
    },
    reason: {
      reserved: '这个端口的入站流量由 Windows 保留，不会转给 WSL。请换一个端口。',
      'loopback-only': '服务只监听回环地址。让它监听 0.0.0.0，其他设备才可能访问。',
      'internal-only': '服务只监听 WSL 内部的地址。让它监听 0.0.0.0，其他设备才可能访问。',
      conflict: 'Windows 程序也占用了这个端口。请改用其他端口，或检查 .wslconfig 中的 ignoredPorts。',
      'owner-unknown': 'Windows 一侧也有这个端口的记录，但无法分清是 WSL 自己还是其他程序。',
      'listeners-unreadable': 'Windows 端口占用情况无法完整读取，不能排除冲突。',
      'addresses-unreadable': '无法判断监听地址是否属于 Windows 网卡。',
      'interface-bound': '服务只绑定到 WSL 的一个网络接口，无法判断其他设备能否访问。',
      'limited-address': '服务只在所列的 Windows 网卡地址上监听。',
      'ipv6-only': '服务只接收 IPv6 连接。',
      'firewall-not-checked': '防火墙仍可能阻止其他设备访问。'
    }
  },
  ports: {
    title: '端口转发',
    description: 'Windows 监听地址 → WSL 服务地址',
    editRules: '编辑规则',
    protocol: '协议',
    target: 'WSL 目标',
    state: '状态',
    sessions: '连接 / 会话',
    details: '端口详情',
    traffic: '转入 {in} B · 转出 {out} B · 丢弃 {dropped}',
    emptyOffline: '连接服务后显示端口状态。',
    emptyMode: '当前网络模式为 {mode}，此版本暂停代理。',
    emptyNone: '暂无转发端口。等待 WSL 发行版中的服务被发现。'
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
    mappingsHint: 'Windows 端口 → WSL 端口。例如把 Windows 2222 转到 WSL 的 22（SSH）。同号端口无需填写，会自动转发。',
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
    unreachable: 'Cannot reach the service',
    configNotApplied: 'Config not applied',
    mirroredTitle: 'Mirrored networking detected',
    mirroredBody: 'This version does not forward ports in mirrored mode, so mappings and access restrictions have no effect. Whether other devices can reach a WSL port also depends on the firewall, which wslpp has not checked.',
    requestFailed: 'Request failed ({status})',
    connectFailed: 'Cannot connect to the service'
  },
  state: { running: 'Running', stopped: 'Stopped', unknown: 'Unknown', active: 'Listening', blocked: 'Port blocked', stale: 'Unconfirmed', error: 'Error', unsupported: 'Not proxied' },
  decision: {
    forwarded: 'Forwarded',
    partial: 'Partly forwarded: a listen address is not open, see Ports',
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
    blockedCount: '{n} blocked',
    discovered: 'Ports found in WSL',
    discoveredHint: 'Ports listening on 0.0.0.0 / eth0 in WSL, and what the config rules did with each. “Forwarded” only means the Windows port is listening, not that the backend is healthy.',
    protocol: 'Protocol',
    wslPort: 'WSL port',
    decision: 'Result',
    windowsPort: 'Windows port',
    emptyOffline: 'Shown once the service is connected.',
    emptyError: 'Scan failed; see the error above.',
    emptyStopped: 'WSL is not running; scanning resumes when it starts.',
    emptyMode: 'Network mode is {mode}; ports are not scanned for forwarding.',
    emptyNone: 'Nothing in WSL is listening externally. Services bound to 127.0.0.1 cannot be forwarded from Windows; bind them to 0.0.0.0.'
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
  mirrored: {
    title: 'WSL ports (mirrored)',
    hint: 'Every port listening in WSL and the problems found so far. wslpp does not check firewalls or test from another device, so “No problem found” does not mean other devices can connect.',
    address: 'WSL listen address',
    verdict: 'Result',
    details: 'Details',
    empty: 'Nothing is listening in WSL.',
    noScan: 'No successful scan yet.',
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
      'firewall-not-checked': 'No problem found, firewall not checked',
      'not-listening': 'Mapped, but nothing listens in WSL'
    },
    reason: {
      reserved: 'Windows keeps inbound traffic on this port and never passes it to WSL. Use another port.',
      'loopback-only': 'The service only listens on loopback. Bind it to 0.0.0.0 so that other devices have a chance to connect.',
      'internal-only': 'The service only listens on an address inside WSL. Bind it to 0.0.0.0 so that other devices have a chance to connect.',
      conflict: 'A Windows program uses this port too. Use another port, or check ignoredPorts in .wslconfig.',
      'owner-unknown': 'Windows also lists this port, but it is unclear whether that is WSL itself or another program.',
      'listeners-unreadable': 'The Windows port list could not be read in full, so a conflict cannot be ruled out.',
      'addresses-unreadable': 'It is unclear whether the listen address belongs to a Windows adapter.',
      'interface-bound': 'The service is bound to one WSL network interface, so it is unclear whether other devices can connect.',
      'limited-address': 'The service only listens on the Windows adapter addresses shown.',
      'ipv6-only': 'The service only accepts IPv6 connections.',
      'firewall-not-checked': 'A firewall may still block other devices.'
    }
  },
  ports: {
    title: 'Port forwarding',
    description: 'Windows listen address → WSL service address',
    editRules: 'Edit rules',
    protocol: 'Protocol',
    target: 'WSL target',
    state: 'State',
    sessions: 'Connections / sessions',
    details: 'Port details',
    traffic: 'In {in} B · Out {out} B · Dropped {dropped}',
    emptyOffline: 'Port state is shown once the service is connected.',
    emptyMode: 'Network mode is {mode}; proxying is paused in this version.',
    emptyNone: 'No forwarded ports yet. Waiting for services in the WSL distribution.'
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
    mappingsHint: 'Windows port → WSL port, e.g. Windows 2222 to WSL 22 (SSH). Same-number ports are forwarded automatically.',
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
    unreachable: 'サービスに接続できません',
    configNotApplied: '設定が適用されていません',
    mirroredTitle: 'mirrored ネットワークを検出しました',
    mirroredBody: 'このバージョンは mirrored モードではポートを転送せず、マッピングとアクセス制限は適用されません。他のデバイスから WSL のポートに接続できるかどうかはファイアウォールにも左右されますが、wslpp はまだ確認していません。',
    requestFailed: 'リクエストに失敗しました ({status})',
    connectFailed: 'サービスに接続できません'
  },
  state: { running: '実行中', stopped: '停止', unknown: '不明', active: '待ち受け中', blocked: 'ポート使用中', stale: '確認待ち', error: 'エラー', unsupported: '対象外' },
  decision: {
    forwarded: '転送中',
    partial: '一部のみ転送：開けない待ち受けアドレスがあります（「ポート」画面を参照）',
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
    blockedCount: '{n} 件が使用中',
    discovered: 'WSL で検出したポート',
    discoveredHint: 'WSL で 0.0.0.0 / eth0 を待ち受けているポートと、設定ルールによる各ポートの処理結果です。「転送中」は Windows ポートが待ち受け中であることのみを示し、バックエンドが正常であることは保証しません。',
    protocol: 'プロトコル',
    wslPort: 'WSL ポート',
    decision: '処理結果',
    windowsPort: 'Windows ポート',
    emptyOffline: 'サービスに接続すると表示されます。',
    emptyError: 'スキャンに失敗しました。上のエラーを確認してください。',
    emptyStopped: 'WSL は停止中です。起動すると自動でスキャンします。',
    emptyMode: 'ネットワークモードが {mode} のため、転送用のスキャンは行いません。',
    emptyNone: 'WSL で外部向けに待ち受けているポートはありません。127.0.0.1 のみで待ち受けるサービスは Windows から転送できないため、0.0.0.0 で待ち受けてください。'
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
  mirrored: {
    title: 'WSL のポート（mirrored）',
    hint: 'WSL で待ち受けているすべてのポートと、現時点で見つかった問題です。wslpp はファイアウォールの確認も他のデバイスからの接続テストも行わないため、「問題未検出」は接続できることを意味しません。',
    address: 'WSL 待ち受けアドレス',
    verdict: '確認結果',
    details: '説明',
    empty: 'WSL で待ち受けているポートはありません。',
    noScan: '成功したスキャンがまだありません。',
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
      'firewall-not-checked': '問題未検出・ファイアウォール未確認',
      'not-listening': 'マッピング済み・WSL で待ち受けなし'
    },
    reason: {
      reserved: 'このポートへの受信は Windows が予約しており、WSL には渡されません。別のポートを使用してください。',
      'loopback-only': 'サービスはループバックでのみ待ち受けています。他のデバイスから接続するには、0.0.0.0 で待ち受ける必要があります。',
      'internal-only': 'サービスは WSL 内部のアドレスでのみ待ち受けています。他のデバイスから接続するには、0.0.0.0 で待ち受ける必要があります。',
      conflict: 'Windows のプログラムもこのポートを使用しています。別のポートを使うか、.wslconfig の ignoredPorts を確認してください。',
      'owner-unknown': 'Windows 側にもこのポートの記録がありますが、WSL 自身か別のプログラムかを区別できません。',
      'listeners-unreadable': 'Windows のポート使用状況をすべて読み取れないため、競合の可能性を否定できません。',
      'addresses-unreadable': '待ち受けアドレスが Windows アダプターのものか判断できません。',
      'interface-bound': 'サービスは WSL の 1 つのネットワークインターフェイスに限定されており、他のデバイスから接続できるか判断できません。',
      'limited-address': 'サービスは表示された Windows アダプターのアドレスでのみ待ち受けています。',
      'ipv6-only': 'サービスは IPv6 接続のみ受け付けます。',
      'firewall-not-checked': 'ファイアウォールが他のデバイスからの接続を遮断する可能性があります。'
    }
  },
  ports: {
    title: 'ポート転送',
    description: 'Windows 待ち受けアドレス → WSL サービスアドレス',
    editRules: 'ルールを編集',
    protocol: 'プロトコル',
    target: 'WSL 転送先',
    state: '状態',
    sessions: '接続 / セッション',
    details: 'ポートの詳細',
    traffic: '受信 {in} B · 送信 {out} B · 破棄 {dropped}',
    emptyOffline: 'サービスに接続するとポートの状態が表示されます。',
    emptyMode: 'ネットワークモードが {mode} のため、このバージョンではプロキシを停止しています。',
    emptyNone: '転送中のポートはまだありません。WSL ディストリビューションのサービスを検出中です。'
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
    mappingsHint: 'Windows ポート → WSL ポート。例：Windows 2222 を WSL の 22（SSH）へ。同じ番号のポートは自動で転送されるため入力不要です。',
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
