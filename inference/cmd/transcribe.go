package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	// Packages
	server "github.com/mutablelogic/go-server"
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

type TranscribeCommands struct {
	Transcribe TranscribeCmd `cmd:"" name:"transcribe" help:"Transcribe audio, printing each segment as it's transcribed." group:"TRANSCRIPTION"`
	Translate  TranslateCmd  `cmd:"" name:"translate" help:"Translate audio into English, printing each segment as it's translated." group:"TRANSCRIPTION"`
}

type TranslateCmd struct {
	Model       string         `arg:"" name:"model" help:"Model id, such as ggml-tiny.en."`
	Path        string         `arg:"" name:"file" help:"Audio file, or - for standard input."`
	Language    string         `name:"language" help:"Language of the audio (two-letter code), which is detected when it isn't given."`
	Prompt      string         `name:"prompt" help:"Text to guide the model's style, such as names."`
	Temperature *float64       `name:"temperature" help:"Sampling temperature (0-1)."`
	Window      *time.Duration `name:"window" help:"The longest audio the model runs on at once, cut at a pause, which is the server's when it isn't given."`
	Gap         *time.Duration `name:"gap" help:"The shortest silence which ends a window, so its text is returned, which is the server's when it isn't given."`
	Format      string         `name:"format" enum:"segments,text,srt,vtt" default:"segments" help:"Print each segment with its times, or the text, or subtitles, in SRT or WebVTT format, whose cues are segments joined to be read, ending where the speaker or language changes, and a new speaker's cue starting with >>. WebVTT has a note with the model and language, and marks a cue in another language (${enum})."`
}

type TranscribeCmd struct {
	TranslateCmd
	Diarize bool `name:"diarize" help:"Mark where the speaker changes, with a model which diarizes."`
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Run transcribes the audio, printing each segment as it's transcribed, once
// the model is pulled
func (cmd *TranscribeCmd) Run(ctx server.Cmd) error {
	req := schema.TranscribeRequest{TranslateRequest: cmd.request()}
	if cmd.Diarize {
		req.Diarize = &cmd.Diarize
	}
	width := ctx.IsTerm()
	return cmd.run(ctx, "inference.TranscribeCmd", func(ctx context.Context, client *httpclient.Client, r io.Reader, fn httpclient.SegmentFn) (*schema.Transcription, error) {
		if err := pull(ctx, client, req.Model, width); err != nil {
			return nil, err
		}
		return client.Transcribe(ctx, r, req, fn)
	})
}

// Run translates the audio, printing each segment as it's translated, once
// the model is pulled
func (cmd *TranslateCmd) Run(ctx server.Cmd) error {
	req := cmd.request()
	width := ctx.IsTerm()
	return cmd.run(ctx, "inference.TranslateCmd", func(ctx context.Context, client *httpclient.Client, r io.Reader, fn httpclient.SegmentFn) (*schema.Transcription, error) {
		if err := pull(ctx, client, req.Model, width); err != nil {
			return nil, err
		}
		return client.Translate(ctx, r, req, fn)
	})
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// request returns the request of the command's values
func (cmd *TranslateCmd) request() schema.TranslateRequest {
	req := schema.TranslateRequest{Model: cmd.Model, Temperature: cmd.Temperature, Window: cmd.Window, Gap: cmd.Gap}
	if cmd.Language != "" {
		req.Language = &cmd.Language
	}
	if cmd.Prompt != "" {
		req.Prompt = &cmd.Prompt
	}
	return req
}

// run opens the audio, and calls fn with it, printing each segment as it
// arrives, in the format, or the transcription when debugging
func (cmd *TranslateCmd) run(ctx server.Cmd, span string, fn func(context.Context, *httpclient.Client, io.Reader, httpclient.SegmentFn) (*schema.Transcription, error)) error {
	debug := ctx.IsDebug()
	var p printer
	if !debug {
		var err error
		if p, err = newPrinter(stdout, cmd.Format, cmd.Model); err != nil {
			return err
		}
	}
	r, err := open(cmd.Path)
	if err != nil {
		return err
	}
	defer r.Close()
	return WithClient(ctx, span, func(ctx context.Context, client *httpclient.Client) error {
		var segment httpclient.SegmentFn
		if p != nil {
			segment = p.Segment
		}
		result, err := fn(ctx, client, r, segment)
		if err != nil {
			// The segments which arrived are printed, with the error
			if p != nil {
				_ = p.Close()
			}
			return err
		} else if debug {
			_, err = fmt.Fprintln(stdout, result)
			return err
		}
		return p.Close()
	})
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// open returns the file at the path, or standard input for -
func open(path string) (io.ReadCloser, error) {
	if path == "-" {
		return io.NopCloser(os.Stdin), nil
	}
	return os.Open(path)
}

// line returns a segment as a line: its times, and its text, with a mark
// where the speaker changes after it
func line(s *schema.Segment) string {
	text := strings.TrimSpace(s.Text)
	if s.SpeakerTurn {
		text += " [speaker turn]"
	}
	return fmt.Sprintf("[%s --> %s] %s", timestamp(s.Start), timestamp(s.End), text)
}

// timestamp returns a time as minutes, seconds and milliseconds, with hours
// when there are any
func timestamp(t schema.Timestamp) string {
	d := time.Duration(t).Round(time.Millisecond)
	h, m, s, ms := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60, int(d.Milliseconds())%1000
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d.%03d", h, m, s, ms)
	}
	return fmt.Sprintf("%02d:%02d.%03d", m, s, ms)
}
