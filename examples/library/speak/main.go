// Speak text with a llama.cpp text to speech model, without a server,
// writing the audio to a file in the format of its extension: .wav, .mp3,
// .opus, .flac or .pcm. The model is pulled into the data folder first,
// when it isn't.
//
//	go run ./examples/library/speak -o hello.mp3 "Hello, world."
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	// Packages
	llamacpp "github.com/mutablelogic/go-whisper/engine/llamacpp"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
	task "github.com/mutablelogic/go-whisper/task"
	file "github.com/mutablelogic/go-whisper/task/store/file"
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
	model := flag.String("model", "Kokoro-82M-F32", "Model id")
	voice := flag.String("voice", "af_heart", "One of the model's voices")
	out := flag.String("o", "speech.wav", "File to write the audio to")
	data := flag.String("data", "build/examples", "Folder for models and task records")
	flag.Parse()
	if flag.NArg() == 0 {
		log.Fatal("usage: speak [-model id] [-voice name] [-o file] [-data folder] <text>")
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
	// the cache
	models := filepath.Join(*data, "models")
	engine, err := llamacpp.New(models)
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

	// An inference manager, which caches models and runs tasks on the engine
	manager, err := inference.New(models, tasks, inference.WithEngine(engine))
	if err != nil {
		log.Fatal(err)
	}
	defer manager.Close()

	// Pull the model, which returns at once when it's pulled already
	if _, err := manager.PullModel(ctx, *model, 0, nil); err != nil {
		log.Fatal(err)
	}

	// Speak, in a task, writing the audio as it's made, and wait for it
	w, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	defer w.Close()
	t, err := manager.Speak(ctx, schema.SpeakRequest{
		Model:  *model,
		Voice:  *voice,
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
