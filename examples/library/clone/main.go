// Speak text in a cloned voice, without a server: the voice is stored from
// a clip of 3 to 30 seconds of someone speaking, with what they say, and a
// model which clones voices, Qwen3-TTS, speaks in it. The audio is written
// to a file in the format of its extension: .wav, .mp3, .opus, .flac or
// .pcm. The model, about 1.5 GB, is pulled into the data folder first, when
// it isn't.
//
//	go run ./examples/library/clone -clip samples/jfk.wav \
//	  -transcript "And so my fellow Americans, ask not what your country can do for you" \
//	  -o clone.mp3 "Ask what you can do for go-whisper."
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	llamacpp "github.com/mutablelogic/go-whisper/engine/llamacpp"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
	task "github.com/mutablelogic/go-whisper/task"
	file "github.com/mutablelogic/go-whisper/task/store/file"
	voice "github.com/mutablelogic/go-whisper/voice"
)

// audioFile writes the audio to a file. Start is called before the first
// write, with the audio's sample rate and channels.
type audioFile struct {
	*os.File
}

func (f audioFile) Start(_ context.Context, sampleRate, channels int) error {
	fmt.Printf("%s: %d Hz, %d channel(s)\n", f.Name(), sampleRate, channels)
	return nil
}

func main() {
	model := flag.String("model", "Qwen3-TTS-12Hz-1.7B-Base-Q4_K_M", "Model id, of a model which clones voices")
	name := flag.String("voice", "clip", "Name to store the voice as")
	clip := flag.String("clip", "samples/jfk.wav", "WAV, MP3 or FLAC clip of the voice")
	transcript := flag.String("transcript", "", "What the clip says, which helps the model clone it")
	language := flag.String("language", "en", "The clip's language")
	out := flag.String("o", "clone.wav", "File to write the audio to")
	data := flag.String("data", "build/examples", "Folder for models, voices and task records")
	flag.Parse()
	if flag.NArg() == 0 {
		log.Fatal("usage: clone [-model id] [-voice name] [-clip file] [-transcript text] [-o file] [-data folder] <text>")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	// The native libraries log to stderr, unless they're given a function:
	// this one logs only their errors
	ggml.SetLog(func(level ggml.LogLevel, source, text string) {
		if level == ggml.LogLevelError {
			log.Printf("%s: %s", source, text)
		}
	})

	// An engine for llama.cpp's text to speech models, which loads them from
	// the cache, and a store of voices
	models := filepath.Join(*data, "models")
	engine, err := llamacpp.New(models)
	if err != nil {
		log.Fatal(err)
	}
	voices, err := voice.New(filepath.Join(*data, "voices"))
	if err != nil {
		log.Fatal(err)
	}

	// A task manager, which keeps task records in a folder, and runs until
	// the context is cancelled
	store, err := file.New(filepath.Join(*data, "tasks"))
	if err != nil {
		log.Fatal(err)
	}
	tasks, err := task.New(store)
	if err != nil {
		log.Fatal(err)
	}
	go tasks.Run(ctx, nil)

	// An inference manager, which caches models, finds stored voices, and
	// runs tasks on the engine
	manager, err := inference.New(models, tasks, inference.WithEngine(engine), inference.WithVoices(voices))
	if err != nil {
		log.Fatal(err)
	}
	defer manager.Close()

	// Store the voice, replacing one stored before with the name
	if _, err := voices.DeleteVoice(ctx, *name); err != nil && !errors.Is(err, httpresponse.ErrNotFound) {
		log.Fatal(err)
	}
	r, err := os.Open(*clip)
	if err != nil {
		log.Fatal(err)
	}
	v, err := voices.CreateVoice(ctx, *name, schema.VoiceMeta{Transcript: *transcript, Language: *language}, r)
	r.Close()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Stored voice %s (%.1fs)\n", v.Name, v.Duration)

	// Pull the model, which returns at once when it's pulled already
	if _, err := manager.PullModel(ctx, *model, 0, nil); err != nil {
		log.Fatal(err)
	}

	// Speak in the stored voice, in a task, writing the audio as it's made,
	// and wait for it
	w, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	defer w.Close()
	t, err := manager.Speak(ctx, schema.SpeakRequest{
		Model:  *model,
		Voice:  v.Name,
		Text:   strings.Join(flag.Args(), " "),
		Format: strings.TrimPrefix(filepath.Ext(*out), "."),
	}, audioFile{w})
	if err != nil {
		log.Fatal(err)
	}
	if t, err = tasks.Wait(ctx, t.Id); err != nil {
		log.Fatal(err)
	} else if t.Error != nil {
		log.Fatal(t.Error)
	}
}
