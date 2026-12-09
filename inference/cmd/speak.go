package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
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
	Name     string   `arg:"" name:"model-or-voice" help:"Model id, such as Kokoro-82M-F32, or a voice, such as af_heart, which a model speaks in."`
	Text     []string `arg:"" name:"text" help:"Text to speak, or - for standard input, or @ and a file's path."`
	Model    string   `name:"model" help:"Model which speaks in the voice, rather than the first of its models which is pulled."`
	Language string   `name:"language" help:"Language of the text (two-letter code)."`
	Speed    float32  `name:"speed" help:"Speed of the speech, where 1 is the model's pace."`
	Seed     *uint32  `name:"seed" help:"Seed of the sampling, or a random one."`
	Out      string   `name:"out" short:"o" help:"File to write the audio to, in the format of its extension: .wav, .mp3, .opus or .ogg, .flac, or .pcm, signed 16-bit little-endian samples. Or - for standard output, as WAV, which is the default when it isn't a terminal."`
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
	text, err := cmd.text()
	if err != nil {
		return err
	}
	format, err := cmd.format()
	if err != nil {
		return err
	}

	// The audio goes to the file, or standard output for -, or when there's
	// no file and it isn't a terminal
	var w io.Writer = stdout
	switch cmd.Out {
	case "-":
	case "":
		if isTerminal(stdout) {
			return httpresponse.ErrBadRequest.With("the output is a terminal: write the audio to a file with --out, or - for standard output")
		}
	default:
		f, err := os.Create(cmd.Out)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	width := ctx.IsTerm()
	req := schema.SpeakRequest{Text: text, Language: cmd.Language, Speed: cmd.Speed, Seed: cmd.Seed, Format: format}
	return WithClient(ctx, "inference.SpeakCmd", func(ctx context.Context, client *httpclient.Client) error {
		var err error
		if req.Model, req.Voice, err = cmd.resolve(ctx, client); err != nil {
			return err
		} else if err := pull(ctx, client, req.Model, width); err != nil {
			return err
		}
		_, err = client.Speak(ctx, req, w)
		return err
	})
}

// format returns the format of the audio, from the file's extension, or
// WAV for standard output or a file without an extension. Returns
// ErrBadRequest for an extension which isn't a format's.
func (cmd *SpeakCmd) format() (string, error) {
	if cmd.Out == "" || cmd.Out == "-" {
		return schema.FormatWAV, nil
	}
	switch ext := strings.ToLower(filepath.Ext(cmd.Out)); ext {
	case "", ".wav":
		return schema.FormatWAV, nil
	case ".mp3":
		return schema.FormatMP3, nil
	case ".opus", ".ogg", ".oga":
		return schema.FormatOpus, nil
	case ".flac":
		return schema.FormatFLAC, nil
	case ".pcm", ".raw":
		return schema.FormatPCM, nil
	default:
		return "", httpresponse.ErrBadRequest.Withf("can't write audio as %q: the formats are .wav, .mp3, .opus, .ogg, .flac and .pcm", ext)
	}
}

// text returns the text to speak: its arguments, or standard input for -,
// or a file's contents for @ and its path
func (cmd *SpeakCmd) text() (string, error) {
	text := strings.Join(cmd.Text, " ")
	var data []byte
	var err error
	switch {
	case text == "-":
		data, err = io.ReadAll(os.Stdin)
	case len(cmd.Text) == 1 && strings.HasPrefix(text, "@") && len(text) > 1:
		data, err = os.ReadFile(text[1:])
	default:
		return text, nil
	}
	return string(data), err
}

// resolve returns the model and voice to speak in: the name is a model, in
// its default voice, or else a voice, in the model given, or else the first
// of its models which is pulled, or else its first
func (cmd *SpeakCmd) resolve(ctx context.Context, client *httpclient.Client) (string, string, error) {
	if cmd.Model == "" {
		if _, err := client.GetModel(ctx, cmd.Name); err == nil {
			return cmd.Name, "", nil
		} else if response, ok := errors.AsType[httpresponse.ErrResponse](err); !ok || response.Code != http.StatusNotFound {
			return "", "", err
		}
	}

	// The models which speak in the voice: a model's own first
	voices, err := client.ListVoices(ctx, schema.VoiceListRequest{Model: cmd.Model})
	if err != nil {
		return "", "", err
	}
	var models []string
	name := cmd.Name
	for _, v := range voices.Body {
		if strings.EqualFold(v.Name, cmd.Name) {
			if len(models) == 0 {
				name = v.Name // As it's listed, as a model's own voices don't ignore case
			}
			for _, model := range v.Models {
				if !slices.Contains(models, model) {
					models = append(models, model)
				}
			}
		}
	}
	switch {
	case len(models) == 0 && cmd.Model != "":
		return "", "", httpresponse.ErrNotFound.Withf("model %q doesn't speak in voice %q", cmd.Model, cmd.Name)
	case len(models) == 0:
		return "", "", httpresponse.ErrNotFound.Withf("no model or voice %q", cmd.Name)
	case len(models) == 1:
		return models[0], name, nil
	}

	// The first which is pulled, or else the first
	list, err := client.ListModels(ctx, schema.ModelListRequest{})
	if err != nil {
		return "", "", err
	}
	for _, model := range models {
		for _, m := range list.Body {
			if m.Id == model && m.Path != "" {
				return model, name, nil
			}
		}
	}
	return models[0], name, nil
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
