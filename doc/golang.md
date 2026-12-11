# Using go-whisper from Go

This is a quick guide to using go-whisper progamatically, assuiming you have built the libraries
and they can be linked from your Go project (run `make libs` in the repository)

* An **engine** contains a list of models and allows you to use them;
* A **task manager** runs tasks, and keeps their records in a store, such as a directory of JSON files;
* An **inference manager** can include one more more engines with the `WithEngine` option, keeps a cache of models in a directory, and runs its tasks with the task manager;
* You ask the inference manager to transcribe or translate: it starts a **task** and returns it.

Some details, like how models are loaded, cached and unloaded are handled by the manager and engines.

* `engine/whisper` runs whisper.cpp's models, and `engine/parakeet` Parakeet's, from the files in a directory. `engine/llamacpp` speaks text with llama.cpp's text to speech models, such as Kokoro. They use cgo: see the [Build Guide](build.md).
* `task` runs tasks, and `task/store/file` keeps their records.
* `inference` runs transcribe and translate tasks. Each task reads audio from an `io.Reader`, in any format FFmpeg decodes.
* `schema` has the requests, segments and results.

## Example

[examples](../examples/README.md) has programs which transcribe, speak, and clone voices, with or without a server.

This transcribes `samples/jfk.wav` with the tiny English model, `ggml-tiny.en`. Its file, `ggml-tiny.en.bin`, must be in `build/models`: the URL of each model is in the engine's catalog (`e.Catalog(ctx)`).

```go
package main

import (
 "context"
 "fmt"
 "log"
 "os"
 "time"

 // Packages
 whisper "github.com/mutablelogic/go-whisper/engine/whisper"
 inference "github.com/mutablelogic/go-whisper/inference"
 schema "github.com/mutablelogic/go-whisper/schema"
 task "github.com/mutablelogic/go-whisper/task"
 file "github.com/mutablelogic/go-whisper/task/store/file"
)

func main() {
 // An engine which runs whisper.cpp's models, from the files in a directory
 e, err := whisper.New("build/models", whisper.WithVAD(whisper.VADAggressive))
 if err != nil {
  log.Fatal(err)
 }

 // A task manager, which keeps task records in a directory
 store, err := file.New("build/tasks")
 if err != nil {
  log.Fatal(err)
 }
 tasks, err := task.New(store)
 if err != nil {
  log.Fatal(err)
 }

 // The task manager runs until its context is cancelled, when it cancels
 // the tasks which are running
 ctx, cancel := context.WithCancel(context.Background())
 defer cancel()
 go tasks.Run(ctx, nil)

 // An inference manager, which runs tasks on engines
 manager, err := inference.New("build/models", tasks, inference.WithEngine(e))
 if err != nil {
  log.Fatal(err)
 }
 defer manager.Close()

 // A task which transcribes an audio file, printing each segment
 r, err := os.Open("samples/jfk.wav")
 if err != nil {
  log.Fatal(err)
 }
 defer r.Close()
 req := schema.TranscribeRequest{}
 req.Model = "ggml-tiny.en"
 task, err := manager.Transcribe(context.Background(), r, req, func(s *schema.Segment) error {
  fmt.Println(time.Duration(s.Start), time.Duration(s.End), s.Text)
  return nil
 })
 if err != nil {
  log.Fatal(err)
 }

 // Wait for it to finish, before the reader is closed
 task, err = tasks.Wait(context.Background(), task.Id)
 if err != nil {
  log.Fatal(err)
 }
 fmt.Println(task.State, task.Error)
}
```

It prints each segment as it's transcribed, then the task's state:

```text
0s 8s  And so my fellow Americans ask not what your country can do for you
8s 11s  ask what you can do for your country.
done
```

## Notes

* **Models:** a request names its model by id. The manager runs it with the first engine whose catalog has it, loads it once for all its tasks, and unloads it on `Close`.
* **Cache:** `manager.PullModel(ctx, id, keepAlive, fn)` pulls a model from its engine's catalog into the cache directory, in `owner/repo/id` with a `manifest.json`, and loads it when `keepAlive` is more than zero. Run `manager.Run(ctx, logger)` in a goroutine to unload it once that long has passed since it was pulled or last used. `GetModel`, `ListModels` and `DeleteModel` return the catalog's models merged with the cache's, and whether each is loaded. Give the engine the cache directory, so it loads models from there. `inference.WithClientOpts` sets the client which pulls them, such as a token for gated repositories.
* **Translating:** `manager.Translate` translates into English, with a multilingual model such as `ggml-tiny`. `.en` models don't translate.
* **Diarizing:** set `req.Diarize` with a model which diarizes, such as `ggml-small.en-tdrz`. Segments then mark speaker turns.
* **Segmenting:** the engine cuts audio at pauses into windows of up to 5 minutes, and skips silence. `whisper.WithWindow`, `whisper.WithSilence` and `whisper.WithVAD` change how; Parakeet's engine has the same options.
* **Live audio:** set `req.Live`, and the engine returns segments with `Partial` set, each `whisper.WithLive` step (1s by default), with the text of a window so far.
* **Tasks:** a task starts as soon as it's added. It has its request, state, progress (the end of the last segment, in milliseconds) and any error, but not its output: segments go to the function you pass. `tasks.Get`, `List`, `Wait`, `Cancel` and `Delete` use its id. `Delete` deletes a finished task's record, and doesn't cancel it: a running task is a conflict. The task reads the reader, but doesn't close it, so keep it open until the task finishes. When the reader has a `SetReadDeadline` method, as a file does, cancelling the task sets it to now, so a read which waits for audio returns.
* **Restarts:** tasks queued or running when the task manager stopped are marked as failed, "interrupted", when it starts again.
* **Retention:** with `task.WithRetention(d)`, `tasks.Run` deletes the records of tasks which finished (done, failed or cancelled) more than `d` ago. Without it they're kept.
* **Tracing:** `whisper.WithTracer` and `inference.WithTracer` add OpenTelemetry spans.
