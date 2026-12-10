/* Exercise the fixed listener with a real QUIC Initial generated on loopback.
 * Only the source address passed to dispatch is substituted, to emulate NAT. */
#include "client.c"
#include <assert.h>
#include <fcntl.h>

/* Populate the fixed TCP listener's pending queue with a framed handshake. */
static int try_tcp(const char *ip) {
    fastp2p_client *c = calloc(1, sizeof(*c));
    assert(c);
    c->listener[0] = c->listener[1] = -1;
    for (int i = 0; i < NP; ++i)
        c->pending[i].fd = -1;
    tunnel *t = &c->tunnels[0];
    t->id = 42;
    t->state = T_TCP_CONNECT;
    t->server = 1;
    t->transport = FASTP2P_TRANSPORT_TCP;
    t->fd = t->listen_fd = t->alternate_fd = t->cgn_sidecar_fd = t->cgn_udp_sidecar_fd = -1;
    t->udp_sample.fd = t->probes[0].fd = t->probes[1].fd = -1;
    t->tcp_direct_port = 6098;
    t->peer_ready[0] = 1;
    address_copy(t->peer_text[0], "198.51.100.10");
    json_object *j = json_tokener_parse("{\"v4Pool\":[\"203.0.113.7\"]}");
    assert(j);
    learn_peer_v4_egress_pool(t, j);
    json_object_put(j);
    int pair[2];
    assert(!socketpair(AF_UNIX, SOCK_STREAM, 0, pair));
    assert(!fcntl(pair[0], F_SETFL, O_NONBLOCK));
    pending *p = &c->pending[0];
    p->fd = pair[0];
    p->deadline = mono() + NS;
    assert(!op_addr_from_text(&p->peer, ip, 54146));
    uint8_t id[8];
    op_put64(id, t->id);
    tcp_iperf_stream mask = {0};
    assert(!tcp_begin_tx_iperf(&p->rx, &mask));
    assert(!tcp_iperf_frame_add(&p->rx, &mask, 4, 2, id, sizeof(id)));
    tick_accept(c, mono());
    int ok = t->state == T_ACTIVE;
    if (t->fd >= 0)
        op_close(t->fd);
    if (p->fd >= 0)
        op_close(p->fd);
    op_close(pair[1]);
    op_buffer_clear(&t->tx);
    op_buffer_clear(&t->rx);
    op_buffer_clear(&p->rx);
    free(c);
    return ok;
}

int main(void) {
    assert(try_tcp("198.51.100.10"));
    assert(!try_tcp("203.0.113.8"));
    int tcp = try_tcp("203.0.113.7");
    assert(tcp);
    fastp2p_client *c = calloc(1, sizeof(*c));
    assert(c);
    tunnel *t = &c->tunnels[0];
    t->state = T_UDP_DIRECT;
    t->id = UINT64_C(0x123456789abcde);
    t->server = 1;
    t->transport = FASTP2P_TRANSPORT_QUIC;
    t->peer_ready[OP_FAM_V4] = 1;
    t->deadline = mono() + 10 * NS;
    t->fd = t->probes[0].fd = t->probes[1].fd = -1;
    address_copy(t->peer_text[OP_FAM_V4], "198.51.100.10");
    op_addr dst, alternate, unknown;
    op_socket rx = socket_bound(1, "127.0.0.1", 0, 0);
    op_socket tx = socket_bound(1, "127.0.0.1", 0, 0);
    assert(rx >= 0 && tx >= 0);
    c->udp_listener[OP_FAM_V4] = rx;
    t->udp_direct_port = socket_port(rx);
    assert(!op_addr_from_text(&dst, "127.0.0.1", t->udp_direct_port));
    assert(!op_addr_from_text(&alternate, "203.0.113.7", 54840));
    assert(!op_addr_from_text(&unknown, "203.0.113.8", 54840));
    uint8_t id[8], buf[2048];
    op_put64(id, t->id);
    opq *dial = opq_dial_listener(tx, &dst.u.sa, dst.len, id, NULL);
    assert(dial && !opq_step(dial));
    op_addr observed = {0};
    observed.len = sizeof(observed.u.storage);
    op_pollfd pfd = {rx, POLLIN, 0};
    assert(op_poll(&pfd, 1, 1500) > 0);
    op_ssize n = op_recvfrom(rx, buf, sizeof(buf), MSG_DONTWAIT, &observed.u.sa, &observed.len);
    assert(n >= 1200 && opq_initial_tunnel_id(buf, (size_t)n, id) && op_u64(id) == t->id);
    json_object *j = json_tokener_parse(
        "{\"symBase\":12345,\"symCount\":128,\"udpPoolBlades\":[\"203.0.113.7\",12345,0]}");
    assert(j);
    learn_sym_window_client(c, t, j);
    json_object_put(j);
    assert(t->peer_udp_blade_count == 1);
    dispatch_udp_listener(c, OP_FAM_V4, &unknown, buf, (size_t)n, mono());
    assert(!t->quic);
    ++t->id;
    dispatch_udp_listener(c, OP_FAM_V4, &alternate, buf, (size_t)n, mono());
    assert(!t->quic);
    --t->id;
    dispatch_udp_listener(c, OP_FAM_V4, &alternate, buf, (size_t)n, t->deadline);
    assert(!t->quic);
    dispatch_udp_listener(c, OP_FAM_V4, &alternate, buf, (size_t)n, mono());
    int accepted = t->quic && t->state == T_QUIC && t->remote_port == 54840 &&
                   op_addr_equal(&t->peer_addr, &alternate);
    assert(accepted);
    if (t->quic)
        opq_free(t->quic);
    opq_free(dial);
    op_close(rx);
    op_close(tx);
    free(c);
    return 0;
}
