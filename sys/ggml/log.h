#pragma once
#include <ggml.h>

// Forwards a native log message to Go. user_data is the source's name.
void ggml_go_log(enum ggml_log_level level, const char *text, void *user_data);
