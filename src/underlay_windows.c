#include "underlay_internal.h"
#include <iphlpapi.h>
#include <mswsock.h>
#include <limits.h>

unsigned fp_default_route_index(int family) {
    PMIB_IPFORWARD_TABLE2 table = NULL;
    if (GetIpForwardTable2((ADDRESS_FAMILY)family, &table) != NO_ERROR) return 0;
    unsigned best_index = 0;
    uint64_t best_cost = UINT64_MAX;
    for (ULONG i = 0; i < table->NumEntries; ++i) {
        const MIB_IPFORWARD_ROW2 *r = &table->Table[i];
        if (r->DestinationPrefix.PrefixLength || r->Loopback || !r->ValidLifetime) continue;
        MIB_IF_ROW2 iface = {0};
        iface.InterfaceLuid = r->InterfaceLuid;
        if (GetIfEntry2(&iface) != NO_ERROR || iface.OperStatus != IfOperStatusUp ||
            !iface.InterfaceAndOperStatusFlags.HardwareInterface) continue;
        MIB_IPINTERFACE_ROW ip;
        InitializeIpInterfaceEntry(&ip);
        ip.InterfaceLuid = r->InterfaceLuid;
        ip.Family = (ADDRESS_FAMILY)family;
        if (GetIpInterfaceEntry(&ip) != NO_ERROR || !ip.Connected) continue;
        uint64_t cost = (uint64_t)ip.Metric + r->Metric;
        if (cost < best_cost || (cost == best_cost && r->InterfaceIndex < best_index)) {
            best_cost = cost;
            best_index = r->InterfaceIndex;
        }
    }
    FreeMibTable(table);
    return best_index;
}

op_ssize fp_windows_send_from(op_socket fd, const void *data, size_t size, int flags,
                              const struct sockaddr *peer, op_socklen len, unsigned index) {
    if (size > INT_MAX) { errno = EMSGSIZE; return -1; }
    int v6 = peer->sa_family == AF_INET6;
    WSABUF buf = {.buf = (char *)data, .len = (ULONG)size};
    union {
        WSACMSGHDR align;
        char v4[WSA_CMSG_SPACE(sizeof(IN_PKTINFO))];
        char v6[WSA_CMSG_SPACE(sizeof(IN6_PKTINFO))];
    } control = {0};
    WSAMSG msg = {.name = (SOCKADDR *)peer, .namelen = len, .lpBuffers = &buf, .dwBufferCount = 1};
    size_t n = v6 ? sizeof(IN6_PKTINFO) : sizeof(IN_PKTINFO);
    msg.Control.buf = (char *)&control;
    msg.Control.len = (ULONG)WSA_CMSG_SPACE(n);
    WSACMSGHDR *c = WSA_CMSG_FIRSTHDR(&msg);
    c->cmsg_level = v6 ? IPPROTO_IPV6 : IPPROTO_IP;
    c->cmsg_type = v6 ? IPV6_PKTINFO : IP_PKTINFO;
    c->cmsg_len = WSA_CMSG_LEN(n);
    if (v6) {
        IN6_PKTINFO info = {.ipi6_ifindex = index};
        memcpy(WSA_CMSG_DATA(c), &info, sizeof(info));
    } else {
        IN_PKTINFO info = {.ipi_ifindex = index};
        memcpy(WSA_CMSG_DATA(c), &info, sizeof(info));
    }
    DWORD sent = 0;
    return WSASendMsg((SOCKET)fd, &msg, flags, &sent, NULL, NULL) == 0 ?
        (op_ssize)sent : op_winsock_error();
}
