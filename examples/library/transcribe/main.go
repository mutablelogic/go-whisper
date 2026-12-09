// Transcribe an audio file with a whisper.cpp model, without a server,
// printing each segment as it's transcribed. The model is pulled into the
// data folder first, when it isn't.
//
//	go run ./examples/library/transcribe samples/jfk.wav
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	// Packages
	whisper "github.com/mutablelogic/go-whisper/engine/whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
	task "github.com/mutablelogic/go-whisper/task"
	file "github.com/mutablelogic/go-whisper/task/store/file"
)

func main() {
	model := flag.String("model", "ggml-tiny.en", "Model id")
	data := flag.String("data", "build/examples", "Folder for models and task records")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: transcribe [-model id] [-data folder] <audio file>")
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

	// An engine for whisper.cpp's models, which loads them from the cache
	models := filepath.Join(*data, "models")
	engine, err := whisper.New(models)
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

	// Transcribe the file, in a task, and wait for it, before the file is
	// closed
	r, err := os.Open(flag.Arg(0))
	if err != nil {
		log.Fatal(err)
	}
	defer r.Close()
	var req schema.TranscribeRequest
	req.Model = *model
	t, err := manager.Transcribe(ctx, r, req, func(s *schema.Segment) error {
		fmt.Printf("[%v --> %v] %s\n", time.Duration(s.Start), time.Duration(s.End), s.Text)
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
	if t, err = tasks.Wait(ctx, t.Id); err != nil {
		log.Fatal(err)
	} else if t.Error != nil {
		log.Fatal(t.Error)
	}
}
