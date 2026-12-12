# FastP2P C 客户端 · cslee

[English](README.md) · **简体中文**

桌面托盘和 Linux 终端界面统一称为 **FastPeer**，首版为 **0.1.0**。后台程序仍叫 `fastp2p`，安装的文件和服务都使用 `fastpeer` 名称（见[安装位置](#安装位置)）。

这个分支基于 [windows0041/fastp2p](https://github.com/windows0041/fastp2p)，默认连接 `fastpeer.cslee.cc:27183`。安装包只内置网关地址与公开 CA。请使用此网关的 16 位接入 Token，妥善保管凭据。自建网关当前没有中继，直连失败时无法转发数据。

[下载客户端](https://github.com/leeechsh/fastpeer/releases/latest) · [查看构建](https://github.com/leeechsh/fastpeer/actions/workflows/build.yml)

本项目基于 [OpenP2P](https://github.com/openp2p-cn/openp2p)，在移植到 C 语言的过程中参考并学习了 [EasyTier](https://github.com/EasyTier/EasyTier) 等优秀开源项目的设计。

项目结合公开的 CGNAT 相关论文与发明专利，用于研究和测试现网环境下的 NAT4 打洞方案。**本项目仅用于计算机网络学习**，欢迎各位大佬提 PR 一起交流进步 `(^ v ^)`。

> **QQ 交流群**：`1130016201`

## 核心特性

* **多传输与转发模式**：提供 WSS 信令协调、QUIC（UDP 打洞）、TCP 打洞、中继自动回退、TCP/UDP 端口转发及 SOCKS5 代理。

* **端到端加密保护**：隧道帧使用 AES-256-GCM 加密；发起端生成 256 位会话密钥并经网关 TLS 通道送达对端，双向独立派生密钥，接收端维护重放窗口。

* **现网 NAT / CGNAT 穿透**：支持 IPv4/IPv6 双栈、UDP/TCP 独立 NAT 映射与过滤探测、多出口 CGNAT 分片采样与梳状扫射、对称 NAT（NAT4）生日悖论与步进交叉打洞及背景端口漂移补偿。

* **桌面与服务器**：Release 提供 macOS（arm64、x86_64）和 Windows x86_64 的托盘版，以及 Linux x86_64、aarch64 的终端界面版，都附带同版本的后台服务。Android、OpenWrt 和其他架构仍可从源码构建，Release 不再提供（C SDK 见 `include/fastp2p.h` 与 `examples/embed.c`）。

## 托盘与终端界面

[Go + NSGo 界面](ui/README.md)提供服务器与 Token 配置、连接和断开，以及本机可见对端的链路状态。macOS 和 Windows 是托盘程序，Linux 是终端界面。

## 安装与运行

### macOS 与 Linux

在终端运行对应命令。脚本会询问 Token，输入时不回显，也可以留空，之后在界面里设置。把末尾的 `bash` 换成 `bash -s -- --dry-run`，就只下载和校验，不申请管理员权限。

```bash
# macOS 13+（Apple Silicon、Intel）：安装 /Applications/FastPeer.app 和后台服务，并打开托盘
curl -fsSL 'https://fastpeer.cslee.cc/macos/install' | bash

# Linux（x86_64、aarch64，需要 systemd）：安装 fastpeer 和后台服务
curl -fsSL 'https://fastpeer.cslee.cc/linux/install' | bash
```

也可以直接传入 Token。请把占位符换成 16 位数字。命令行参数可能被 shell 历史和进程列表记录。

```bash
curl -fsSL 'https://fastpeer.cslee.cc/macos/install' | bash -s -- --token '<16位接入Token>'
```

两个入口是同一份脚本（Release 里的 `install.sh`）。它按本机系统和架构下载界面安装包，核对写在脚本里的 SHA-256，再用 sudo 安装：注册后台服务，保留已有配置和节点身份，有 Token 时保存并连接。需要 Bash、curl、sudo，以及 shasum 或 sha256sum；macOS 还要 unzip，Linux 还要 tar、iproute2 和 TUN。其他选项见 [界面说明](ui/README.md#一键安装)。

客户端登录后仍需在网关中分配组网 IP。卸载并保留配置：在安装命令后加 `--uninstall`，加 `--purge` 则一并删除配置。

### Windows

以管理员身份打开 PowerShell，运行：

```powershell
& ([scriptblock]::Create((irm 'https://fastpeer.cslee.cc/windows/install'))) -Token '<16位接入Token>'
```

脚本（Release 里的 `install.ps1`）下载 `fastpeer-0.2.0-windows-x86_64.zip`，核对 SHA-256，安装到 `C:\Program Files\fastpeer`，用 Token 安装系统服务，然后以当前用户打开托盘。不带 `-Token` 时会询问，留空则只装服务，之后在托盘的设置窗口填写。程序没有代码签名，Windows 可能提示来源未知。

### 从 0.1.x 或 cslee 版本换到 0.2.0

0.2.0 起程序装在 fastpeer 路径下（见“安装位置”），旧安装不会迁移，网关也不会向旧版下发更新。先用 0.1.5 的脚本彻底卸载，再装 0.2.0。卸载会停止服务、断开隧道，远程机器请先准备好其他登录方式。

1. 准备好这台设备的 16 位接入 Token。彻底卸载会删除节点身份，重装后它在网关上是一台新设备：旧条目会显示离线，可在管理页删除，组网 IP 和分组要重新分配。
2. 彻底卸载旧版。macOS 和 Linux：

   ```bash
   curl -fsSL 'https://github.com/leeechsh/fastpeer/releases/download/fastpeer-v0.1.5/install.sh' | bash -s -- --purge
   ```

   Windows 在管理员 PowerShell 中运行：

   ```powershell
   & ([scriptblock]::Create((irm 'https://github.com/leeechsh/fastpeer/releases/download/fastpeer-v0.1.5/install.ps1'))) -Purge
   ```

   脚本调用已安装的旧核心删除系统服务、`/etc/fastp2p`（Windows 为 `C:\ProgramData\fastp2p`）下的配置和节点身份、日志和 `/usr/local/fastp2p`（Windows 为 `C:\Program Files\fastp2p`），再删除托盘、`FastP2P.app`/`FastPeer.app` 和命令行入口。cslee 版本的安装也适用。
3. 确认没有残留。下列路径都应不存在：

   ```bash
   ls -d /usr/local/fastp2p /etc/fastp2p /Library/LaunchDaemons/top.fastp2p.plist /etc/systemd/system/fastp2p-client.service /etc/init.d/fastp2p 2>/dev/null
   ```

   Windows 上 `Get-Service fastp2p` 应报告找不到服务，`C:\Program Files\fastp2p` 和 `C:\ProgramData\fastp2p` 应不存在。旧版创建的用户组 `fastp2p`（Linux）或 `FastP2P Operators`（Windows）不会自动删除；不再需要时用 `sudo groupdel fastp2p` 或 `Remove-LocalGroup 'FastP2P Operators'` 删除。
4. 按上面的“macOS 与 Linux”或“Windows”安装 0.2.0，带上 Token。

### 构建和发布

`build.yml` 支持手动选分支构建，分支构建不发布。发布需推送标签 `fastpeer-vX.Y.Z`，`X.Y.Z` 必须与 `ui/VERSION` 和 `ui/nsgo.yaml` 的 `version` 一致。若 GitHub 未自动启动，在 Actions 里选该标签运行，或执行 `gh workflow run build.yml -R leeechsh/fastpeer --ref "$TAG"`。

每个平台的任务先编译后台程序并测试，再编译界面并用 `ui/scripts/package.py` 打包。所有平台通过后，发布任务上传：

| 文件 | 用途 |
| --- | --- |
| `fastpeer-0.2.0-macos-{arm64,x86_64}.zip` | FastPeer.app，内含后台程序 |
| `fastpeer-0.2.0-windows-x86_64.zip` | 托盘 `fastpeer.exe` 和 `fastp2p.exe` |
| `fastpeer-0.2.0-linux-{x86_64,aarch64}.tar.gz` | 终端界面 `fastpeer` 和静态链接的 `fastp2p` |
| `fastp2p-macos-*`、`fastp2p-linux-static-*`、`fastp2p-windows-x86_64.exe` | 从上面的包里取出的后台程序，供网关推送更新 |
| `install.sh`、`install.ps1` | 写入了本版本摘要的安装脚本 |
| `update.json` | Ed25519 签名的正式版清单，包含五个平台的整包及核心大小、SHA-256 |
| `SHA256SUMS.txt` | 所有文件的摘要 |

域名入口使用经验证的固定版本，发布后单独更新。发布使用独立 Ed25519 私钥。将其 PKCS#8 PEM 配置为 Actions 环境 `fastpeer-release` 的 secret `FASTPEER_RELEASE_SIGNING_KEY`，单独保管备份。公钥须与 `ui/internal/manifest/release.pub` 一致。缺少私钥或公钥不匹配时，发布在创建 Release 前终止。

**配置文件参考**：可查阅仓库中的 `config.example.json`（端口转发）与 `config.socks5.example.json`（SOCKS5 代理）。

### 手动更新和网关更新

**完整安装**使用同一个更新程序处理本机确认与网关通知。Windows、macOS 托盘及 Linux TUI 选择「检查更新」，也可以用 `fastpeer update --check`。安装、确认和回退命令见[三端更新说明](ui/README.md#客户端更新)。已有 0.1.2 及更早的安装需要先用含新更新程序的安装脚本覆盖安装一次。旧版收到网关命令只会替换核心。

网关和更新器各自读取公开 Release 的 `releases/latest/download/update.json`，用内置 Ed25519 公钥验证载荷。本机确认后，提权更新器再次验签、核对目标标签。手动更新只需本机服务、GitHub 下载站和发行 CDN 可用。网关也只能指定正式版标签和任务 ID，不能指定下载地址、校验值、命令、目录或回退版本。更新程序核对整包与独立核心的大小和摘要，检查服务标签、控制 ABI、配置兼容性和界面版本。macOS 会检查应用包签名结构。验证通过才暂停服务并替换应用、更新程序与核心。配置和身份文件不在替换范围内。

系统安装目录内的 `.fastpeer-state` 用于排他锁、临时文件和上一版快照。重启后，本机状态接口须连续 5 秒报告目标版本，并满足原连接意图。手动更新接受已登录、连接中或重连中，明确报错无法通过。网关下发仍要求重新登录。主动断开的设备须保持停止。90 秒内未满足、替换中断或启动失败会触发整套恢复。恢复依赖服务管理器与安装目录可用，恢复失败时保留 `pending` 和备份。断电或更新进程被强杀后，下一次进入更新程序的安装流程会先尝试恢复。更新期间隧道会短暂中断。健康检查不验证任意两台设备间的打洞成功率。

### 公网打洞使用哪个网络出口？

公网 NAT/STUN 探测、TCP 打洞和 UDP/QUIC 对端流量默认按 IPv4、IPv6 分别选出口。共享 UDP 端口按报文选接口，仍可接收局域网数据。网关登录（WSS）、普通应用转发、回环、私网和共享地址段 `100.64.0.0/10` 沿用原有路由。

网关域名同时解析到普通 IPv4 和 `198.18.0.0/15` 时，优先用普通地址。只有后者时，探测沿用系统路由，让 mihomo 等 TUN 程序处理 Fake-IP。若代理不转发 UDP 或改写源端口，探测仍可能失败或测到代理的映射。可把网关域名加入代理的 Fake-IP 排除列表，再对比探测结果。

Windows 通过 IPv4 UDP 向公网发送数据时，用 `IP_UNICAST_IF` 临时选择物理网卡，发送后恢复套接字原设置。客户端跳过解析到 Fake-IP 的 STUN 探测目标。网关解析到 Fake-IP 时，多出口 UDP 探测复用打洞套接字。如果至少两个不同公网出口测得相同端口，且其他有效样本没有冲突，就优先使用这些实测地址和端口。可对照日志中的 `UDP mapping probe` 和 `UDP direct mapping`。

多出口 TCP 打洞会按本轮本地端口的实测结果，将各公网 IPv4 和对应端口一起发送。每个地址最多保留一个首选端口和一个备用端口。双方都支持可选字段 `tcpEgress` 时，稳定映射的拨号优先使用这些组合。旧客户端仍能用原有信令连接。已识别的网关地址和 Fake-IP 不参与公网候选池。

| 平台 | 默认选择 |
| --- | --- |
| macOS | 从该地址族的默认路由选择 Wi-Fi 或以太网接口。 |
| Linux / OpenWrt | 选择主路由表中 metric 最低的可用 WAN 默认路由，支持物理网卡及常见 VLAN、网桥、PPPoE 等三层出口。IPv6 源前缀路由需在该接口上有匹配的本机地址。 |
| Windows | 从已连接的硬件接口中，选择默认路由 metric 与接口 metric 之和最小的出口。 |
| Android 应用 | 分别选择有对应默认路由的非 VPN 网络，优先当前活动网络。独占连接使用 Android 的网络句柄，共享 UDP 报文指定接口。 |

出口变化后，客户端会在当前打洞尝试结束后重新探测 NAT。找不到合适的出口或系统禁止绑定时，该族的公网尝试会失败。此功能不修改系统路由、防火墙或 mihomo 配置。Linux 仅在其他策略表中配置 WAN、Windows 仅有虚拟网卡、或有意让打洞经过 VPN 时，可改用系统路由。

- macOS、Linux/OpenWrt、Windows 可在启动**客户端进程**前设置环境变量 `FASTP2P_UNDERLAY=system`。作为服务运行时，应设置服务进程的环境。
- Android 应用可在接入配置的 `network` 对象中设置 `"UnderlayRouting": "system"`；下次启动生效。使用 Android C SDK 自行嵌入时，可在执行 start/step 的线程调用 `fastp2p_android_set_underlay_network` 指定网络。未调用的宿主沿用系统路由。

## 安装位置

安装时不迁移旧版的目录。从旧版换过来时，请先卸载旧版再安装。

| | macOS | Linux | Windows |
| --- | --- | --- | --- |
| 界面 | `/Applications/FastPeer.app` | `/usr/local/fastpeer/fastpeer` | `C:\Program Files\fastpeer\fastpeer.exe` |
| 后台程序 | `/usr/local/fastpeer/fastp2p` | `/usr/local/fastpeer/fastp2p` | `C:\Program Files\fastpeer\fastp2p.exe` |
| 配置 | `/etc/fastpeer/config.conf` | `/etc/fastpeer/config.conf` | `C:\ProgramData\fastpeer\` |
| 服务 | launchd `top.fastpeer` | systemd `fastpeer.service`，或 `/etc/init.d/fastpeer` | Windows 服务 `fastpeer` |
| 控制套接字 | `/private/var/fastpeer/control.sock` | `/var/run/fastpeer-control.sock` | `C:\Program Files\fastpeer\control.sock` |
| 日志 | `/tmp/fastpeer/fastp2p.log` | `/tmp/fastpeer/fastp2p.log` | `%SystemRoot%\Temp\fastpeer\fastp2p.log` |

## 查看日志

| 平台 | 实时日志命令 | 
| ----- | ----- | 
| **Linux** | `sudo tail -f /tmp/fastpeer/fastp2p.log` | 
| **Windows (PowerShell)** | `Get-Content "$env:SystemRoot\Temp\fastpeer\fastp2p.log" -Wait` | 
| **Android** | `tail -f /data/user/0/top.fastp2p.cclient/cache/fastp2p/fastp2p.log` | 
| **macOS** | `sudo tail -f /tmp/fastpeer/fastp2p.log` | 

## SD-WAN

SD-WAN 通过虚拟网卡（Linux 下为 TUN 接口 `fastp2p0`）在 FastP2P 的 QUIC 隧道中传输 IPv4 流量，只要两端具备到网关及对端的 IPv6 路径即可组建 IPv4 虚拟局域网。默认虚拟网段为 `10.3.2.0/24`，每个节点手动分配唯一虚拟地址；两端使用同一 FastP2P 账号下的节点名，并在各自配置中列出对端。

### 平台依赖与权限

| 平台 | 依赖与说明 | 
| ----- | ----- | 
| **Linux** | 需要 `root` 权限及内核 `tun` 模块，支持共享子网。安装脚本会自动检测依赖与 TUN 创建权限，缺失时提示并退出。 | 
| **Windows (x86_64)** | 单文件 EXE 已内置官方签名的 Wintun 驱动；安装为 Windows 服务后，可在网关控制台将设备加入 SD-WAN 并分配虚拟 IPv4。 | 
| **Android** | 已获取 `root`（`su`）权限时直接使用内核 `tun` 模块；无 `root` 权限时自动调用系统 VPN 接口。 |
| **macOS** | 使用系统内置 `utun`（自动分配空闲 `utunN`），需要 `root` 权限以创建虚拟网卡并配置 IP / 路由，无需额外驱动。 | 

### 子网路由

* `LocalRoutes` 用于声明本机负责转发的子网，所声明网段必须从本机可达。

* TUN 接口支持单播 IPv4，仅安装配置中指定的对端地址及子网路由。

* 使用 IPv6 直连时，需放行对端访问本节点的 UDP 业务端口。

* 若流量经中继转发，中继节点也必须运行支持 SD-WAN 的客户端。

* **转发与 SNAT**：配置了 `LocalRoutes` 时，Linux 会自动开启 `net.ipv4.ip_forward=1` 并优先通过 `iptables`（兼容 `iptables-legacy` 与 `iptables-nft`）或 `nftables` 自动配置转发放行与 SNAT（客户端停止时自动清理规则，不回滚 `ip_forward`）；macOS 会自动设置 `net.inet.ip.forwarding=1`（不回滚）并通过内置 `com.apple/fastp2p` PF 子 anchor + `pfctl -E/-X` 自动配置 SNAT（客户端停止时自动清空规则并释放 PF 引用计数；若切换 Wi-Fi/有线导致出接口变化，重启或重新下发 SD-WAN 即可刷新）。

* **自检与降级**：可执行 `fastp2p --check-sdwan` 检查本机 TUN 与权限依赖。若启动时 SD-WAN 初始化失败，客户端会记录详细错误并降级继续运行端口转发 / SOCKS5；对瞬时故障会自动按 30 s → 600 s 退避重试。

## 业务端口与公网映射

* **OpenWrt fw4** 支持按来源 IPv4 临时放行当前业务监听端口。默认由管理员配置 WAN 入站规则。若要交给客户端管理，可在 OpenWrt 的 procd 服务脚本中、`procd_close_instance` 之前添加 `procd_set_param env FASTP2P_FW4_SOURCES=192.0.2.10,198.51.100.20`，将示例地址替换为可信对端的实际公网出口，重启服务生效。最多填写 16 个逗号分隔的 IPv4 地址，不支持网段或通配符。共享公网出口下的其他设备也能到达该端口。

  客户端仅在标准 `inet fw4 input_wan` 链的 `jump reject_from_wan` 前加入规则，保留前面的管理策略。仅放行 TCP 和已启用的 UDP 监听，不放行动态打洞端口。每 30 秒检查并续期，正常停止时清理，异常退出后来源集合最多 90 秒过期。不会改写 UCI。自定义区域或规则布局不匹配时请自行配置防火墙。

* **端口选择**：客户端在 `1024–9999` 范围内按设备身份选择可用端口，TCP 与 UDP 共用同一端口号，IPv4 与 IPv6 同样共用该端口。

* **冲突回退**：若指定端口已被占用或被系统保留，客户端会在 `1024–9999` 中重新挑选一个 TCP/UDP 均可用的端口并上报网关；下次启动仍优先尝试原配置端口。若指定端口仅能绑定 TCP，设备详情会显示 TCP，QUIC 则改走打洞建链。

* **公网 IPv4 映射**：当路由器 WAN 地址与客户端探测到的公网 IPv4 一致时，设备详情的「公网 IPv4 映射」会展示当前租约对应的外部 TCP/UDP 端口并随租约更新（实际入站可达性仍取决于防火墙策略）。

## NAT 等级的来源与显示

控制台展示的 UDP 与 TCP NAT 等级是两套独立结论，**请勿混读**：

| 列 | 字段 | 判定依据 | 
| ----- | ----- | ----- | 
| `UDP` | `natLevel` (0–7) | 映射探测 + 公共 / 自建 STUN 过滤探测 | 
| `TCP` | `tcpNatLevel` (1–4) | 映射探测 + **回调 SYN** 过滤探测 | 

### UDP：`natLevel` 取值说明

| 值 | 含义 | 
| ----- | ----- | 
| `1` / `2` / `3` | 全锥 / 地址受限 / 端口受限（仅在过滤探测有明确证据时给出） | 
| `4` | 对称 NAT（映射随目标变化，过滤探测已无意义） | 
| `5` | 锥形 NAT，但过滤策略无法判定（不猜测） | 
| `6` | **无 NAT**：STUN 返回的映射地址与本机地址一致 | 
| `7` | 无 NAT 但入站过滤全丢（对称 UDP 防火墙） | 
| `0` | 未测得 | 

### TCP：`tcpNatLevel` 取值与回调原理

| 值 | 含义 | 
| ----- | ----- | 
| `1` | 两次回调均通（无外部过滤） | 
| `2` | 仅同 IP 新端口回调通（地址受限） | 
| `3` | 两次回调均不通（端口受限） | 
| `4` | 映射对称（随目标变化） | 

由于 STUN 的 `CHANGE-REQUEST` 不适用于 TCP，FastP2P 采用真实回调 SYN 探测：客户端使用**同一本地端口**先拨出建立映射并保持监听，再由探测服务器分别从**同 IP 的另一端口**与**另一个公网 IP**回连，根据握手结果判定过滤等级（配置项 `network.TCPNatProbe`，例如 `"stun.fastp2p.top:3479"`）。

* 探测尚未完成时该列留空，控制台回退显示映射语义（`映射稳定` / `映射随目标`），不会谎报等级。

* 当 UDP 或 TCP 过滤探测刷新后仍无结论时，客户端会立即清除该协议的旧过滤等级，并在 30 秒后重试。

## 开源许可

详见仓库根目录的 [LICENSE](LICENSE) 文件。
