/* Local-only, bounded, nonblocking control channel. No log payloads or credentials
 * leave the service. All profile mutations run on the same thread as the core. */
#include "platform.h"
#include "ui_control.h"
#include "install.h"
#include "config_internal.h"
#include "bootstrap.h"
#include <openssl/crypto.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <ctype.h>
#include <sys/stat.h>
#ifdef _WIN32
#include <afunix.h>
#include <aclapi.h>
#include <io.h>
#define unlink _unlink
#else
#include <sys/un.h>
#include <sys/file.h>
#include <fcntl.h>
#include <grp.h>
#include <pwd.h>
#include <unistd.h>
#endif

#define SLOTS 12
#define LINE 1024
#define SEC UINT64_C(1000000000)
typedef struct {
    op_socket fd;
    char input[LINE];
    size_t used;
    char *output;
    size_t offset, length;
    int watch;
    uint64_t sent, deadline;
} session;
static session slots[SLOTS];
static op_socket server = OP_INVALID_SOCKET;
static char endpoint[108], profile_path[4096], intent_path[4108], host[256];
static int port, configured, wanted, failed, machine;
static char *snapshot;
static uint64_t generation, next_sample, next_poll;
static int previously_running, rejected;
void fp_ui_login_result(int denied) {
    rejected = denied;
    next_sample = 0;
}
#ifdef _WIN32
static HANDLE lock = INVALID_HANDLE_VALUE;
#else
static int lock = -1;
static gid_t operator_group;
#endif
static json_object *get(json_object *o, const char *k) {
    json_object *v = NULL;
    if (o)
        json_object_object_get_ex(o, k, &v);
    return v;
}
static const char *str(json_object *o, const char *k) {
    json_object *v = get(o, k);
    if (!json_object_is_type(v, json_type_string))
        return "";
    const char *s = json_object_get_string(v);
    return strlen(s) == (size_t)json_object_get_string_len(v) ? s : "";
}
static int exists(const char *path) {
    struct stat st;
    return !stat(path, &st) || errno != ENOENT;
}
static int persist(const char *path, json_object *o) {
    const char *text = json_object_to_json_string_ext(o, JSON_C_TO_STRING_PLAIN);
    return machine ? fastp2p_profile_write_machine(path, text) : fastp2p_profile_write(path, text);
}
static void metadata(json_object *root) {
    json_object *n = get(root, "network"), *t = get(n, "Token");
    snprintf(host, sizeof(host), "%s", str(n, "ServerHost"));
    port = json_object_get_int(get(n, "ServerPort"));
    if (!port)
        port = 27183;
    configured = host[0] && t && json_object_get_uint64(t) != 0;
}
static int intent(int enabled) {
    json_object *o = json_object_new_object();
    json_object_object_add(o, "connect", json_object_new_boolean(enabled));
    int rc = persist(intent_path, o);
    json_object_put(o);
    if (!rc) {
        wanted = enabled;
        failed = 0;
        rejected = 0;
        next_sample = 0;
    }
    return rc;
}
static int valid_host(const char *s) {
    size_t len = strlen(s);
    if (!len || len > 253)
        return 0;
    unsigned char addr[16];
    if (inet_pton(AF_INET6, s, addr) == 1)
        return 1;
    unsigned label = 0;
    for (size_t i = 0; i < len; i++) {
        unsigned char ch = (unsigned char)s[i];
        if (ch == '.') {
            if (!label || s[i - 1] == '-')
                return 0;
            label = 0;
            continue;
        }
        if (ch >= 128 || !(isalnum(ch) || (ch == '-' && label)) || ++label > 63)
            return 0;
    }
    return label && s[len - 1] != '-';
}
static const char *configure(json_object *q) {
    if (wanted)
        return "请先断开连接，再修改配置";
    const char *h = str(q, "host"), *t = str(q, "token");
    json_object *p = get(q, "port");
    if (!valid_host(h) || !json_object_is_type(p, json_type_int) || json_object_get_int64(p) < 1 ||
        json_object_get_int64(p) > 65535)
        return "服务器主机或端口无效";
    int num = json_object_get_int(p);
    if (*t && (strlen(t) != 16 || *t == '0' || strspn(t, "0123456789") != 16))
        return "Token 格式无效";
    if (machine && fastp2p_runtime_prepare(profile_path)) return "服务配置权限无效";
    json_object *root = fastp2p_profile_read(profile_path);
    if (!root && exists(profile_path))
        return "无法读取现有配置";
    if (!root) {
        root = json_object_new_object();
        json_object_object_add(root, "product", json_object_new_string("fastp2p"));
    }
    json_object *n = get(root, "network");
    int old_port=json_object_get_int(get(n,"ServerPort"));
    int changed=strcmp(str(n,"ServerHost"),h) || num!=(old_port?old_port:27183);
    if (!*t && (changed || !json_object_get_uint64(get(n,"Token")))) {
        json_object_put(root);return "请为此服务器输入 Token";
    }
    if (!json_object_is_type(n, json_type_object)) {
        n = json_object_new_object();
        json_object_object_add(root, "network", n);
    }
    if (changed) {
        /* Do not carry a previous gateway's private CA or rollback copy across endpoints. */
        json_object_object_del(root, "CACertFile");
        json_object_object_del(root, "CACertBuiltin");
        json_object_object_del(root, "_fastp2pManaged");
        if (fastp2p_builtin_ca(h, (unsigned)num))
            json_object_object_add(root, "CACertBuiltin",
                                   json_object_new_string(fastp2p_builtin_ca_hash()));
    }
    json_object_object_add(n, "ServerHost", json_object_new_string(h));
    json_object_object_add(n, "ServerPort", json_object_new_int(num));
    if (*t)
        json_object_object_add(n, "Token", json_object_new_string(t));
    int bad = fp_config_validate_json(json_object_to_json_string_ext(root, JSON_C_TO_STRING_PLAIN));
    const char *err = bad ? "配置无效" : NULL;
    if (!err && (intent(0) || persist(profile_path, root)))
        err = "无法保存配置";
    if (!err)
        metadata(root);
    json_object_put(root);
    return err;
}
static void drop(session *s) {
    if (s->fd != OP_INVALID_SOCKET)
        op_close(s->fd);
    free(s->output);
    OPENSSL_cleanse(s, sizeof(*s));
    s->fd = OP_INVALID_SOCKET;
}
static void queue(session *s, const char *line) {
    size_t n = strlen(line);
    s->output = malloc(n + 2);
    if (!s->output) {
        drop(s);
        return;
    }
    memcpy(s->output, line, n);
    s->output[n] = '\n';
    s->length = n + 1;
    s->offset = 0;
    s->deadline = op_monotonic_ns() + 3 * SEC;
}
static void sample(fastp2p_client *c) {
    static const char *states[] = {"stopped", "connecting", "online", "reconnecting"};
    json_object *o = json_object_new_object(), *v = json_object_new_object();
    json_object_object_add(o, "ok", json_object_new_boolean(1));
    json_object_object_add(o, "status", v);
    const char *state = failed   ? "failed"
                        : c      ? states[fastp2p_client_state(c)]
                        : wanted ? "connecting"
                                 : "stopped";
    json_object_object_add(v, "state", json_object_new_string(state));
    json_object_object_add(v, "host", json_object_new_string(host));
    json_object_object_add(v, "port", json_object_new_int(port));
    json_object_object_add(v, "configured", json_object_new_boolean(configured));
    json_object_object_add(v, "wanted", json_object_new_boolean(wanted));
    if (c)
        json_object_object_add(v, "node", json_object_new_string(fastp2p_client_node(c)));
    if (failed || rejected)
        json_object_object_add(
            v, "error",
            json_object_new_string(rejected ? "网关拒绝登录，请检查 Token 和服务器地址"
                                            : "客户端无法启动，请检查配置和服务日志"));
    json_object_object_add(v, "peers", fp_ui_peers(c));
    const char *line = json_object_to_json_string_ext(o, JSON_C_TO_STRING_PLAIN);
    if (!snapshot || strcmp(snapshot, line)) {
        char *copy = strdup(line);
        if (copy) {
            free(snapshot);
            snapshot = copy;
            ++generation;
        }
    }
    json_object_put(o);
}
static void request(session *s, fastp2p_client *c) {
    json_tokener *parser = json_tokener_new();
    if (!parser) {
        drop(s);
        return;
    }
    json_tokener_set_flags(parser, JSON_TOKENER_STRICT | JSON_TOKENER_VALIDATE_UTF8);
    json_object *q = json_tokener_parse_ex(parser, s->input, (int)s->used);
    const char *cmd = str(q, "op"), *err = NULL;
    if (!strcmp(cmd, "watch")) {
        s->watch = 1;
        next_sample = 0;
    } else if (!strcmp(cmd, "status")) {
        sample(c);
        json_object *reply = snapshot ? json_tokener_parse(snapshot) : NULL;
        if (reply) {
            int count = 0;
            for (int i = 0; i < SLOTS; i++)
                count += slots[i].watch;
            json_object_object_add(reply, "watchers", json_object_new_int(count));
            queue(s, json_object_to_json_string_ext(reply, JSON_C_TO_STRING_PLAIN));
            json_object_put(reply);
        }
    } else if (!strcmp(cmd, "configure"))
        err = c ? "请先断开连接，再修改配置" : configure(q);
    else if (!strcmp(cmd, "disconnect")) {
        if (intent(0))
            err = "无法保存断开状态";
    } else if (!strcmp(cmd, "connect")) {
        if (!configured)
            err = "请先配置服务器和 Token";
        else if (intent(1))
            err = "无法保存连接状态";
    } else
        err = "不支持的本机命令";
    if (!s->watch && !s->output) {
        json_object *reply = json_object_new_object();
        json_object_object_add(reply, "ok", json_object_new_boolean(!err));
        if (err)
            json_object_object_add(reply, "error", json_object_new_string(err));
        queue(s, json_object_to_json_string_ext(reply, JSON_C_TO_STRING_PLAIN));
        json_object_put(reply);
    }
    json_object_put(q);
    json_tokener_free(parser);
    OPENSSL_cleanse(s->input, sizeof(s->input));
    s->used = 0;
}

#ifdef _WIN32
static int wide(const char *s, WCHAR *w, int n) {
    return MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, s, -1, w, n) > 0;
}
static int socket_acl(void) {
    /* The SYSTEM service lives under Program Files. Local operators receive
     * read/write on this socket only, never create/delete on its parent. */
    if (!machine)
        return 0;
    WCHAR path[256], computer[MAX_COMPUTERNAME_LENGTH + 1], group[128];
    DWORD count = MAX_COMPUTERNAME_LENGTH + 1;
    if (!wide(endpoint, path, 256) || !GetComputerNameW(computer, &count))
        return -1;
    swprintf(group, 128, L"%ls\\FastP2P Operators", computer);
    unsigned char sid[SECURITY_MAX_SID_SIZE];
    DWORD ss = sizeof(sid), ds = 256;
    WCHAR domain[256];
    SID_NAME_USE use;
    if (!LookupAccountNameW(NULL, group, sid, &ss, domain, &ds, &use))
        return GetLastError() == ERROR_NONE_MAPPED ? 0 : -1;
    if (use != SidTypeAlias)
        return -1;
    PACL old = NULL, acl = NULL;
    PSECURITY_DESCRIPTOR sd = NULL;
    DWORD rc = GetNamedSecurityInfoW(path, SE_FILE_OBJECT, DACL_SECURITY_INFORMATION, NULL, NULL,
                                     &old, NULL, &sd);
    if (rc == ERROR_SUCCESS && old) {
        EXPLICIT_ACCESSW entry = {0};
        entry.grfAccessPermissions = FILE_GENERIC_READ | FILE_GENERIC_WRITE;
        entry.grfAccessMode = GRANT_ACCESS;
        entry.Trustee.TrusteeForm = TRUSTEE_IS_SID;
        entry.Trustee.ptstrName = (LPWSTR)sid;
        rc = SetEntriesInAclW(1, &entry, old, &acl);
        if (!rc)
            rc = SetNamedSecurityInfoW(path, SE_FILE_OBJECT, DACL_SECURITY_INFORMATION, NULL, NULL,
                                       acl, NULL);
    } else if (!rc)
        rc = ERROR_ACCESS_DENIED;
    if (sd)
        LocalFree(sd);
    if (acl)
        LocalFree(acl);
    return rc ? -1 : 0;
}
#else
static int socket_acl(void) {
    struct group *g = machine ? getgrnam(
#ifdef __APPLE__
                                    "admin"
#else
                                    "fastp2p"
#endif
                                    )
                              : NULL;
    operator_group = g ? g->gr_gid : (gid_t)-1;
    if (g && chown(endpoint, (uid_t)-1, operator_group))
        return -1;
    return chmod(endpoint, g ? 0660 : 0600);
}
#endif
static int authorized(op_socket fd) {
#ifdef __APPLE__
    uid_t uid;
    gid_t gid;
    if (getpeereid((int)fd, &uid, &gid))
        return 0;
    if (uid == geteuid() || !uid)
        return 1;
    if (operator_group == (gid_t)-1)
        return 0;
    if (gid == operator_group)
        return 1;
    struct passwd *pw = getpwuid(uid);
    int groups[256], n = 256;
    if (!pw || getgrouplist(pw->pw_name, (int)gid, groups, &n))
        return 0;
    for (int i = 0; i < n; i++)
        if ((gid_t)groups[i] == operator_group)
            return 1;
    return 0;
#else
    (void)fd;
    return 1; /* Linux and Windows check write access on connect. */
#endif
}
int fp_ui_begin(const char *profile, const char *path, int system) {
    struct sockaddr_un addr = {0};
    char lockpath[160];
    if (!profile || strlen(profile) >= sizeof(profile_path) || !path ||
        strlen(path) >= sizeof(addr.sun_path) || op_platform_init())
        return -1;
    machine = system;
    snprintf(profile_path, sizeof(profile_path), "%s", profile);
    snprintf(intent_path, sizeof(intent_path), "%s.ui-state", profile);
    snprintf(lockpath, sizeof(lockpath), "%s.lock", path);
#ifdef _WIN32
    WCHAR w[256];
    if (!wide(lockpath, w, 256))
        return -1;
    lock = CreateFileW(w, GENERIC_READ | GENERIC_WRITE, 0, NULL, OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL,
                       NULL);
    if (lock == INVALID_HANDLE_VALUE)
        return -1;
#else
    char parent[sizeof(addr.sun_path)];
    snprintf(parent, sizeof(parent), "%s", path);
    char *sep = strrchr(parent, '/');
    if (!sep || sep == parent)
        return -1;
    *sep = 0;
    struct stat st;
    if (stat(parent, &st) || !S_ISDIR(st.st_mode) || st.st_uid != geteuid() || (st.st_mode & 0022))
        return -1;
    lock = open(lockpath, O_CREAT | O_RDWR | O_NOFOLLOW | O_CLOEXEC, 0600);
    if (lock < 0 || flock(lock, LOCK_EX | LOCK_NB))
        goto fail;
    if (!lstat(path, &st) && (!S_ISSOCK(st.st_mode) || st.st_uid != geteuid()))
        goto fail;
#endif
    /* A live instance holds the lock, so only a stale pathname can remain. */
    if (unlink(path) && errno != ENOENT)
        goto fail;
    server = op_socket_open(AF_UNIX, SOCK_STREAM, 0);
    if (server == OP_INVALID_SOCKET)
        goto fail;
    addr.sun_family = AF_UNIX;
    snprintf(addr.sun_path, sizeof(addr.sun_path), "%s", path);
    if (op_bind(server, (struct sockaddr *)&addr, sizeof(addr)))
        goto fail;
    snprintf(endpoint, sizeof(endpoint), "%s", path);
    if (socket_acl() || op_listen(server, SLOTS))
        goto fail;
    for (int i = 0; i < SLOTS; i++)
        slots[i].fd = OP_INVALID_SOCKET;
    json_object *r = fastp2p_profile_read(profile_path);
    metadata(r);
    json_object_put(r);
    r = fastp2p_profile_read(intent_path);
    wanted = configured && (r ? json_object_get_boolean(get(r, "connect")) : !exists(intent_path));
    json_object_put(r);
    return 0;
fail:
    if (server != OP_INVALID_SOCKET) {
        op_close(server);
        server = OP_INVALID_SOCKET;
    }
    if (endpoint[0]) {
        unlink(endpoint);
        endpoint[0] = 0;
    }
#ifdef _WIN32
    if (lock != INVALID_HANDLE_VALUE) {
        CloseHandle(lock);
        lock = INVALID_HANDLE_VALUE;
    }
#else
    if (lock >= 0) {
        close(lock);
        lock = -1;
    }
#endif
    return -1;
}
int fp_ui_wanted(void) {
    return wanted;
}
void fp_ui_failed(void) {
    wanted = 0;
    failed = 1;
    next_sample = 0;
}
void fp_ui_tick(fastp2p_client *c, int wait) {
    if (server == OP_INVALID_SOCKET)
        return;
    if (c) {
        uint64_t now = op_monotonic_ns();
        if (now < next_poll)
            return;
        next_poll = now + 20000000;
    }
    if (previously_running != (c != NULL)) {
        next_sample = 0;
        previously_running = c != NULL;
    }
    op_pollfd f[SLOTS + 1];
    int map[SLOTS], count = 1;
    memset(f, 0, sizeof(f));
    f[0].fd = server;
    f[0].events = POLLIN;
    int timeout = wait ? 1000 : 0, watching = 0;
    for (int i = 0; i < SLOTS; i++) {
        session *s = &slots[i];
        map[i] = -1;
        if (s->fd == OP_INVALID_SOCKET)
            continue;
        map[i] = count;
        f[count].fd = s->fd;
        f[count++].events = s->output ? POLLOUT : POLLIN;
        if (s->fd != OP_INVALID_SOCKET && s->watch)
            watching = 1;
    }
/* Never wait with unsent initial/changed state. */
#ifndef _WIN32
    if (wait) {
        timeout = -1;
        for (int i = 0; i < SLOTS; i++)
            if (slots[i].deadline) {
                timeout = 1000;
                break;
            }
    }
#endif
    if (watching && !next_sample)
        timeout = 0;
    op_poll(f, (unsigned)count, timeout);
    uint64_t now = op_monotonic_ns();
    for (int i = 0; i < SLOTS; i++) {
        session *s = &slots[i];
        if (s->fd == OP_INVALID_SOCKET)
            continue;
        short ev = f[map[i]].revents;
        if (ev & (POLLERR | POLLNVAL | POLLHUP) || (s->deadline && now >= s->deadline)) {
            drop(s);
            continue;
        }
        if (ev & POLLOUT && s->output) {
            op_ssize n = op_send(s->fd, s->output + s->offset, s->length - s->offset, MSG_NOSIGNAL);
            if (n <= 0) {
                drop(s);
                continue;
            }
            s->offset += (size_t)n;
            if (s->offset == s->length) {
                free(s->output);
                s->output = NULL;
                s->deadline = 0;
                if (!s->watch) {
                    drop(s);
                    continue;
                }
            }
        }
        if (ev & POLLIN && !s->output) {
            if (s->watch) {
                drop(s);
                continue;
            }
            op_ssize n = op_recv(s->fd, s->input + s->used, sizeof(s->input) - 1 - s->used, 0);
            if (n <= 0) {
                drop(s);
                continue;
            }
            s->used += (size_t)n;
            s->input[s->used] = 0;
            if (memchr(s->input, '\n', s->used))
                request(s, c);
            else if (s->used >= sizeof(s->input) - 1)
                drop(s);
        }
    }
    if (f[0].revents & POLLIN) {
        op_socket fd = op_accept(server, NULL, NULL);
        if (fd != OP_INVALID_SOCKET) {
            int i = 0;
            while (i < SLOTS && slots[i].fd != OP_INVALID_SOCKET)
                i++;
            if (i == SLOTS || !authorized(fd))
                op_close(fd);
            else {
                slots[i].fd = fd;
                slots[i].deadline = now + 3 * SEC;
            }
        }
    }
    int sampled = 0;
    for (int i = 0; i < SLOTS; i++) {
        session *s = &slots[i];
        if (s->fd == OP_INVALID_SOCKET || !s->watch || s->output)
            continue;
        if (!sampled && now >= next_sample) {
            sample(c);
            next_sample = c ? now + SEC : UINT64_MAX;
            sampled = 1;
        }
        if (snapshot && s->sent != generation) {
            s->sent = generation;
            queue(s, snapshot);
        }
    }
}
void fp_ui_close(void) {
    if (server == OP_INVALID_SOCKET)
        return;
    for (int i = 0; i < SLOTS; i++)
        drop(&slots[i]);
    op_close(server);
    server = OP_INVALID_SOCKET;
    unlink(endpoint);
    endpoint[0] = 0;
#ifdef _WIN32
    CloseHandle(lock);
    lock = INVALID_HANDLE_VALUE;
#else
    close(lock);
    lock = -1;
#endif
    free(snapshot);
    snapshot = NULL;
}
