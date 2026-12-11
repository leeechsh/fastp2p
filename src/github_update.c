// The control server can request a check, never select the origin, executable
// path, digest, redirect target or arguments. Only the CLI links this module.
#include "github_update.h"
#include "update.h"
#include "wire.h"
#include <openssl/evp.h>
#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include <windows.h>
#include <process.h>
#else
#include <pthread.h>
#include <unistd.h>
#endif

#define FP_REPOSITORY "leeechsh/fastp2p"
#define FP_API "https://api.github.com/repos/" FP_REPOSITORY "/releases/latest"
#define FP_DOWNLOAD "https://github.com/" FP_REPOSITORY "/releases/download/"
#define FP_MAX_JSON OP_FRAME_LIMIT
#define FP_MAX_BINARY (128u << 20)
#ifndef FP_RELEASE_TAG
#define FP_RELEASE_TAG ""
#endif

const char *fp_release_tag(void) { return FP_RELEASE_TAG; }
const char *fp_release_asset(void) {
#if defined(_WIN32) && defined(__x86_64__)
    return "fastp2p-windows-x86_64.exe";
#elif defined(__APPLE__) && defined(__aarch64__)
    return "fastp2p-macos-arm64";
#elif defined(__APPLE__) && defined(__x86_64__)
    return "fastp2p-macos-x86_64";
#elif defined(__linux__) && !defined(__ANDROID__) && defined(__x86_64__)
    return "fastp2p-linux-static-x86_64";
#elif defined(__linux__) && !defined(__ANDROID__) && defined(__aarch64__)
    return "fastp2p-linux-static-aarch64";
#elif defined(__linux__) && defined(__arm__) && __ARM_ARCH == 7 && defined(__ARM_PCS_VFP)
    return "fastp2p-linux-static-armv7";
#elif defined(__linux__) && defined(__riscv) && __riscv_xlen == 64
    return "fastp2p-linux-static-riscv64";
#elif defined(__linux__) && (defined(__mips64) || defined(__mips64__)) && defined(__MIPSEL__)
    return "fastp2p-linux-static-mips64el";
#else
    return "";
#endif
}

/* Two tag formats order releases. The old one, fastp2p-client-vA.B.C-cslee.N,
 * names the upstream version and our release number. FastPeer releases are
 * fastpeer-vX.Y.Z and come after every old one. fields[0] is the format. */
#define FP_TAG_FIELDS 5
static int parse_numbers(const char *p, const char *const *before, int count, unsigned *fields) {
    for (int i = 0; i < count; ++i) {
        size_t n = strlen(before[i]);
        if (strncmp(p, before[i], n)) return 0;
        p += n;
        n = strspn(p, "0123456789");
        if (!n || n > 9 || (*p == '0' && (n > 1 || i == 3))) return 0;
        fields[i] = (unsigned)strtoul(p, NULL, 10);
        p += n;
    }
    return !*p;
}

static int parse_tag(const char *p, unsigned fields[FP_TAG_FIELDS]) {
    static const char *const old[] = {"fastp2p-client-v", ".", ".", "-cslee."};
    static const char *const peer[] = {"fastpeer-v", ".", "."};
    if (!p) return 0;
    memset(fields, 0, FP_TAG_FIELDS * sizeof *fields);
    if (parse_numbers(p, old, 4, fields + 1)) return 1;
    fields[0] = 1;
    return parse_numbers(p, peer, 3, fields + 1);
}

int fp_github_newer(const char *target, const char *current) {
    unsigned a[FP_TAG_FIELDS], b[FP_TAG_FIELDS];
    if (!parse_tag(target, a) || !parse_tag(current, b)) return 0;
    for (int i = 0; i < FP_TAG_FIELDS; ++i)
        if (a[i] != b[i]) return a[i] > b[i];
    return 0;
}

int fp_github_enabled(void) {
    unsigned version[FP_TAG_FIELDS];
    const char *disabled = getenv("FASTP2P_DISABLE_GITHUB_UPDATE");
    return (!disabled || strcmp(disabled, "1")) && *fp_release_asset() &&
           parse_tag(fp_release_tag(), version) && fp_update_managed();
}

static const char *string_field(json_object *o, const char *name) {
    json_object *s = op_get(o, name);
    if (!json_object_is_type(s, json_type_string)) return "";
    const char *text = json_object_get_string(s);
    return text && strlen(text) == (size_t)json_object_get_string_len(s) ? text : "";
}

int fp_github_order(json_object *order, const char *current) {
    return json_object_is_type(order, json_type_object) && json_object_object_length(order) == 3 &&
           !strcmp(string_field(order, "source"), "github") &&
           json_object_is_type(op_get(order, "upgradeId"), json_type_int) &&
           op_integer(order, "upgradeId") > 0 && op_integer(order, "upgradeId") < (UINT64_C(1) << 53) &&
           fp_github_newer(string_field(order, "tag"), current);
}

struct fp_github_job {
    uint64_t id;
    char tag[96], staged[4200], digest[65];
    size_t size, used;
    const char *failure;
    char *metadata;
    FILE *file;
    EVP_MD_CTX *hash;
    atomic_int done, cancel;
#ifdef _WIN32
    HANDLE thread;
#else
    pthread_t thread;
#endif
};

static int metadata(fp_github_job *job, json_object *o) {
    if (!json_object_is_type(o,json_type_object)) return 0;
    json_object *assets = op_get(o, "assets");
    if (strcmp(string_field(o, "tag_name"), job->tag) ||
        !json_object_is_type(op_get(o, "draft"), json_type_boolean) ||
        !json_object_is_type(op_get(o, "prerelease"), json_type_boolean) ||
        json_object_get_boolean(op_get(o, "draft")) || json_object_get_boolean(op_get(o, "prerelease")) ||
        !json_object_is_type(assets, json_type_array)) return 0;
    for (size_t i = 0; i < json_object_array_length(assets); ++i) {
        json_object *a = json_object_array_get_idx(assets, i);
        if (!json_object_is_type(a, json_type_object) || strcmp(string_field(a,"name"),fp_release_asset())) continue;
        const char *digest = string_field(a,"digest");
        uint64_t size = op_integer(a,"size");
        if (job->size || strcmp(string_field(a,"state"),"uploaded") ||
            !json_object_is_type(op_get(a,"size"),json_type_int) || !size || size > FP_MAX_BINARY ||
            strncmp(digest,"sha256:",7) || strlen(digest+7)!=64 || strspn(digest+7,"0123456789abcdef")!=64)
            return 0;
        memcpy(job->digest,digest+7,65);
        job->size=(size_t)size;
    }
    return job->size != 0;
}

static size_t receive(char *data, size_t size, size_t count, void *opaque) {
    fp_github_job *job = opaque;
    if (size && count > SIZE_MAX/size) return 0;
    size_t n = size*count;
    if (atomic_load(&job->cancel)) return 0;
    if (job->file) {
        if (n > job->size-job->used || fwrite(data,1,n,job->file)!=n ||
            EVP_DigestUpdate(job->hash,data,n)!=1) return 0;
    } else {
        if (n > FP_MAX_JSON-job->used) return 0;
        memcpy(job->metadata+job->used,data,n);
    }
    job->used+=n;
    return n;
}

static int progress(void *opaque, curl_off_t a, curl_off_t b, curl_off_t c, curl_off_t d) {
    (void)a; (void)b; (void)c; (void)d;
    return atomic_load(&((fp_github_job *)opaque)->cancel);
}

static int allowed_redirect(const char *url) {
    static const char prefix[] = "https://release-assets.githubusercontent.com/";
    return url && !strncmp(url,prefix,sizeof(prefix)-1);
}

// Use a fresh TLS context with public roots, never the private WSS CA, custom
// DNS entries, login headers or proxy credentials. Check the redirect BEFORE
// connecting. GitHub's signed CDN query is never logged.
static int fetch(fp_github_job *job, const char *url, int asset) {
    CURL *h = curl_easy_init();
    int ok = 0;
    if (!h) return 0;
#define SET(k,v) do { if (curl_easy_setopt(h,k,v)!=CURLE_OK) goto out; } while(0)
    SET(CURLOPT_PROTOCOLS_STR,"https");
    SET(CURLOPT_FOLLOWLOCATION,0L);
    SET(CURLOPT_SSL_VERIFYHOST,2L);
    SET(CURLOPT_SSL_VERIFYPEER,1L);
    SET(CURLOPT_SSLVERSION,(long)CURL_SSLVERSION_TLSv1_2);
#if defined(__linux__)
    const char *paths[]={"/etc/ssl/certs/ca-certificates.crt","/etc/pki/tls/certs/ca-bundle.crt","/etc/ssl/cert.pem","/etc/ssl/certs/ca-bundle.crt",NULL};
    for (int i=0;paths[i];++i) if (!access(paths[i],R_OK)) { SET(CURLOPT_CAINFO,paths[i]); break; }
#endif
    SET(CURLOPT_PROXY,"");
    SET(CURLOPT_USERAGENT,"fastp2p-release-client");
    SET(CURLOPT_NOSIGNAL,1L);
    SET(CURLOPT_CONNECTTIMEOUT,15L);
    SET(CURLOPT_TIMEOUT,asset ? 240L : 20L);
    SET(CURLOPT_XFERINFOFUNCTION,progress);
    SET(CURLOPT_XFERINFODATA,job);
    SET(CURLOPT_NOPROGRESS,0L);
    SET(CURLOPT_WRITEFUNCTION,receive);
    SET(CURLOPT_WRITEDATA,job);
    SET(CURLOPT_URL,url);
    for (int i=0;i<2;++i) {
        long status=0;
        if (curl_easy_perform(h)!=CURLE_OK || curl_easy_getinfo(h,CURLINFO_RESPONSE_CODE,&status)!=CURLE_OK) break;
        if (status==200) {ok=1;break;}
        char *next=NULL;
        if (!asset || i || (status!=302 && status!=307) ||
            curl_easy_getinfo(h,CURLINFO_REDIRECT_URL,&next)!=CURLE_OK || !allowed_redirect(next)) break;
        SET(CURLOPT_URL,next);
        // Discard any HTML in the 302 body.
        if (fflush(job->file) || fseek(job->file,0,SEEK_SET) || EVP_DigestInit_ex(job->hash,EVP_sha256(),NULL)!=1) break;
        job->used=0;
    }
out:
    curl_easy_cleanup(h);
    return ok;
#undef SET
}

static int verified(fp_github_job *job) {
    unsigned char raw[EVP_MAX_MD_SIZE];
    unsigned n=0;
    char hex[65];
    if (job->used!=job->size || EVP_DigestFinal_ex(job->hash,raw,&n)!=1 || n!=32) return 0;
    for (unsigned i=0;i<n;++i) snprintf(hex+2*i,3,"%02x",raw[i]);
    return !strcmp(hex,job->digest);
}

static const char *download(fp_github_job *job) {
    job->metadata=malloc(FP_MAX_JSON);
    if (!job->metadata || !fetch(job,FP_API,0)) return "metadata";
    json_object *o=op_json(job->metadata,job->used);
    int valid=o && metadata(job,o);
    if (o) json_object_put(o);
    if (!valid) return "metadata";
    job->used=0;
    if (fp_update_stage_path(job->staged,sizeof(job->staged))) return "apply";
    job->file=fp_update_create(job->staged);
    job->hash=EVP_MD_CTX_new();
    if (!job->file || !job->hash || EVP_DigestInit_ex(job->hash,EVP_sha256(),NULL)!=1) return "apply";
    char url[320];
    snprintf(url,sizeof(url),FP_DOWNLOAD "%s/%s",job->tag,fp_release_asset());
    int ok=fetch(job,url,1);
    int failed=fclose(job->file);
    job->file=NULL;
    if (failed || !ok) return "download";
    return verified(job) ? NULL : "verify";
}

#ifdef _WIN32
static unsigned __stdcall worker(void *arg)
#else
static void *worker(void *arg)
#endif
{
    fp_github_job *job=arg;
    job->failure=download(job);
    if (job->file) fclose(job->file);
    EVP_MD_CTX_free(job->hash);
    free(job->metadata);
    atomic_store(&job->done,1);
    return 0;
}

fp_github_job *fp_github_start(json_object *order) {
    if (!fp_github_enabled() || !fp_github_order(order,fp_release_tag())) return NULL;
    fp_github_job *job=calloc(1,sizeof(*job));
    if (!job) return NULL;
    atomic_init(&job->done,0);
    atomic_init(&job->cancel,0);
    job->id=op_integer(order,"upgradeId");
    strcpy(job->tag,string_field(order,"tag"));
#ifdef _WIN32
    job->thread=(HANDLE)_beginthreadex(NULL,0,worker,job,0,NULL);
    if (!job->thread) { free(job); return NULL; }
#else
    if (pthread_create(&job->thread,NULL,worker,job)) { free(job); return NULL; }
#endif
    return job;
}

static void join_worker(fp_github_job *job) {
#ifdef _WIN32
    WaitForSingleObject(job->thread,INFINITE);
    CloseHandle(job->thread);
#else
    pthread_join(job->thread,NULL);
#endif
}

int fp_github_finish(fp_github_job **slot, uint64_t *id, const char **failure) {
    fp_github_job *job=*slot;
    if (!job || !atomic_load(&job->done)) return 0;
    join_worker(job);
    *id=job->id;
    *failure=job->failure;
    char error[256];
    if (!*failure && fp_update_apply(job->staged,job->tag,error,sizeof(error))) *failure="apply";
    if (*failure) fp_update_discard(job->staged);
    free(job);
    *slot=NULL;
    return 1;
}

void fp_github_cancel(fp_github_job **slot) {
    fp_github_job *job=*slot;
    if (!job) return;
    atomic_store(&job->cancel,1);
    join_worker(job);
    fp_update_discard(job->staged);
    free(job);
    *slot=NULL;
}
