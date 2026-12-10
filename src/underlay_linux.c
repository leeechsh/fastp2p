#include "underlay_internal.h"
#include <linux/netlink.h>
#include <linux/ethtool.h>
#include <linux/sockios.h>
#include <sys/ioctl.h>
#include <linux/rtnetlink.h>
#include <net/if.h>
#include <ifaddrs.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>
#include <sys/time.h>

/* Use the WAN layer-3 device, including a VLAN, bridge or PPPoE interface.
 * ARPHRD_ETHER also includes TAP, so check its sysfs attribute separately. */
static int wan_device(unsigned index) {
    char ifname[IF_NAMESIZE], path[128];
    if (!if_indextoname(index, ifname)) return 0;
    snprintf(path, sizeof(path), "/sys/class/net/%s/tun_flags", ifname);
    if (access(path, F_OK) == 0) return 0;
    snprintf(path, sizeof(path), "/sys/class/net/%s/type", ifname);
    FILE *f = fopen(path, "r");
    if (!f) return 0;
    unsigned type = 0;
    int ok = fscanf(f, "%u", &type) == 1;
    fclose(f);
    if (!ok) return 0;
    if (type == 512 || type == 519) return 1; /* PPPoE and raw-IP cellular. */
    if (type != 1) return 0;
    snprintf(path, sizeof(path), "/sys/class/net/%s/device", ifname);
    if (!access(path, F_OK)) return 1;
    /* Some real WAN paths are logical Ethernet devices. VXLAN, GRETAP and
     * dummy interfaces also report ARPHRD_ETHER, but are not WAN devices. */
    struct ethtool_drvinfo driver = {.cmd = ETHTOOL_GDRVINFO};
    struct ifreq request = {0};
    memcpy(request.ifr_name, ifname, strlen(ifname) + 1);
    request.ifr_data = (void *)&driver;
    int fd = socket(AF_INET, SOCK_DGRAM | SOCK_CLOEXEC, 0);
    if (fd < 0) return 0;
    int rc = ioctl(fd, SIOCETHTOOL, &request);
    close(fd);
    if (rc) return 0;
    const char *const logical[] = {"bridge", "802.1Q VLAN Support", "bonding", "team",
                                    "veth", "macvlan", "ipvlan", "dsa"};
    for (size_t i = 0; i < sizeof(logical) / sizeof(logical[0]); ++i)
        if (!strncmp(driver.driver, logical[i], sizeof(driver.driver))) return 1;
    return 0;
}

/* OpenWrt may represent an IPv6 WAN as "default from PREFIX". A
 * delegated prefix usable only by forwarded LAN hosts is not a local WAN. */
static int has_source(unsigned index, const unsigned char *prefix, unsigned bits) {
    if (!bits) return 1;
    char name[IF_NAMESIZE];
    struct ifaddrs *all = NULL;
    if (!prefix || bits > 128 || !if_indextoname(index, name) || getifaddrs(&all)) return 0;
    int ok = 0;
    for (struct ifaddrs *it = all; it && !ok; it = it->ifa_next) {
        if (!it->ifa_addr || it->ifa_addr->sa_family != AF_INET6 || strcmp(it->ifa_name, name)) continue;
        const unsigned char *ip = ((const struct sockaddr_in6 *)it->ifa_addr)->sin6_addr.s6_addr;
        unsigned whole = bits / 8, rem = bits % 8;
        ok = !memcmp(ip, prefix, whole) && (!rem || !((ip[whole] ^ prefix[whole]) >> (8 - rem)));
    }
    freeifaddrs(all);
    return ok;
}

static void consider(unsigned index, unsigned metric, const unsigned char *src, unsigned bits,
                     unsigned *chosen, unsigned *best) {
    if ((!*chosen || metric < *best || (metric == *best && index < *chosen)) &&
        wan_device(index) && has_source(index, src, bits)) {
        *chosen = index;
        *best = metric;
    }
}

static void read_route(struct nlmsghdr *h, int family, unsigned *chosen, unsigned *best) {
    if (h->nlmsg_len < NLMSG_LENGTH(sizeof(struct rtmsg))) return;
    struct rtmsg *r = NLMSG_DATA(h);
    if (r->rtm_family != family || r->rtm_dst_len || (r->rtm_src_len && family != AF_INET6) ||
        r->rtm_type != RTN_UNICAST || (r->rtm_flags & (RTM_F_CLONED | RTNH_F_DEAD | RTNH_F_LINKDOWN))) return;
    unsigned table = r->rtm_table, metric = 0, index = 0;
    struct rtattr *multi = NULL;
    const unsigned char *src = NULL;
    int left = RTM_PAYLOAD(h);
    for (struct rtattr *a = RTM_RTA(r); RTA_OK(a, left); a = RTA_NEXT(a, left)) {
        if (a->rta_type == RTA_SRC && RTA_PAYLOAD(a) == 16) src = RTA_DATA(a);
        if (a->rta_type == RTA_MULTIPATH) multi = a;
        if (RTA_PAYLOAD(a) != sizeof(unsigned)) continue;
        if (a->rta_type == RTA_TABLE) memcpy(&table, RTA_DATA(a), sizeof(table));
        if (a->rta_type == RTA_PRIORITY) memcpy(&metric, RTA_DATA(a), sizeof(metric));
        if (a->rta_type == RTA_OIF) memcpy(&index, RTA_DATA(a), sizeof(index));
    }
    if (table != RT_TABLE_MAIN || left) return;
    if (index) consider(index, metric, src, r->rtm_src_len, chosen, best);
    if (multi) {
        int n = RTA_PAYLOAD(multi);
        for (struct rtnexthop *hop = RTA_DATA(multi); RTNH_OK(hop, n); hop = RTNH_NEXT(hop)) {
            if (!(hop->rtnh_flags & (RTNH_F_DEAD | RTNH_F_LINKDOWN)))
                consider(hop->rtnh_ifindex, metric, src, r->rtm_src_len, chosen, best);
            n -= RTNH_ALIGN(hop->rtnh_len);
        }
    }
}

unsigned fp_default_route_index(int family) {
    int fd = socket(AF_NETLINK, SOCK_RAW | SOCK_CLOEXEC, NETLINK_ROUTE);
    if (fd < 0) return 0;
    struct { struct nlmsghdr hdr; struct rtmsg route; } req = {
        .hdr = {.nlmsg_len = NLMSG_LENGTH(sizeof(struct rtmsg)), .nlmsg_type = RTM_GETROUTE,
                .nlmsg_flags = NLM_F_REQUEST | NLM_F_DUMP, .nlmsg_seq = 1},
        .route = {.rtm_family = family}
    };
    struct sockaddr_nl kernel = {.nl_family = AF_NETLINK};
    struct timeval timeout = {.tv_usec = 100000};
    unsigned result = 0, index = 0, metric = 0;
    if (setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout)) ||
        sendto(fd, &req, req.hdr.nlmsg_len, 0, (struct sockaddr *)&kernel, sizeof(kernel)) < 0)
        goto done;
    for (;;) {
        union { struct nlmsghdr align; char bytes[32768]; } buf;
        struct sockaddr_nl sender;
        socklen_t slen = sizeof(sender);
        ssize_t n = recvfrom(fd, buf.bytes, sizeof(buf.bytes), MSG_TRUNC, (struct sockaddr *)&sender, &slen);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0 || (size_t)n > sizeof(buf.bytes) || sender.nl_pid != 0) break;
        int left = (int)n;
        for (struct nlmsghdr *h = &buf.align; NLMSG_OK(h, left); h = NLMSG_NEXT(h, left)) {
            if (h->nlmsg_seq != 1) continue;
            if ((h->nlmsg_flags & NLM_F_DUMP_INTR) || h->nlmsg_type == NLMSG_ERROR) goto done;
            if (h->nlmsg_type == NLMSG_DONE) { result = index; goto done; }
            if (h->nlmsg_type == RTM_NEWROUTE) read_route(h, family, &index, &metric);
        }
        if (left) break;
    }
done:
    close(fd);
    return result;
}
