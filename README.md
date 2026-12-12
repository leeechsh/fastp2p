# FastP2P C Client · cslee

**English** · [简体中文](README.zh-CN.md)

The desktop tray and the Linux terminal UI are called **FastPeer**. The background service program is still `fastp2p`; everything it installs lives under `fastpeer` names (see [Installed files](#installed-files)).

This fork is based on [windows0041/fastp2p](https://github.com/windows0041/fastp2p) and connects to `fastpeer.cslee.cc:27183` by default. Packages embed only the gateway address and the public CA. You need a 16-digit access token for this gateway; keep it private. The self-hosted gateway has no relay, so if a direct connection fails, no traffic can flow between those two peers.

[Download](https://github.com/leeechsh/fastp2p/releases/latest) · [Builds](https://github.com/leeechsh/fastp2p/actions/workflows/build.yml)

The project is based on [OpenP2P](https://github.com/openp2p-cn/openp2p). The C port learned from the design of [EasyTier](https://github.com/EasyTier/EasyTier) and other open-source projects.

It draws on published CGNAT research and patents to study and test NAT4 hole punching on real networks. **This project is for learning about computer networking only.** Pull requests and discussion are welcome.

> **QQ group**: `1130016201`

## Features

- **Transports and forwarding**: WSS signaling, QUIC over UDP hole punching, TCP hole punching, automatic relay fallback, TCP/UDP port forwarding and a SOCKS5 proxy.
- **End-to-end encryption**: tunnel frames use AES-256-GCM. The initiator creates a 256-bit session key and sends it to the peer through the gateway's TLS channel. Each direction derives its own key, and the receiver keeps a replay window.
- **NAT and CGNAT traversal on real networks**: IPv4/IPv6 dual stack, separate mapping and filtering probes for UDP and TCP, sampling and comb sweeps across multiple CGNAT egresses, birthday-paradox and stepped cross punching for symmetric NAT (NAT4), and compensation for background port drift.
- **Desktop and server builds**: releases provide the tray app for macOS (arm64, x86_64) and Windows x86_64, and the terminal UI for Linux x86_64 and aarch64, each bundled with the matching service. Android, OpenWrt and other architectures can still be built from source but are no longer released. For the C SDK, see `include/fastp2p.h` and `examples/embed.c`.

## Tray and terminal UI

The [Go + NSGo UI](ui/README.md) sets the server and token, connects and disconnects, and shows the link state of peers visible from this device. It is a tray app on macOS and Windows and a terminal UI on Linux.

The service runs as root or LocalSystem; the UI runs as a normal user.

- **Linux**: any local user can view status. Connecting, disconnecting and changing settings need root or membership of the `fastpeer` group.
- **Windows**: as with Tailscale, the first account to open the tray from the local desktop becomes the owner and can operate the client without UAC. Other accounts can only view. Elevated administrators and members of the local `FastPeer Operators` group can always operate it. See [Windows tray permissions](ui/README.md#windows-托盘权限).

## Install

### macOS and Linux

Run the command for your system. The script asks for the token without echoing it; leave it empty to set it later in the UI. Replace the trailing `bash` with `bash -s -- --dry-run` to only download and verify, without asking for administrator rights.

```bash
# macOS 13+ (Apple Silicon or Intel): installs /Applications/FastPeer.app and the service, then opens the tray
curl -fsSL 'https://fastpeer.cslee.cc/macos/install' | bash
```

```bash
# Linux (x86_64 or aarch64, systemd required): installs fastpeer and the service
curl -fsSL 'https://fastpeer.cslee.cc/linux/install' | bash
```

You can also pass the token directly. Replace the placeholder with your 16 digits. Command-line arguments may be recorded in shell history and the process list.

```bash
curl -fsSL 'https://fastpeer.cslee.cc/macos/install' | bash -s -- --token '<16-digit token>'
```

Both entry points serve the same script (`install.sh` in the release). It downloads the UI package for your OS and architecture, checks it against the SHA-256 written into the script, and installs it with sudo. It registers the service, keeps any existing configuration and node identity, and saves and connects with the token if one is given. It needs Bash, curl, sudo, and shasum or sha256sum. macOS also needs unzip; Linux also needs tar, iproute2 and TUN support. For more options, see [One-line install](ui/README.md#一键安装).

After the client signs in, assign it an overlay IP on the gateway. To uninstall and keep the configuration, add `--uninstall` to the install command. Add `--purge` to delete the configuration as well.

### Windows

Open PowerShell as administrator and run:

```powershell
& ([scriptblock]::Create((irm 'https://fastpeer.cslee.cc/windows/install'))) -Token '<16-digit token>'
```

The script (`install.ps1` in the release) downloads `fastpeer-<version>-windows-x86_64.zip`, checks its SHA-256, installs to `C:\Program Files\fastpeer`, installs the service with the token, and opens the tray as the current user. Without `-Token` it asks for one; leave it empty to install only the service and enter the token later in the tray's settings. The programs are not code-signed, so Windows may warn that the publisher is unknown.

## Build and release

`build.yml` can be run by hand on any branch; branch builds publish nothing. To publish, push a tag `fastpeer-vX.Y.Z`, where `X.Y.Z` must equal `ui/VERSION` and the `version` in `ui/nsgo.yaml`. If GitHub does not start the run, start it from Actions or run `gh workflow run build.yml -R leeechsh/fastp2p --ref "$TAG"`. Older releases used `fastp2p-client-v2.0.204-cslee.N`; those tags still sort before every `fastpeer-v` tag.

Pushing to `main` does not start CI. Run the workflow on `main` by hand and let it pass before tagging, so that problems such as Windows-only test failures show up before a release.

Each platform job builds and tests the service, then builds the UI and packages it with `ui/scripts/package.py`. When every platform passes, the release job uploads:

| File | Contents |
| --- | --- |
| `fastpeer-<version>-macos-{arm64,x86_64}.zip` | FastPeer.app with the service inside |
| `fastpeer-<version>-windows-x86_64.zip` | Tray `fastpeer.exe` and service `fastp2p.exe` |
| `fastpeer-<version>-linux-{x86_64,aarch64}.tar.gz` | Terminal UI `fastpeer` and a statically linked `fastp2p` |
| `fastp2p-macos-*`, `fastp2p-linux-static-*`, `fastp2p-windows-x86_64.exe` | The service binaries from the packages above, for gateway-driven updates |
| `install.sh`, `install.ps1` | Install scripts with this release's digests written in |
| `update.json` | Ed25519-signed stable index with package and core sizes and SHA-256 digests for all five targets |
| `SHA256SUMS.txt` | Digests of all files |

The install URLs on the gateway domain serve a verified, pinned release and are updated separately after each release. The publisher requires an Ed25519 PKCS#8 PEM in the `fastpeer-release` Actions environment secret `FASTPEER_RELEASE_SIGNING_KEY`. Its public key must match `ui/internal/manifest/release.pub`. Back up the private key separately. A missing or mismatched key stops publication before a release is created.

**Example configuration**: `config.example.json` (port forwarding) and `config.socks5.example.json` (SOCKS5 proxy).

## Updates

### Manual and gateway-driven updates

A **full install** uses one updater for both local checks and gateway notices. Choose "Check for updates" in the Windows or macOS tray or the Linux TUI, or run `fastpeer update --check`. For install, confirm and rollback commands, see [Client updates](ui/README.md#客户端更新). Installs from 0.1.2 or earlier must first be reinstalled once with an install script that includes the new updater. Older versions only replace the core when the gateway asks them to update.

Both the gateway and the updater fetch `releases/latest/download/update.json` from the public GitHub repository. Each verifies the payload with its embedded Ed25519 release key. The privileged updater repeats verification after confirmation. This works without GitHub API credentials or a gateway session. The gateway can only name a release tag and a job ID; it cannot supply a download URL, digest, command, directory or rollback version. The updater checks the size and digest of both the package and the standalone core, and verifies the service tag, control ABI, configuration compatibility and UI version. On macOS it also checks the app bundle's signature structure. Only after all checks pass does it pause the service and replace the app, the updater and the core. Configuration and identity files are never replaced.

`.fastpeer-state` in the system install directory holds the exclusive lock, temporary files and a snapshot of the previous version. After a restart, the local status interface must report the target version for 5 consecutive seconds and match the previous connection intent: a manually updated device may be online, connecting or reconnecting. A gateway order requires the device to sign in again. A deliberately disconnected device stays stopped. Explicit local errors fail the health check. If that does not happen within 90 seconds, or the replacement is interrupted, or the service fails to start, the whole set is restored. Recovery needs the service manager and install directory to be usable; if it fails, `pending` and the backup are kept. After a power loss or a killed update, the next run of the updater's install flow tries to recover first. Tunnels drop briefly during an update. The health check does not test whether hole punching works between any two devices.

### Older core-only clients

The following describes older clients using the GitHub API. Current FastPeer builds require the signed full-package updater for a gateway order.

Release builds of the CLI accept an upgrade notice from the gateway after an administrator selects the device on the gateway's "Client updates" page and allows a restart. The client then queries the [latest release of this repository](https://github.com/leeechsh/fastp2p/releases/latest) itself, and accepts it only if its tag matches the notice exactly and is newer than the current tag. Run `fastp2p --release-tag` to see the full tag. Local builds report `development` and refuse remote updates. To disable this, set `FASTP2P_DISABLE_GITHUB_UPDATE=1` in the service environment and restart the service.

Because the client only accepts the release marked Latest, a client can only be updated to the current Latest release.

- Supported on macOS arm64 and x86_64, Linux x86_64 and aarch64, and Windows x64 installed as a service. Without the full-package updater, a gateway update replaces only the service binary. Releases no longer include armv7, riscv64, mips64el and similar platforms, and the gateway page shows that the latest release has no file for them. Android and the embedded SDK ignore update notices.
- The client reaches the GitHub API, GitHub downloads and the release CDN through the public TLS trust chain; the gateway does not download anything for it. Linux needs the system CA certificates. The update is refused if the network is restricted, the API is rate-limited, or no matching file is found. Each client downloads at most one file at a time, with a 60-second cooldown after each attempt.
- Before installing, the client checks the file size and SHA-256 from the GitHub API, and rejects extra download URLs, digests, scripts and downgrades. After the file passes, the client runs its `--release-tag` to confirm the target version. Verification relies on GitHub release permissions and the build workflow; there is no separate offline signing key.
- Tunnels drop briefly during the replacement; the configuration and identity are kept. macOS and Linux use the core's start-up trial and recovery. On Windows, the service update helper replaces the binary and checks that it starts. Whether an older version can roll back a failed start depends on that version.
- Tagged builds in GitHub Actions write the version in automatically. The release script extracts the service binary from a fixed path in each UI package, attaches it to the release under its original name, and checks that every file contains the target tag.

## Which network interface does hole punching use?

By default, public NAT/STUN probes, TCP hole punching and UDP/QUIC peer traffic pick an outbound interface separately for IPv4 and IPv6. The shared UDP port picks the interface per packet and still receives LAN traffic. Gateway sign-in (WSS), normal application forwarding, loopback, private ranges and the shared range `100.64.0.0/10` keep the system routes.

When the gateway domain resolves to both a normal IPv4 address and an address in `198.18.0.0/15`, the normal address is preferred. If only the latter exists, probes follow the system routes so that TUN programs such as mihomo can handle the fake IP. If the proxy does not forward UDP or rewrites source ports, probes may still fail or measure the proxy's mapping. Add the gateway domain to the proxy's fake-IP exclusion list and compare the results.

On Windows, IPv4 UDP sends to public peers temporarily select the physical adapter with `IP_UNICAST_IF` and then restore the socket's previous setting. The client ignores synthetic STUN destinations. When the gateway resolves to a fake IP, multi-egress UDP probing uses the punch socket itself. If at least two distinct public exits agree on the port and no valid sample conflicts, those endpoints take priority over the proxy mapping. Check `UDP mapping probe` and `UDP direct mapping` in the log to compare them.

For TCP hole punching over multiple egresses, the client sends each public IPv4 address together with the ports measured for this round's local port. Each address keeps at most one preferred and one fallback port. When both sides support the optional `tcpEgress` field, dialing a stable mapping tries these pairs first. Older clients still connect with the original signaling. Known gateway addresses and fake IPs are excluded from the public candidate pool.

| Platform | Default choice |
| --- | --- |
| macOS | The Wi-Fi or Ethernet interface of that address family's default route. |
| Linux / OpenWrt | The usable WAN default route with the lowest metric in the main table. Physical NICs and common layer-3 egresses such as VLANs, bridges and PPPoE are supported. IPv6 source-prefix routes need a matching local address on that interface. |
| Windows | Among connected hardware interfaces, the one with the lowest sum of default-route metric and interface metric. |
| Android app | For each family, a non-VPN network with a default route, preferring the active network. Exclusive connections use Android network handles; shared UDP packets specify the interface. |

When the egress changes, the client probes NAT again after the current punching attempt ends. If no suitable egress exists or the system forbids binding, public attempts for that family fail. This feature does not change system routes, firewall rules or mihomo configuration. If Linux has the WAN only in another policy table, Windows has only virtual adapters, or you want punching to go through a VPN, use the system routes instead:

- On macOS, Linux/OpenWrt and Windows, set `FASTP2P_UNDERLAY=system` before starting the **client process**. When it runs as a service, set it in the service's environment.
- In the Android app, set `"UnderlayRouting": "system"` in the `network` object of the access configuration; it takes effect at the next start. When embedding the Android C SDK, call `fastp2p_android_set_underlay_network` on the thread that runs start/step to choose a network. Hosts that do not call it use the system routes.

## Installed files

These installs do not migrate older layouts. Install over an older version only after uninstalling it.

| | macOS | Linux | Windows |
| --- | --- | --- | --- |
| Interface | `/Applications/FastPeer.app` | `/usr/local/fastpeer/fastpeer` | `C:\Program Files\fastpeer\fastpeer.exe` |
| Service program | `/usr/local/fastpeer/fastp2p` | `/usr/local/fastpeer/fastp2p` | `C:\Program Files\fastpeer\fastp2p.exe` |
| Configuration | `/etc/fastpeer/config.conf` | `/etc/fastpeer/config.conf` | `C:\ProgramData\fastpeer\` |
| Service | launchd `top.fastpeer` | systemd `fastpeer.service`, or `/etc/init.d/fastpeer` | Windows service `fastpeer` |
| Control socket | `/private/var/fastpeer/control.sock` | `/var/run/fastpeer-control.sock` | `C:\Program Files\fastpeer\control.sock` |
| Log | `/tmp/fastpeer/fastp2p.log` | `/tmp/fastpeer/fastp2p.log` | `%SystemRoot%\Temp\fastpeer\fastp2p.log` |

## Logs

| Platform | Follow the log |
| --- | --- |
| **Linux** | `sudo tail -f /tmp/fastpeer/fastp2p.log` |
| **Windows (PowerShell)** | `Get-Content "$env:SystemRoot\Temp\fastpeer\fastp2p.log" -Wait` |
| **Android** | `tail -f /data/user/0/top.fastp2p.cclient/cache/fastp2p/fastp2p.log` |
| **macOS** | `sudo tail -f /tmp/fastpeer/fastp2p.log` |

## SD-WAN

SD-WAN carries IPv4 traffic through FastP2P's QUIC tunnels over a virtual adapter (the TUN interface `fastp2p0` on Linux). As long as both ends have an IPv6 path to the gateway and to each other, they can form an IPv4 virtual LAN. The default overlay range is `10.3.2.0/24`, and each node is given a unique address by hand. Both ends use node names under the same FastP2P account and list each other in their configuration.

### Platform requirements

| Platform | Requirements |
| --- | --- |
| **Linux** | Root and the kernel `tun` module; shared subnets are supported. The install script checks the dependencies and the right to create a TUN device, and exits with a message if something is missing. |
| **Windows (x86_64)** | The single EXE includes the officially signed Wintun driver. After installing as a Windows service, add the device to SD-WAN and assign its IPv4 address in the gateway console. |
| **Android** | With root (`su`), the kernel `tun` module is used directly. Without root, the system VPN API is used. |
| **macOS** | Uses the built-in `utun` (a free `utunN` is picked automatically). Root is needed to create the adapter and set addresses and routes; no extra driver is required. |

### Subnet routes

- `LocalRoutes` declares the subnets this node forwards. They must be reachable from this node.
- The TUN interface carries unicast IPv4 and installs only the peer addresses and subnet routes in the configuration.
- For direct IPv6 connections, allow the peer to reach this node's UDP service port.
- If traffic goes through a relay, the relay node must also run a client with SD-WAN support.
- **Forwarding and SNAT**: when `LocalRoutes` is set, Linux turns on `net.ipv4.ip_forward=1` and sets up forwarding and SNAT through `iptables` (both `iptables-legacy` and `iptables-nft`) or `nftables`. The rules are removed when the client stops; `ip_forward` is left on. macOS sets `net.inet.ip.forwarding=1` (left on) and sets up SNAT in the built-in `com.apple/fastp2p` PF sub-anchor with `pfctl -E/-X`. The rules are cleared and the PF reference released when the client stops. If switching between Wi-Fi and Ethernet changes the outbound interface, restart the client or push SD-WAN again to refresh.
- **Self-check and fallback**: run `fastp2p --check-sdwan` to check TUN and permissions on this device. If SD-WAN fails to start, the client logs the error and keeps running port forwarding and SOCKS5. Transient failures are retried with a backoff from 30 s to 600 s.

## Service port and public mapping

- **OpenWrt fw4** can open the current service port temporarily for specific source IPv4 addresses. By default the administrator configures the WAN inbound rules. To let the client manage it, add `procd_set_param env FASTP2P_FW4_SOURCES=192.0.2.10,198.51.100.20` to the OpenWrt procd service script before `procd_close_instance`, replacing the example addresses with the real public egress addresses of trusted peers, and restart the service. Up to 16 comma-separated IPv4 addresses are allowed; ranges and wildcards are not. Other devices behind the same public egress can also reach the port.

  The client only inserts its rule before `jump reject_from_wan` in the standard `inet fw4 input_wan` chain, keeping the management rules above it. It opens only the TCP listener and the enabled UDP listener, not the dynamic punching ports. It checks and renews every 30 seconds and cleans up on a normal stop; after a crash the source set expires within 90 seconds. UCI is never changed. If your zones or rules differ from the standard layout, configure the firewall yourself.
- **Port selection**: the client picks a free port in `1024–9999` based on the device identity. TCP and UDP use the same port number, and so do IPv4 and IPv6.
- **Conflict fallback**: if the configured port is in use or reserved, the client picks another port in `1024–9999` that is free for both TCP and UDP and reports it to the gateway. The next start tries the configured port first again. If the configured port can only be bound for TCP, the device details show TCP and QUIC uses hole punching instead.
- **Public IPv4 mapping**: when the router's WAN address equals the public IPv4 the client detected, the device details show the external TCP/UDP ports of the current lease under "Public IPv4 mapping" and update them with the lease. Whether inbound traffic actually arrives still depends on the firewall.

## NAT types and how they are shown

The console shows separate UDP and TCP NAT types. **Do not read one as the other.**

| Column | Field | Based on |
| --- | --- | --- |
| `UDP` | `natLevel` (0–7) | Mapping probe plus public or self-hosted STUN filtering probe |
| `TCP` | `tcpNatLevel` (1–4) | Mapping probe plus **call-back SYN** filtering probe |

### UDP: `natLevel` values

| Value | Meaning |
| --- | --- |
| `1` / `2` / `3` | Full cone / address-restricted / port-restricted (only when the filtering probe gives clear evidence) |
| `4` | Symmetric NAT (the mapping changes with the destination, so filtering is not probed) |
| `5` | Cone NAT whose filtering could not be determined (no guess is made) |
| `6` | **No NAT**: the address STUN reports equals the local address |
| `7` | No NAT, but all unsolicited inbound traffic is dropped (symmetric UDP firewall) |
| `0` | Not measured |

### TCP: `tcpNatLevel` values and the call-back probe

| Value | Meaning |
| --- | --- |
| `1` | Both call-backs succeed (no external filtering) |
| `2` | Only the call-back from a new port on the same IP succeeds (address-restricted) |
| `3` | Neither call-back succeeds (port-restricted) |
| `4` | Symmetric mapping (changes with the destination) |

STUN's `CHANGE-REQUEST` does not work for TCP, so FastP2P uses real call-back SYNs. The client dials out from **one local port** to create a mapping and keeps listening on it. The probe server then calls back from **another port on the same IP** and from **another public IP**, and the handshake results give the filtering type. The server is set with `network.TCPNatProbe`, for example `"stun.fastp2p.top:3479"`.

- Until the probe finishes, the column stays empty and the console shows the mapping behavior instead ("stable mapping" or "mapping varies with destination"). It never reports a type it has not measured.
- If a UDP or TCP filtering probe ends without a result, the client clears that protocol's previous filtering type at once and retries after 30 seconds.

## License

MIT. See [LICENSE](LICENSE).
