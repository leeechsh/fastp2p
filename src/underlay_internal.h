#ifndef FP_UNDERLAY_INTERNAL_H
#define FP_UNDERLAY_INTERNAL_H
#include "platform.h"
/* Return zero if this family has no eligible default route. */
unsigned fp_default_route_index(int family);
#ifdef _WIN32
int op_winsock_error(void);
op_ssize fp_windows_send_from(op_socket, const void *, size_t, int, const struct sockaddr *, op_socklen, unsigned);
#endif
#endif
