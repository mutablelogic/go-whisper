#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

///////////////////////////////////////////////////////////////////////////////
// SPEECH GENERATION
//
// Text to speech through libmtmd's audio generation: a text model (the
// backbone) and its mmproj (the audio pipeline and vocoder, and any voices).
// The mtmd API is experimental upstream and may change with llama.cpp.

typedef struct {
    bool use_gpu;      // run the audio pipeline on the GPU
    int32_t n_threads; // threads for the audio pipeline (0 = default)
} llama_go_speech_params;

typedef struct {
    int32_t type;          // pipeline (mtmd_gen_audio_type), 0 = none
    int32_t sample_rate;   // output sample rate in Hz
    int32_t n_channels;    // output channels, interleaved
    const char *variant;   // weight variant, may be NULL
    int32_t n_voices;      // predefined voices
    bool speaker_ref;      // accepts a speaker reference for voice cloning
    bool tts_template;     // renders text with the model's tts template
} llama_go_speech_info;

typedef struct {
    const char *text;         // text to speak
    const char *lang;         // language, NULL or empty for the model default
    const char *voice;        // voice name for the tts template, NULL or empty for the default
    void *speaker;            // voice or speaker reference, may be NULL
    const char *speaker_text; // transcript of the speaker reference, may be NULL
    int32_t top_k;
    float top_p;
    float temp;               // audio frame temperature, < 0 = model default
    uint32_t seed;            // UINT32_MAX = random
    float speed;              // 1.0 = the model's pace
    float loudness;           // LUFS < 0, 0 = the model's loudness
    float cfg_scale;          // 0 = the model's
    int32_t flow_steps;       // 0 = the model's
    int32_t max_frames;       // 0 = the model's limit
    bool stream;              // deliver audio as it is generated
    uintptr_t callback;       // Go callback handle, receives the PCM audio
} llama_go_speech_gen_params;

void *llama_go_speech_init(void *model, const char *mmproj_path, llama_go_speech_params params);
void llama_go_speech_free(void *speech);

llama_go_speech_info llama_go_speech_get_info(void *speech, void *model);
const char *llama_go_speech_type_name(int32_t type);

// Predefined voice name, NULL when idx is out of range; 0 is the default
const char *llama_go_speech_voice_name(void *speech, int32_t idx);

// A predefined voice, or a speaker reference decoded from an audio file in
// memory (WAV, MP3, FLAC); free with llama_go_speech_voice_free
void *llama_go_speech_voice(void *speech, const char *name);
void *llama_go_speech_voice_from_buf(void *speech, const unsigned char *buf, size_t len);
void llama_go_speech_voice_free(void *voice);

// The prompt the model is given for text: its tts template rendered (for
// Kokoro, phonemes), or the text. Free with free(); NULL on error.
char *llama_go_speech_prompt(void *speech, const char *text, const char *lang, const char *voice);

// Generate speech with the context (which must belong to the speech's model)
// and sampler for the backbone tokens. The context's memory is cleared first.
// Calls back with float32 PCM, once at the end or as it is generated (stream).
// Returns 0 on success, 1 when the callback stopped it, -1 on error.
int32_t llama_go_speech_generate(void *speech, void *ctx, void *sampler,
                                 llama_go_speech_gen_params params,
                                 int32_t *out_frames);

#ifdef __cplusplus
}
#endif
