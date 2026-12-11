#ifndef FP_GITHUB_UPDATE_H
#define FP_GITHUB_UPDATE_H
#include <stdint.h>
#include <json-c/json.h>

typedef struct fp_github_job fp_github_job;
const char *fp_release_tag(void);
const char *fp_release_asset(void);
int fp_github_enabled(void);
#ifndef _WIN32
int fp_github_fetch_child(const char *tag);
#endif
int fp_github_newer(const char *target, const char *current);
int fp_github_order(json_object *order, const char *current);
fp_github_job *fp_github_start(json_object *order);
enum { FP_GITHUB_SUPERVISED = 2 };
int fp_github_finish(fp_github_job **job, uint64_t *id, const char **failure);
void fp_github_cancel(fp_github_job **job);
#endif
