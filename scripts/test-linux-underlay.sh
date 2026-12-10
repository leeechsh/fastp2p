#!/usr/bin/env bash
# Run as an ordinary user with user namespaces, iproute2 and Python 3.
# Both links terminate inside the test. No host routes or firewall changes.
set -euo pipefail
if [[ ${1:-} != --inside ]]; then
  exec unshare --user --map-root-user --mount --net "$0" --inside "$(realpath "$1")"
fi
testbin=$2
mount --make-rprivate /
mount -t sysfs sysfs /sys
ip link set lo up
# Even a /0 on a software-only Ethernet-shaped tunnel must be ignored.
ip link add vpn0 type dummy
ip link set vpn0 up
ip route add default dev vpn0
ip -6 route add default dev vpn0
"$testbin" --offline
ip link del vpn0
tmp=$(mktemp -d)
children=()
cleanup() {
  for p in "${children[@]}"; do kill "$p" 2>/dev/null || true; done
  rm -rf "$tmp"
}
trap cleanup EXIT
for role in wan tun; do
  unshare --net sleep 60 & pid=$!
  children+=("$pid")
  until [[ $(readlink "/proc/$pid/ns/net") != "$(readlink /proc/self/ns/net)" ]]; do sleep 0.01; done
  ip link add "$role" type veth peer name "p$role"
  ip link set "p$role" netns "$pid"
  n=1; mark=W
  if [[ $role = tun ]]; then n=2; mark=T; fi
  ip link set "$role" up
  ip addr add "10.42.$n.1/24" dev "$role"
  ip -6 addr add "fd42:$n::1/64" dev "$role" nodad
  ns=(nsenter -t "$pid" -n)
  "${ns[@]}" ip link set lo up
  "${ns[@]}" ip link set "p$role" up
  "${ns[@]}" ip addr add "10.42.$n.2/24" dev "p$role"
  "${ns[@]}" ip -6 addr add "fd42:$n::2/64" dev "p$role" nodad
  "${ns[@]}" ip addr add 192.0.2.7/32 dev lo
  "${ns[@]}" ip -6 addr add 2001:db8:2::7/128 dev lo nodad
  if [[ $role = wan ]]; then
    ip route add default via 10.42.1.2
    ip -6 route add default via fd42:1::2
  else
    ip route add 128.0.0.0/1 via 10.42.2.2
    ip -6 route add 2000::/3 via fd42:2::2
  fi
  "${ns[@]}" python3 - "$mark" "$tmp/$role" <<'PY' &
import selectors, socket, sys
sel = selectors.DefaultSelector()
for af, ip in ((socket.AF_INET, '192.0.2.7'), (socket.AF_INET6, '2001:db8:2::7')):
    for typ in (socket.SOCK_STREAM, socket.SOCK_DGRAM):
        s = socket.socket(af, typ)
        s.bind((ip, 44041))
        if typ == socket.SOCK_STREAM: s.listen()
        sel.register(s, selectors.EVENT_READ, typ)
open(sys.argv[2], 'w').close()
while True:
    for key, _ in sel.select():
        s = key.fileobj
        if key.data == socket.SOCK_STREAM:
            conn, _ = s.accept()
            with conn:
                if conn.recv(1): conn.sendall(sys.argv[1].encode())
        else:
            _, addr = s.recvfrom(1)
            s.sendto(sys.argv[1].encode(), addr)
PY
  children+=("$!")
  for i in {1..100}; do [[ ! -e $tmp/$role ]] || break; sleep 0.02; done
  test -e "$tmp/$role"
done
# Asymmetric arrival via WAN is expected even though a generic route uses TUN.
for k in all wan tun; do echo 0 > "/proc/sys/net/ipv4/conf/$k/rp_filter"; done
timeout 10 "$testbin" --echo
FASTP2P_UNDERLAY=system timeout 10 "$testbin" --echo
# Model Linux TUNs that use a separate policy routing table and a /0.
ip route del 128.0.0.0/1
ip -6 route del 2000::/3
ip route add table 2022 default via 10.42.2.2 dev tun
ip -6 route add table 2022 default via fd42:2::2 dev tun
ip rule add pref 10000 lookup 2022
ip -6 rule add pref 10000 lookup 2022
timeout 10 "$testbin" --echo
FASTP2P_UNDERLAY=system timeout 10 "$testbin" --echo
# A delegated prefix without a matching local address is not a WAN source.
ip -6 route del default via fd42:1::2
ip -6 route add default from fd42:1::/64 via fd42:1::2
"$testbin" | grep -E '^IPv6 interface [1-9]'
ip -6 route del default from fd42:1::/64 via fd42:1::2
ip -6 route add default from fd42:9::/64 via fd42:1::2
"$testbin" | grep -F 'IPv6 interface 0,'
# The same long-running process must discard its old cached WAN.
"$testbin" --watch "$tmp/watch" tun & watcher=$!
children+=("$watcher")
for i in {1..100}; do [[ ! -e $tmp/watch ]] || break; sleep 0.02; done
test -e "$tmp/watch"
ip route replace default via 10.42.2.2 dev tun
wait "$watcher"
