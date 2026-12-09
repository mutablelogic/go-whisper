package llamacpp

/*
#include <mtmd-helper.h>
*/
import "C"

import (
	"bytes"
	"time"
	"unsafe"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// AudioFormat is the format of an audio file which libmtmd decodes
type AudioFormat string

// AudioMeta is what's known of an audio file from its headers, without
// decoding it
type AudioMeta struct {
	Format     AudioFormat   `json:"format"`             // wav, mp3 or flac
	SampleRate int           `json:"sample_rate"`        // At the file's own rate, which is resampled to a model's
	Duration   time.Duration `json:"duration,omitempty"` // Zero when it isn't known
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	AudioWAV  AudioFormat = "wav"
	AudioMP3  AudioFormat = "mp3"
	AudioFLAC AudioFormat = "flac"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// ReadAudioMeta returns the format, sample rate and duration of the audio
// file in data, which is WAV, MP3 or FLAC, from its headers, or for MP3 a
// scan of its frames, as libmtmd reads it. It's what Speech.SpeakerFromAudio
// decodes, which is resampled to the model's rate, and downmixed to mono.
// Returns ErrInvalidArgument when it isn't one of these, or can't be read.
func ReadAudioMeta(data []byte) (*AudioMeta, error) {
	// Only audio is passed to libmtmd, which would otherwise try other
	// media, such as video, with ffprobe
	format := audioFormat(data)
	if format == "" {
		return nil, ErrInvalidArgument.With("not a WAV, MP3 or FLAC file")
	}

	var meta C.mtmd_helper_media_meta
	if C.mtmd_helper_get_media_meta((*C.uchar)(unsafe.Pointer(&data[0])), C.size_t(len(data)), C.mtmd_helper_init_opt_default(), &meta) != 0 || meta._type != C.MTMD_HELPER_MEDIA_TYPE_AUDIO || meta.sample_rate <= 0 {
		return nil, ErrInvalidArgument.Withf("can't read the %s file", format)
	}
	result := &AudioMeta{Format: format, SampleRate: int(meta.sample_rate)}
	if meta.duration > 0 {
		result.Duration = time.Duration(float64(meta.duration) * float64(time.Second))
	}
	return result, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// audioFormat returns the format of the audio file, as libmtmd's
// is_audio_file recognises it, or empty when it isn't one
func audioFormat(data []byte) AudioFormat {
	switch {
	case len(data) < 12:
		return ""
	case bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE")):
		return AudioWAV
	case bytes.HasPrefix(data, []byte("fLaC")):
		return AudioFLAC
	case bytes.HasPrefix(data, []byte("ID3")) || (data[0] == 0xFF && data[1]&0xE0 == 0xE0):
		return AudioMP3
	default:
		return ""
	}
}
