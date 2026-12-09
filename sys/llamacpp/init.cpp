#include "init.h"
#include "model.h"
#include "logging.h"
#include "llama.h"
#include "ggml-backend.h"

#include <mutex>
#include <atomic>

///////////////////////////////////////////////////////////////////////////////
// INITIALIZATION

static std::mutex g_init_mutex;
static std::once_flag g_backends_once;
static std::atomic<bool> g_initialized{false};

// Exported from init.go: loads the backends through sys/ggml, so llama,
// whisper and parakeet share one guard around ggml's unlocked registry
extern "C" void goLoadBackends(void);

extern "C" void llama_go_load_backends(void) {
    std::call_once(g_backends_once, goLoadBackends);
}

extern "C" void llama_go_init(void) {
    llama_go_log_init();
    llama_go_load_backends();
    std::lock_guard<std::mutex> lock(g_init_mutex);
    if (!g_initialized) {
        llama_backend_init();
        g_initialized = true;
    }
}

extern "C" void llama_go_cleanup(void) {
    // Models still loaded keep the backend. Counted before locking, as
    // loading a model takes the cache lock then this one
    if (llama_go_model_cache_count() != 0) {
        return;
    }
    std::lock_guard<std::mutex> lock(g_init_mutex);
    if (g_initialized) {
        llama_backend_free();
        g_initialized = false;
    }
}

extern "C" int llama_go_is_initialized(void) {
    return g_initialized ? 1 : 0;
}
