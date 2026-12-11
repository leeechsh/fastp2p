/* Exercise Darwin socket options without transmitting to public peers. */
#define __APPLE_USE_RFC_3542
#include "platform.h"
#include <ifaddrs.h>
static ssize_t capture_sendmsg(int fd, const struct msghdr *msg, int flags);
#define sendmsg capture_sendmsg
#include "underlay.c"
#undef sendmsg
#include <assert.h>
#include <stdio.h>

/* Inspect the real control message for a documentation-range destination
 * without putting a packet on the wire. Loopback cases use the kernel. */
static unsigned capture_index;
static int captured;
static ssize_t capture_sendmsg(int fd, const struct msghdr *msg, int flags) {
    if (!capture_index) return sendmsg(fd, msg, flags);
    const struct sockaddr *dst = msg->msg_name;
    struct cmsghdr *cmsg = CMSG_FIRSTHDR(msg);
    assert(cmsg && public_peer(dst, msg->msg_namelen));
    if (dst->sa_family == AF_INET) {
        assert(cmsg->cmsg_level == IPPROTO_IP && cmsg->cmsg_type == IP_PKTINFO);
        struct in_pktinfo info;
        assert(cmsg->cmsg_len == CMSG_LEN(sizeof(info)));
        memcpy(&info, CMSG_DATA(cmsg), sizeof(info));
        assert(info.ipi_ifindex == capture_index);
    } else {
        assert(cmsg->cmsg_level == IPPROTO_IPV6 && cmsg->cmsg_type == IPV6_PKTINFO);
        struct in6_pktinfo info;
        assert(cmsg->cmsg_len == CMSG_LEN(sizeof(info)));
        memcpy(&info, CMSG_DATA(cmsg), sizeof(info));
        assert(info.ipi6_ifindex == capture_index);
    }
    ++captured;
    return msg->msg_iov[0].iov_len;
}

static int interface_has_source(const char *name, const op_addr *src) {
    struct ifaddrs *all = NULL;
    assert(getifaddrs(&all) == 0);
    int found = 0;
    for (struct ifaddrs *p = all; p && !found; p = p->ifa_next) {
        if (!p->ifa_addr || strcmp(name, p->ifa_name) ||
            p->ifa_addr->sa_family != op_addr_family(src)) continue;
        op_addr a = {.len = p->ifa_addr->sa_len};
        assert((size_t)a.len <= sizeof(a.u));
        memcpy(&a.u, p->ifa_addr, a.len);
        found = op_addr_equal(&a, src);
    }
    freeifaddrs(all);
    return found;
}
static op_addr address(const char *ip) {
    op_addr a;
    assert(!op_addr_from_text(&a, ip, 44041));
    return a;
}
static unsigned bound_index(op_socket fd, int v6) {
    unsigned index = 0;
    op_socklen len = sizeof(index);
    assert(!op_getsockopt(fd, v6 ? IPPROTO_IPV6 : IPPROTO_IP,
                          v6 ? IPV6_BOUND_IF : IP_BOUND_IF, &index, &len));
    return index;
}
static void loopback_datagrams(int v6) {
    op_addr loop = address(v6 ? "::1" : "127.0.0.1");
    op_addr_set_port(&loop, 0);
    int family = op_addr_family(&loop);
    op_socket rx = op_socket_open(family, SOCK_DGRAM, 0);
    op_socket tx = op_socket_open(family, SOCK_DGRAM, 0);
    assert(rx >= 0 && tx >= 0);
    assert(!op_bind(rx, &loop.u.sa, loop.len));
    assert(!op_addr_socketname(rx, &loop));
    for (int scoped = 0; scoped <= 1; ++scoped) {
        ssize_t sent = scoped ? send_from_port(tx, "x", 1, 0, &loop.u.sa, loop.len,
                                               if_nametoindex("lo0"))
                              : op_underlay_sendto(tx, "x", 1, 0, &loop.u.sa, loop.len);
        assert(sent == 1);
        op_pollfd wait = {.fd = rx, .events = POLLIN};
        char byte;
        assert(op_poll(&wait, 1, 1000) == 1 && op_recv(rx, &byte, 1, 0) == 1 && byte == 'x');
        assert(!bound_index(tx, v6)); /* shared receive socket stays unrestricted */
    }
    op_close(tx);
    op_close(rx);
}
static void public_sockets(int v6) {
    op_addr peer = address(v6 ? "2001:db8::1" : "192.0.2.1");
    int family = op_addr_family(&peer);
    unsigned index = physical_default(family);
    if (index) {
        op_socket shared = op_socket_open(family, SOCK_DGRAM, 0);
        assert(shared >= 0);
        captured = 0;
        capture_index = index;
        assert(op_underlay_sendto(shared, "x", 1, 0, &peer.u.sa, peer.len) == 1 && captured == 1);
        capture_index = 0;
        assert(!bound_index(shared, v6));
        op_close(shared);
    }
    for (int udp = 0; udp <= 1; ++udp) {
        op_socket fd = op_socket_open(family, udp ? SOCK_DGRAM : SOCK_STREAM, 0);
        assert(fd >= 0 && !bound_index(fd, v6));
        int rc = op_pin_public_peer(fd, &peer.u.sa, peer.len);
        if (index) {
            assert(!rc && bound_index(fd, v6) == index && physical_port(index));
            if (udp) {
                /* UDP connect only resolves a route. It sends no packet. */
                assert(!op_underlay_connect(fd, &peer.u.sa, peer.len));
                op_addr src;
                char ip[OP_ADDR_TEXT], name[IF_NAMESIZE];
                assert(!op_addr_socketname(fd, &src) && !op_addr_text(&src, ip, sizeof(ip)));
                assert(if_indextoname(index, name) && interface_has_source(name, &src));
                printf("IPv%s physical interface %s source %s\n", v6 ? "6" : "4",
                       name, ip);
            }
        } else {
            assert(rc < 0 && errno == ENETUNREACH);
            assert(op_underlay_sendto(fd, "x", 1, 0, &peer.u.sa, peer.len) < 0 &&
                   errno == ENETUNREACH);
            if (udp) printf("IPv%s has no physical default, ordinary route fallback rejected\n",
                            v6 ? "6" : "4");
        }
        op_close(fd);
    }
}
int main(void) {
    const char *local[] = {"127.0.0.1", "192.168.3.2", "100.64.0.1", "100.127.255.255",
                           "198.18.0.0", "198.19.255.255", "::ffff:198.18.0.56",
                           "::1", "fd7a:115c:a1e0::1", "fe80::1"};
    for (unsigned i = 0; i < sizeof(local) / sizeof(local[0]); ++i) {
        op_addr a = address(local[i]);
        assert(!public_peer(&a.u.sa, a.len));
    }
    for (int v6 = 0; v6 <= 1; ++v6) {
        loopback_datagrams(v6);
        public_sockets(v6);
    }
}
