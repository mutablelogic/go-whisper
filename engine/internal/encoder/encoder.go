// Package encoder writes speech, as it's made, in an audio format: WAV and
// PCM as they are, and MP3, Opus and FLAC encoded with go-media
package encoder

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"

	// Packages
	frame "github.com/mutablelogic/go-media/frame"
	profile "github.com/mutablelogic/go-media/profile/schema"
	ff "github.com/mutablelogic/go-media/sys/ffmpeg80"
	writer "github.com/mutablelogic/go-media/writer"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Encoder writes float32 samples, their channels interleaved, in a format
type Encoder struct {
	w          io.Writer
	format     string
	sampleRate int
	channels   int
	media      *writer.Writer // For the formats go-media encodes
	buf        []byte         // For WAV and PCM
}

// stream is the writer go-media writes to. A muxer seeks back to fill in
// what it knows at the end, such as FLAC's STREAMINFO, and go-media takes a
// writer to seek, so the stream takes seeks and drops what's written away
// from its end: the audio's sent as it's made, so can't be written over.
type stream struct {
	w      io.Writer
	n, pos int64 // Bytes written, and where the muxer is
}

// codec is how go-media encodes a format
type codec struct {
	output       string // Its muxer
	codec        string
	sampleFormat string
	sampleRate   int    // Or zero for the speech's
	bitrate      uint64 // In bits per second, or zero for the codec's default
	options      string // Of the muxer, as JSON
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// codecs are the formats go-media encodes: MP3 and Opus at bitrates for
// speech, and Opus at 48 kHz, which is a rate it takes, as the speech's may
// not be. MP3 has no Xing header, whose frame count is filled in at the end,
// as the audio is sent as it's made, and a player such as QuickTime takes a
// count of zero for no audio.
var codecs = map[string]codec{
	schema.FormatMP3:  {output: "mp3", codec: "libmp3lame", sampleFormat: "fltp", bitrate: 64000, options: `{"write_xing":0}`},
	schema.FormatOpus: {output: "ogg", codec: "libopus", sampleFormat: "flt", sampleRate: 48000, bitrate: 32000},
	schema.FormatFLAC: {output: "flac", codec: "flac", sampleFormat: "s16"},
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// Check returns ErrBadRequest when the format, which is WAV when it's
// empty, isn't one of the formats, or can't be encoded, as its encoder or
// muxer isn't built in
func Check(format string) error {
	switch format {
	case "", schema.FormatWAV, schema.FormatPCM:
		return nil
	}
	c, ok := codecs[format]
	switch {
	case !ok:
		return httpresponse.ErrBadRequest.Withf("format %q isn't one of %v", format, schema.Formats)
	case profile.OutputWithName(c.output) == nil:
		return httpresponse.ErrBadRequest.Withf("can't encode %s: no %s muxer", format, c.output)
	case ff.AVCodec_find_encoder_by_name(c.codec) == nil:
		return httpresponse.ErrBadRequest.Withf("can't encode %s: no %s encoder", format, c.codec)
	}
	return nil
}

// New returns an encoder which writes to w, in the format, which is WAV
// when it's empty, at the sample rate, with the channels. A WAV's header is
// written first, with the most its sizes can hold, as the length isn't
// known. Returns ErrBadRequest when the format isn't one of the formats, or
// can't be encoded, as its encoder isn't built in.
func New(w io.Writer, format string, sampleRate, channels int) (*Encoder, error) {
	if format == "" {
		format = schema.FormatWAV
	}
	if sampleRate <= 0 || channels <= 0 {
		return nil, httpresponse.ErrInternalError.Withf("sample rate %d, channels %d", sampleRate, channels)
	}
	e := &Encoder{w: w, format: format, sampleRate: sampleRate, channels: channels}
	switch format {
	case schema.FormatWAV:
		if _, err := w.Write(wavHeader(uint32(sampleRate), uint16(channels))); err != nil {
			return nil, err
		}
	case schema.FormatPCM:
	default:
		if err := Check(format); err != nil {
			return nil, err
		}
		media, err := codecs[format].writer(w, sampleRate, channels)
		if err != nil {
			return nil, httpresponse.ErrBadRequest.Withf("can't encode %s: %v", format, err)
		}
		e.media = media
	}
	return e, nil
}

// Close writes what's left of the audio, such as the encoder's last frames
// and the format's trailer
func (e *Encoder) Close() error {
	if e.media == nil {
		return nil
	}
	err := e.media.Close()
	e.media = nil
	return err
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Write writes the samples, their channels interleaved
func (e *Encoder) Write(samples []float32) error {
	if len(samples) == 0 {
		return nil
	} else if e.media != nil {
		return e.encode(samples)
	}

	// WAV and PCM are signed 16-bit little-endian samples
	e.buf = e.buf[:0]
	for _, sample := range samples {
		e.buf = binary.LittleEndian.AppendUint16(e.buf, uint16(int16(math.Round(float64(max(-1, min(1, sample)))*math.MaxInt16))))
	}
	_, err := e.w.Write(e.buf)
	return err
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// writer returns a go-media writer of the codec, to w, which resamples the
// speech's samples to what the codec takes
func (c codec) writer(w io.Writer, sampleRate, channels int) (*writer.Writer, error) {
	output := profile.OutputWithName(c.output)
	if output == nil {
		return nil, errors.New("no muxer")
	}
	if c.options != "" {
		output.Opts = json.RawMessage(c.options)
	}
	audio, err := profile.NewAudioProfile(c.codec)
	if err != nil {
		return nil, err
	}
	rate := c.sampleRate
	if rate == 0 {
		rate = sampleRate
	}
	if err := audio.Set(profile.OptionSampleRate, uint64(rate)); err != nil {
		return nil, err
	} else if err := audio.Set(profile.OptionSampleFormat, c.sampleFormat); err != nil {
		return nil, err
	} else if err := audio.Set(profile.OptionChannelLayout, layout(channels)); err != nil {
		return nil, err
	}
	if c.bitrate > 0 {
		if err := audio.Set(profile.OptionAudioBitrate, c.bitrate); err != nil {
			return nil, err
		}
	}
	return writer.NewWriter(&stream{w: w}, output, writer.WithProfile(0, audio))
}

// Write writes what's at the end, and drops the rest
func (s *stream) Write(data []byte) (int, error) {
	if s.pos != s.n {
		s.pos += int64(len(data))
		return len(data), nil
	}
	n, err := s.w.Write(data)
	s.n += int64(n)
	s.pos = s.n
	return n, err
}

// Read reads nothing: go-media reads a writer which can be read
func (s *stream) Read([]byte) (int, error) {
	return 0, io.EOF
}

// Seek moves where the muxer is
func (s *stream) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += s.pos
	case io.SeekEnd:
		offset += s.n
	default:
		return 0, errors.New("invalid whence")
	}
	if offset < 0 {
		return 0, errors.New("negative position")
	}
	s.pos = offset
	return offset, nil
}

// encode encodes the samples as a frame, which go-media resamples and
// cuts into the codec's frames
func (e *Encoder) encode(samples []float32) error {
	f, err := frame.NewAudioFrame(0)
	if err != nil {
		return err
	}
	defer f.Close()
	f.SetSampleFormat(ff.AVUtil_get_sample_fmt("flt"))
	f.SetSampleRate(e.sampleRate)
	var ch ff.AVChannelLayout
	ff.AVUtil_channel_layout_default(&ch, e.channels)
	if err := f.SetChannelLayout(ch); err != nil {
		return err
	}
	f.SetNumSamples(len(samples) / e.channels)
	if err := f.AllocateBuffers(); err != nil {
		return err
	}
	copy(f.Float32(0), samples)
	return e.media.Encode(f)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// layout returns the name of the channels' layout
func layout(channels int) string {
	switch channels {
	case 1:
		return "mono"
	case 2:
		return "stereo"
	default:
		var ch ff.AVChannelLayout
		ff.AVUtil_channel_layout_default(&ch, channels)
		name, _ := ff.AVUtil_channel_layout_describe(&ch)
		return name
	}
}

// wavHeader returns the header of a WAV of 16-bit samples, whose sizes are
// the most they can be, as the audio's length isn't known when it starts
func wavHeader(sampleRate uint32, channels uint16) []byte {
	header := make([]byte, 0, 44)
	header = append(header, "RIFF"...)
	header = binary.LittleEndian.AppendUint32(header, math.MaxUint32)
	header = append(header, "WAVEfmt "...)
	header = binary.LittleEndian.AppendUint32(header, 16)
	header = binary.LittleEndian.AppendUint16(header, 1) // PCM
	header = binary.LittleEndian.AppendUint16(header, channels)
	header = binary.LittleEndian.AppendUint32(header, sampleRate)
	header = binary.LittleEndian.AppendUint32(header, sampleRate*uint32(channels)*2)
	header = binary.LittleEndian.AppendUint16(header, channels*2)
	header = binary.LittleEndian.AppendUint16(header, 16)
	header = append(header, "data"...)
	return binary.LittleEndian.AppendUint32(header, math.MaxUint32)
}
