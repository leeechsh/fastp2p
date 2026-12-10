#ifndef FASTP2P_FIREWALL_H
#define FASTP2P_FIREWALL_H

#include <stddef.h>

enum {
    FP_FIREWALL_OK = 0,
    FP_FIREWALL_ABSENT,
    FP_FIREWALL_DENIED,
};

int fp_firewall_commands(const char *backend, unsigned port, int udp, const char *tun,
                         char *out, size_t length);

int fp_firewall_open(unsigned port, int udp, const char *tun,
                     char *detail, size_t detail_length);

int fp_firewall_try_fast(unsigned port, int udp, const char *tun,
                         char *detail, size_t detail_length);

#if defined(__linux__) && !defined(__ANDROID__)
int fp_fw4_present(void);
int fp_fw4_peer_sync(unsigned port, int udp, const char *sources);
void fp_fw4_peer_close(unsigned port);
#endif

#endif
