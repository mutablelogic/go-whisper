#include "log.h"

extern void goGGMLLog(int level, char *text, void *source);

void ggml_go_log(enum ggml_log_level level, const char *text, void *user_data) {
    goGGMLLog((int)level, (char *)text, user_data);
}
