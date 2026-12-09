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
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	tui "github.com/mutablelogic/go-server/pkg/tui"
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

type SpeakCommands struct {
	Speak       SpeakCmd       `cmd:"" name:"speak" help:"Speak text, writing the audio as it's spoken." group:"SPEECH"`
	VoiceList   VoiceListCmd   `cmd:"" name:"voices" help:"List the voices models speak in: their own, and stored voices, which models which clone voices speak in." group:"SPEECH"`
	VoiceGet    VoiceGetCmd    `cmd:"" name:"voice" help:"Get a stored voice." group:"SPEECH"`
	VoiceCreate VoiceCreateCmd `cmd:"" name:"voice-create" help:"Store a voice, from a clip of 3 to 30 seconds of someone speaking." group:"SPEECH"`
	VoiceUpdate VoiceUpdateCmd `cmd:"" name:"voice-update" help:"Replace a stored voice's description, transcript and language." group:"SPEECH"`
	VoiceDelete VoiceDeleteCmd `cmd:"" name:"voice-delete" help:"Delete a stored voice." group:"SPEECH"`
}

type SpeakCmd struct {
	Model    string   `arg:"" name:"model" help:"Model id, such as Kokoro-82M-F32."`
	Text     []string `arg:"" name:"text" help:"Text to speak, or - for standard input."`
	Voice    string   `name:"voice" help:"Voice of the model's, or a stored voice, which it clones."`
	Language string   `name:"language" help:"Language of the text (two-letter code)."`
	Speed    float32  `name:"speed" help:"Speed of the speech, where 1 is the model's pace."`
	Seed     *uint32  `name:"seed" help:"Seed of the sampling, or a random one."`
	Format   string   `name:"format" enum:"wav,pcm" default:"wav" help:"Format of the audio: wav, or pcm, signed 16-bit little-endian samples (${enum})."`
	Out      string   `name:"out" short:"o" help:"File to write the audio to, or standard output when it isn't a terminal."`
}

type VoiceListCmd struct {
	schema.VoiceListRequest
}

type VoiceGetCmd struct {
	Name string `arg:"" name:"name" help:"Voice name."`
}

type VoiceCreateCmd struct {
	Name string `arg:"" name:"name" help:"Voice name: a letter, then letters, digits, underscores or hyphens."`
	Path string `arg:"" name:"file" help:"WAV, MP3 or FLAC file, or - for standard input."`
	schema.VoiceMeta
}

type VoiceUpdateCmd struct {
	Name string `arg:"" name:"name" help:"Voice name."`
	schema.VoiceMeta
}

type VoiceDeleteCmd struct {
	Name string `arg:"" name:"name" help:"Voice name."`
}

// voiceRow is a voice, as a row of a table
type voiceRow struct {
	*schema.Voice
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Run speaks the text, writing the audio to the file, or standard output
func (cmd *SpeakCmd) Run(ctx server.Cmd) error {
	text := strings.Join(cmd.Text, " ")
	if text == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		text = string(data)
	}

	// The audio goes to the file, or to standard output when it isn't a
	// terminal
	var w io.Writer = stdout
	if cmd.Out != "" {
		f, err := os.Create(cmd.Out)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	} else if ctx.IsTerm() > 0 {
		return httpresponse.ErrBadRequest.With("the output is a terminal: write the audio to a file with --out")
	}
	req := schema.SpeakRequest{Model: cmd.Model, Text: text, Voice: cmd.Voice, Language: cmd.Language, Speed: cmd.Speed, Seed: cmd.Seed, Format: cmd.Format}
	return WithClient(ctx, "inference.SpeakCmd", func(ctx context.Context, client *httpclient.Client) error {
		_, err := client.Speak(ctx, req, w)
		return err
	})
}

// Run lists the voices as a table, with a summary
func (cmd *VoiceListCmd) Run(ctx server.Cmd) error {
	width, debug := ctx.IsTerm(), ctx.IsDebug()
	return WithClient(ctx, "inference.VoiceListCmd", func(ctx context.Context, client *httpclient.Client) error {
		voices, err := client.ListVoices(ctx, cmd.VoiceListRequest)
		if err != nil {
			return err
		} else if debug {
			_, err := fmt.Fprintln(stdout, voices)
			return err
		}
		rows := make([]voiceRow, 0, len(voices.Body))
		for _, v := range voices.Body {
			rows = append(rows, voiceRow{v})
		}
		if _, err := tui.TableFor[voiceRow](tui.SetWidth(width)).Write(stdout, rows...); err != nil {
			return err
		}
		_, err = tui.TableSummary("voices", uint(voices.Count), uint(len(rows)), cmd.Offset, cmd.Limit).Write(stdout)
		return err
	})
}

// Run prints the voice
func (cmd *VoiceGetCmd) Run(ctx server.Cmd) error {
	return WithClient(ctx, "inference.VoiceGetCmd", func(ctx context.Context, client *httpclient.Client) error {
		v, err := client.GetVoice(ctx, cmd.Name)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, v)
		return err
	})
}

// Run stores the voice
func (cmd *VoiceCreateCmd) Run(ctx server.Cmd) error {
	var r io.Reader = os.Stdin
	if cmd.Path != "-" {
		f, err := os.Open(cmd.Path)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	}
	debug := ctx.IsDebug()
	return WithClient(ctx, "inference.VoiceCreateCmd", func(ctx context.Context, client *httpclient.Client) error {
		v, err := client.CreateVoice(ctx, cmd.Name, cmd.VoiceMeta, r)
		if err != nil {
			return err
		} else if debug {
			_, err = fmt.Fprintln(stdout, v)
		} else {
			_, err = fmt.Fprintf(stdout, "Stored voice %s (%.1fs)\n", v.Name, v.Duration)
		}
		return err
	})
}

// Run updates the voice
func (cmd *VoiceUpdateCmd) Run(ctx server.Cmd) error {
	return WithClient(ctx, "inference.VoiceUpdateCmd", func(ctx context.Context, client *httpclient.Client) error {
		v, err := client.UpdateVoice(ctx, cmd.Name, cmd.VoiceMeta)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, v)
		return err
	})
}

// Run deletes the voice
func (cmd *VoiceDeleteCmd) Run(ctx server.Cmd) error {
	debug := ctx.IsDebug()
	return WithClient(ctx, "inference.VoiceDeleteCmd", func(ctx context.Context, client *httpclient.Client) error {
		v, err := client.DeleteVoice(ctx, cmd.Name)
		if err != nil {
			return err
		} else if debug {
			_, err = fmt.Fprintln(stdout, v)
		} else {
			_, err = fmt.Fprintln(stdout, "Deleted voice", v.Name)
		}
		return err
	})
}

///////////////////////////////////////////////////////////////////////////////
// TABLE

func (voiceRow) Header() []string {
	return []string{"Name", "Models", "Language", "Duration", "Description", "Created"}
}

func (voiceRow) Width(int) int {
	return 0
}

func (v voiceRow) Cell(col int) tui.CellText {
	switch col {
	case 0:
		return v.Name
	case 1:
		return strings.Join(v.Models, ", ")
	case 2:
		return v.Language
	case 3:
		if v.File == "" {
			return "" // A model's own voice
		}
		return fmt.Sprintf("%.1fs", v.Duration)
	case 4:
		return v.Description
	case 5:
		if v.CreatedAt.IsZero() {
			return ""
		}
		return v.CreatedAt.Local().Format(time.DateTime)
	default:
		return ""
	}
}
