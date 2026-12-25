# ADR 002：按监听地址分别绑定，IPv6 需显式开启

状态：已实现；2026-12-25。真实 Windows 行为仍待验证，见文末。

## 决策

- `listenAddress` 接受一个 IP 或 IP 列表。省略时仍为 `0.0.0.0`，升级不会打开 IPv6。同时监听写作 `["0.0.0.0", "::"]`。
- 每个监听地址是一条独立路由（标识仍为 `协议/地址:端口`），各自绑定、退避重试、统计和报错。发现端口的处理结果增加 `partial`：同一 Windows 端口有的地址已打开、有的没有。
- 每个 socket 只服务一个地址族。IPv6 用 Go 的 `tcp6`/`udp6`，会设置 `IPV6_V6ONLY`。上游仍连 WSL 的 IPv4 地址。
- 不设 `SO_EXCLUSIVEADDRUSE`：wildcard 加独占时，只要同端口已有具体地址的绑定就会失败，会与 `wslhost.exe` 的 localhost 监听冲突。

## 配置形式的取舍

没有选 `listenIPv6` 开关：当 `listenAddress` 是某个网卡的 IPv4 时，开关是否应打开所有 IPv6 网卡含义不清，也无法指定具体 IPv6 地址。列表逐项对应实际打开的 socket。

旧版的字符串 `"::"` 实际打开双栈 socket，IPv4 也能连接。为保持行为，字符串 `"::"` 等同 `["0.0.0.0", "::"]`，保存时改写为列表；列表中的 `"::"` 只含 IPv6。旧版程序不认识列表，降级前需改回字符串。

wildcard 与同族具体地址并列会被拒绝，因为结果取决于系统。监听地址不接受 zone。

## allowlist

- 规则按端口生效，两个地址族共用。IPv4 规则不匹配 IPv6 来源，`::/0` 也不匹配 IPv4；所以只有 IPv4 条目的规则会拒绝除回环外的 IPv6 来源。
- `::ffff:a.b.c.d` 及其 CIDR（前缀不短于 96）按 IPv4 处理。IPv6 socket 上出现的 mapped 来源只能是伪造的，一律丢弃。
- 来源的 zone 不参与匹配。规则中写 zone 会报错，而不是被忽略后放宽范围。

## UDP 回包源地址

IPv6 网卡通常同时有稳定地址和临时地址，wildcard socket 直接回包时系统可能选另一个地址，客户端会丢弃。因此 `[::]` 用 `IPV6_PKTINFO` 记录客户端访问的地址，并以它回包；会话也按该地址区分。系统不支持或该地址已消失时，退回由系统选择。`0.0.0.0` 的现有做法未改。

## 依据

- [IPPROTO_IPV6 选项](https://learn.microsoft.com/en-us/windows/win32/winsock/ipproto-ipv6-socket-options)、[双栈 socket](https://learn.microsoft.com/en-us/windows/win32/winsock/dual-stack-sockets)：Windows 默认 v6only。Go 对 `tcp`/`udp` 的 wildcard 监听会主动关掉它。
- [SO_EXCLUSIVEADDRUSE](https://learn.microsoft.com/en-us/windows/win32/winsock/using-so-reuseaddr-and-so-exclusiveaddruse)：双栈 wildcard 会同时占用两个协议栈的端口；文中的绑定表给出 wildcard 与具体地址的组合结果。文档没有直接说明 v6only 的 `[::]` 与 `0.0.0.0` 并存。
- [IPV6_PKTINFO](https://learn.microsoft.com/en-us/windows/win32/winsock/ipv6-pktinfo)：`WSARecvMsg` 返回目的地址，`WSASendMsg` 指定源地址。
- [netsh advfirewall](https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-server-2008-R2-and-2008/dd734783(v=ws.10))：`localip`、`remoteip`、`protocol` 省略时均为 any，且地址可为 IPv4 或 IPv6。`install` 的规则只限定程序，因此已覆盖 IPv6，无需修改。

## 待 Windows 实机验证

- `0.0.0.0` 与 `[::]` 同端口并存；其他程序或 `wslhost.exe` 占用其中一方时的结果。
- `[::]` UDP 在多地址网卡上的回包源地址，以及 link-local 客户端。
- 停用 IPv6 后的错误码与界面提示；防火墙对外部 IPv6 设备实际放行。
