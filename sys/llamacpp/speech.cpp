#include "speech.h"
#include "error.h"
#include "model.h"

#include "llama.h"
#include "mtmd-helper.h"
#include "mtmd.h"

#include "chat.h" // llama.cpp's common library, for the tts template

#include <cstdlib>
#include <cstring>
#include <string>

// The audio pipeline, and the text model's chat templates, which hold the
// "tts" template some models (Kokoro, LFM3-Audio, tiny-voca) render the text
// to speak with: numbers spelled out, and text to phonemes
struct llama_go_speech {
    mtmd_context *mctx = nullptr;
    common_chat_templates_ptr tmpls;
};

static mtmd_context *mctx_of(void *speech) {
    return speech ? static_cast<llama_go_speech *>(speech)->mctx : nullptr;
}

// The prompt for text: the model's tts template rendered, or empty if it has none
static std::string render_prompt(llama_go_speech *s, const char *text, const char *lang, const char *voice) {
    if (!s->tmpls) {
        return "";
    }
    mtmd_context *mctx = s->mctx;
    return common_chat_get_tts_prompt(s->tmpls.get(), text, lang ? lang : "", voice ? voice : "",
                                      [mctx](const std::string &word) {
                                          char buf[512];
                                          return mtmd_gen_audio_g2p(mctx, word.c_str(), buf, sizeof(buf)) > 0 ? std::string(buf) : std::string();
                                      });
}

// Implemented in Go: receives PCM audio, returns false to stop
extern "C" bool goSpeechAudio(uintptr_t handle, const float *data, size_t n_values, int32_t sample_rate);

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

void *llama_go_speech_init(void *model, const char *mmproj_path, llama_go_speech_params params) {
    llama_go_clear_error();
    llama_model *lmodel = model ? llama_go_model_get_llama_model(model) : nullptr;
    if (!lmodel || !mmproj_path) {
        llama_go_set_error("invalid model or mmproj path");
        return nullptr;
    }
    mtmd_context_params mparams = mtmd_context_params_default();
    mparams.use_gpu = params.use_gpu;
    mparams.print_timings = false;
    if (params.n_threads > 0) {
        mparams.n_threads = params.n_threads;
    }
    mtmd_context *mctx = mtmd_init_from_file(mmproj_path, lmodel, mparams);
    if (!mctx) {
        llama_go_set_error(std::string("failed to load mmproj: ") + mmproj_path);
        return nullptr;
    }
    if (mtmd_gen_audio_get_info(mctx).type == MTMD_GEN_AUDIO_TYPE_NONE) {
        mtmd_free(mctx);
        llama_go_set_error("the model does not generate audio");
        return nullptr;
    }
    auto *s = new llama_go_speech;
    s->mctx = mctx;
    try {
        s->tmpls = common_chat_templates_init(lmodel, "");
    } catch (const std::exception &e) {
        mtmd_free(mctx);
        delete s;
        llama_go_set_error(std::string("failed to parse the model's chat templates: ") + e.what());
        return nullptr;
    }
    return s;
}

void llama_go_speech_free(void *speech) {
    if (speech) {
        auto *s = static_cast<llama_go_speech *>(speech);
        mtmd_free(s->mctx);
        delete s;
    }
}

///////////////////////////////////////////////////////////////////////////////
// INFO

llama_go_speech_info llama_go_speech_get_info(void *speech, void *model) {
    llama_go_speech_info info{};
    if (!speech) {
        return info;
    }
    mtmd_context *mctx = mctx_of(speech);
    mtmd_gen_audio_info gi = mtmd_gen_audio_get_info(mctx);
    info.type = gi.type;
    info.sample_rate = gi.sample_rate;
    info.n_channels = gi.n_channels;
    info.variant = gi.model_variant;
    info.n_voices = gi.n_voices;
    llama_model *lmodel = model ? llama_go_model_get_llama_model(model) : nullptr;
    if (lmodel) {
        info.speaker_ref = mtmd_helper_get_capabilities(lmodel, mctx).audio_gen_spk_ref;
    }
    auto *s = static_cast<llama_go_speech *>(speech);
    try {
        info.tts_template = !render_prompt(s, "a", nullptr, nullptr).empty();
    } catch (const std::exception &) {
        info.tts_template = true;
    }
    return info;
}

const char *llama_go_speech_type_name(int32_t type) {
    switch (type) {
    case MTMD_GEN_AUDIO_TYPE_QWEN3TTS: return "qwen3-tts";
    case MTMD_GEN_AUDIO_TYPE_POCKETTTS: return "pocket-tts";
    case MTMD_GEN_AUDIO_TYPE_SOPRANO: return "soprano";
    case MTMD_GEN_AUDIO_TYPE_LFM3A: return "lfm3-audio";
    case MTMD_GEN_AUDIO_TYPE_CHATTERBOX: return "chatterbox";
    case MTMD_GEN_AUDIO_TYPE_DRAMA3: return "drama3";
    case MTMD_GEN_AUDIO_TYPE_ZONOS3: return "zonos3";
    case MTMD_GEN_AUDIO_TYPE_YUE2: return "yue2";
    case MTMD_GEN_AUDIO_TYPE_MINIMAX_MUSIC3: return "minimax-music3";
    case MTMD_GEN_AUDIO_TYPE_FISH_S2: return "fish-s2";
    case MTMD_GEN_AUDIO_TYPE_MOSHI: return "moshi";
    case MTMD_GEN_AUDIO_TYPE_KOKORO: return "kokoro";
    case MTMD_GEN_AUDIO_TYPE_TINY_VOCA: return "tiny-voca";
    case MTMD_GEN_AUDIO_TYPE_VOXCPM2: return "voxcpm2";
    default: return "";
    }
}

const char *llama_go_speech_voice_name(void *speech, int32_t idx) {
    if (!speech) {
        return nullptr;
    }
    return mtmd_gen_audio_voice_name(mctx_of(speech), idx);
}

///////////////////////////////////////////////////////////////////////////////
// VOICES

void *llama_go_speech_voice(void *speech, const char *name) {
    llama_go_clear_error();
    if (!speech || !name) {
        llama_go_set_error("invalid speech or voice name");
        return nullptr;
    }
    mtmd_bitmap *voice = mtmd_gen_audio_get_voice(mctx_of(speech), name);
    if (!voice) {
        llama_go_set_error(std::string("no such voice: ") + name);
    }
    return voice;
}

void *llama_go_speech_voice_from_buf(void *speech, const unsigned char *buf, size_t len) {
    llama_go_clear_error();
    if (!speech || !buf || len == 0) {
        llama_go_set_error("invalid speech or audio");
        return nullptr;
    }
    mtmd_helper_bitmap_wrapper w = mtmd_helper_bitmap_init_from_buf(
        mctx_of(speech), buf, len, false, mtmd_helper_init_opt_default());
    if (w.video_ctx) {
        mtmd_helper_video_free(w.video_ctx);
    }
    if (!w.bitmap) {
        llama_go_set_error("failed to decode the speaker reference audio");
        return nullptr;
    }
    if (!mtmd_bitmap_is_audio(w.bitmap)) {
        mtmd_bitmap_free(w.bitmap);
        llama_go_set_error("the speaker reference is not audio");
        return nullptr;
    }
    return w.bitmap;
}

char *llama_go_speech_prompt(void *speech, const char *text, const char *lang, const char *voice) {
    llama_go_clear_error();
    if (!speech || !text) {
        llama_go_set_error("invalid speech or text");
        return nullptr;
    }
    try {
        std::string prompt = render_prompt(static_cast<llama_go_speech *>(speech), text, lang, voice);
        return strdup(prompt.empty() ? text : prompt.c_str());
    } catch (const std::exception &e) {
        llama_go_set_error(std::string("failed to prepare the text to speak: ") + e.what());
        return nullptr;
    }
}

void llama_go_speech_voice_free(void *voice) {
    if (voice) {
        mtmd_bitmap_free(static_cast<mtmd_bitmap *>(voice));
    }
}

///////////////////////////////////////////////////////////////////////////////
// GENERATE

// Passes the audio produced since the last call to Go; false to stop
static int32_t deliver(mtmd_helper_gen_audio *gen, uintptr_t callback) {
    int32_t sample_rate = 0;
    const char *data = nullptr;
    size_t len = 0;
    if (mtmd_helper_gen_audio_get_output(gen, &sample_rate, &data, &len, nullptr) != 0) {
        llama_go_set_error("failed to get the generated audio");
        return -1;
    }
    if (callback == 0) {
        return 0;
    }
    // With no audio yet, the call only checks for cancellation
    return goSpeechAudio(callback, len ? reinterpret_cast<const float *>(data) : nullptr, len / sizeof(float), sample_rate) ? 0 : 1;
}

int32_t llama_go_speech_generate(void *speech, void *ctx, void *sampler,
                                 llama_go_speech_gen_params params,
                                 int32_t *out_frames) {
    llama_go_clear_error();
    if (out_frames) {
        *out_frames = 0;
    }
    if (!speech || !ctx || !sampler || !params.text) {
        llama_go_set_error("invalid speech, context, sampler or text");
        return -1;
    }
    mtmd_context *mctx = mctx_of(speech);
    llama_context *lctx = static_cast<llama_context *>(ctx);
    llama_sampler *smpl = static_cast<llama_sampler *>(sampler);

    // The pipeline reads the backbone's hidden state, and starts at position 0
    llama_set_embeddings(lctx, true);
    llama_memory_clear(llama_get_memory(lctx), true);
    llama_sampler_reset(smpl);

    // Without a speaker, a model with predefined voices speaks with the one
    // the template voice names, else the first, as llama-tts does. A template
    // voice which isn't predefined (LFM3-Audio's "male") only goes to the template
    mtmd_bitmap *default_voice = nullptr;
    std::string voice_name = (params.voice && params.voice[0]) ? params.voice : "";
    if (!params.speaker && mtmd_gen_audio_get_info(mctx).n_voices > 0) {
        if (!voice_name.empty()) {
            default_voice = mtmd_gen_audio_get_voice(mctx, voice_name.c_str());
        }
        if (!default_voice) {
            const char *name = mtmd_gen_audio_voice_name(mctx, 0);
            default_voice = name ? mtmd_gen_audio_get_voice(mctx, name) : nullptr;
            if (!default_voice) {
                llama_go_set_error("failed to load the model's default voice");
                return -1;
            }
            if (voice_name.empty()) {
                voice_name = name;
            }
        }
        params.speaker = default_voice;
    }

    // The text to speak, through the model's tts template if it has one
    std::string prompt;
    try {
        prompt = render_prompt(static_cast<llama_go_speech *>(speech), params.text, params.lang, voice_name.c_str());
    } catch (const std::exception &e) {
        llama_go_set_error(std::string("failed to prepare the text to speak: ") + e.what());
        mtmd_bitmap_free(default_voice);
        return -1;
    }
    if (prompt.empty()) {
        prompt = params.text;
    }

    mtmd_helper_gen_audio *gen = mtmd_helper_gen_audio_init(lctx, mctx);
    if (!gen) {
        llama_go_set_error("the context cannot run this model's audio generation (too small?)");
        mtmd_bitmap_free(default_voice);
        return -1;
    }

    mtmd_helper_gen_audio_inp inp = mtmd_helper_gen_audio_inp_default();
    inp.stream = params.stream;
    inp.seq_id = 0;
    inp.prompt = prompt.c_str();
    inp.prompt_len = prompt.size();
    inp.speaker_ref = static_cast<mtmd_bitmap *>(params.speaker);
    inp.speaker_ref_text = (params.speaker_text && params.speaker_text[0]) ? params.speaker_text : nullptr;
    inp.lang = (params.lang && params.lang[0]) ? params.lang : nullptr;
    inp.top_k = params.top_k;
    inp.top_p = params.top_p;
    inp.temp = params.temp;
    inp.seed = params.seed;
    inp.speed = params.speed;
    inp.loudness = params.loudness;
    inp.cfg_scale = params.cfg_scale;
    inp.flow_steps = params.flow_steps;
    inp.out_type = MTMD_HELPER_GEN_AUDIO_OUTTYPE_PCM;

    int32_t result = 0;
    int32_t n_frames = 0;
    switch (mtmd_helper_gen_audio_set_input(gen, &inp)) {
    case 0:
        break;
    case 2:
        llama_go_set_error("an option is not supported by this model (speed, loudness, cfg_scale or flow_steps)");
        result = -1;
        break;
    default:
        llama_go_set_error("invalid input for this model");
        result = -1;
    }

    // Stage 1: the prompt through the backbone
    while (result == 0) {
        if (params.callback && !goSpeechAudio(params.callback, nullptr, 0, 0)) {
            result = 1; // cancelled
            break;
        }
        int32_t remaining = mtmd_helper_gen_audio_step_prompt(gen, llama_n_batch(lctx));
        if (remaining < 0) {
            llama_go_set_error("prompt processing failed");
            result = -1;
        } else if (remaining == 0) {
            break;
        }
    }

    // Stages 2 and 3: one frame at a time, from the sampled token and hidden state
    if (result == 0) {
        const int32_t n_model = mtmd_helper_gen_audio_max_frames(gen);
        const int32_t n_max = params.max_frames > 0 ? params.max_frames : n_model > 0 ? n_model : INT32_MAX;
        llama_token sampled = llama_sampler_sample(smpl, lctx, -1);
        const float *h_state = llama_get_embeddings_ith(lctx, -1);
        bool stop = false;
        while (!stop && n_frames < n_max) {
            const float *h_next = nullptr;
            if (mtmd_helper_gen_audio_step_gen(gen, sampled, h_state, &h_next, &stop) != 0) {
                llama_go_set_error("audio generation failed at frame " + std::to_string(n_frames));
                result = -1;
                break;
            }
            if (!h_next) {
                break;
            }
            n_frames++;
            h_state = h_next;
            if (params.stream) {
                if ((result = deliver(gen, params.callback)) != 0) {
                    break;
                }
            } else if (params.callback && !goSpeechAudio(params.callback, nullptr, 0, 0)) {
                result = 1; // cancelled
                break;
            }
            sampled = llama_sampler_sample(smpl, lctx, -1);
        }
    }

    // The rest of the audio
    if (result == 0) {
        if (params.stream && mtmd_helper_gen_audio_flush(gen) != 0) {
            llama_go_set_error("failed to flush the generated audio");
            result = -1;
        } else {
            result = deliver(gen, params.callback);
        }
    }

    mtmd_helper_gen_audio_free(gen);
    mtmd_bitmap_free(default_voice);
    if (out_frames) {
        *out_frames = n_frames;
    }
    return result;
}
