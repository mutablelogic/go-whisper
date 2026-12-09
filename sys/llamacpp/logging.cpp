#include "logging.h"
#include "llama.h"
#include "ggml.h"
#include "mtmd-helper.h"

#include <atomic>
#include <cstdio>
#include <mutex>

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

static std::atomic<llama_go_log_level> g_log_level{LLAMA_GO_LOG_LEVEL_INFO};
static std::atomic<bool> g_callback_enabled{false};

// Whether the last message passed, which decides its continuations
static thread_local bool g_last_passed = false;

///////////////////////////////////////////////////////////////////////////////
// GO CALLBACK (defined in logging.go via cgo export)

extern "C" void goLogCallback(int level, const char* text);

///////////////////////////////////////////////////////////////////////////////
// INTERNAL LOG CALLBACK

// Filters llama's and mtmd's messages by level, then sends them to Go, or
// to stderr when no Go callback is set
static void llama_go_log_callback(enum ggml_log_level level, const char* text, void* user_data) {
    (void)user_data;
    const llama_go_log_level min = g_log_level.load();
    if (level != GGML_LOG_LEVEL_CONT) {
        g_last_passed = min != LLAMA_GO_LOG_LEVEL_NONE && static_cast<int>(level) >= static_cast<int>(min);
    }
    if (!g_last_passed || !text) {
        return;
    }
    if (g_callback_enabled.load()) {
        goLogCallback(static_cast<int>(level), text);
    } else {
        fputs(text, stderr);
        fflush(stderr);
    }
}

// Installs the callback on llama and mtmd once
static void llama_go_log_install(void) {
    static std::once_flag once;
    std::call_once(once, [] {
        llama_log_set(llama_go_log_callback, nullptr);
        mtmd_helper_log_set(llama_go_log_callback, nullptr);
    });
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC API

extern "C" void llama_go_log_init(void) {
    llama_go_log_install();
}

extern "C" void llama_go_log_set_level(llama_go_log_level level) {
    llama_go_log_install();
    g_log_level.store(level);
}

extern "C" llama_go_log_level llama_go_log_get_level(void) {
    return g_log_level.load();
}

extern "C" void llama_go_log_enable_callback(void) {
    llama_go_log_install();
    g_callback_enabled.store(true);
}

extern "C" void llama_go_log_disable_callback(void) {
    g_callback_enabled.store(false);
}

extern "C" int llama_go_log_callback_enabled(void) {
    return g_callback_enabled.load() ? 1 : 0;
}
