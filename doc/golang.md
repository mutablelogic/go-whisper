# Using go-whisper from Go

This is a quick guide to using go-whisper progamatically, assuiming you have built the libraries
and they can be linked from your Go project (run `make libs` in the repository)

* An **engine** contains a list of models and allows you to use them;
* An **inference manager** can include one more more engines with the `WithEngine` option;
* You can create a **task** from the manager;
* You then run the task to perform inference: presently, translation or transcription are supported.

Some details, like how models are loaded, cached and unloaded are handled by the manager and engines.

* `engine/whisper` runs whisper.cpp's models, from the files in a directory. It uses cgo: see the [Build Guide](build.md).
* `inference` makes transcribe and translate tasks. Each task reads audio from an `io.Reader`, in any format FFmpeg decodes.
* `schema` has the requests, segments and results.

## Example

This transcribes `samples/jfk.wav` with the tiny English model, `ggml-tiny.en`. Its file, `ggml-tiny.en.bin`, must be in `build/models`: the URL of each model is in the engine's catalog (`engine.Catalog(ctx)`).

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
)

// taskContext is the context a task runs with, which receives its progress
// and results
type taskContext struct {
 context.Context
 result any
}

func (*taskContext) Progress(current, total uint64) {}
func (c *taskContext) Result(v any)                 { c.result = v }

func main() {
 // An engine which runs whisper.cpp's models, from the files in a directory
 engine, err := whisper.New("build/models", whisper.WithVAD(whisper.VADAggressive))
 if err != nil {
  log.Fatal(err)
 }

 // A manager of the engine, which loads models as tasks need them
 manager, err := inference.New(inference.WithEngine(engine))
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
 task, err := manager.TranscribeTask(r, req, func(s *schema.Segment) error {
  fmt.Println(time.Duration(s.Start), time.Duration(s.End), s.Text)
  return nil
 })
 if err != nil {
  log.Fatal(err)
 }
 defer task.Delete()

 // Run it, and print the transcription
 ctx := &taskContext{Context: context.Background()}
 if err := task.Run(ctx); err != nil {
  log.Fatal(err)
 }
 fmt.Println(ctx.result.(schema.Transcription).Text)
}
```

It prints each segment as it's transcribed, then the text:

```text
0s 8s  And so my fellow Americans ask not what your country can do for you
8s 11s  ask what you can do for your country.
And so my fellow Americans ask not what your country can do for you ask what you can do for your country.
```

## Notes

* **Models:** a request names its model by id. The manager runs it with the first engine whose catalog has it, loads it once for all its tasks, and unloads it on `Close`.
* **Translating:** `manager.TranslateTask` translates into English, with a multilingual model such as `ggml-tiny`. `.en` models don't translate.
* **Diarizing:** set `req.Diarize` with a model which diarizes, such as `ggml-small.en-tdrz`. Segments then mark speaker turns.
* **Segmenting:** the engine cuts audio at pauses into windows of up to 30 seconds, and skips silence. `whisper.WithWindow`, `whisper.WithSilence` and `whisper.WithVAD` change how.
* **Tasks:** a task runs with a `TaskContext`, which receives its progress (the end of the last segment, in milliseconds) and results (the `schema.Transcription` so far). Cancel its context to stop it. The task reads the reader, but doesn't close it.
* **Tracing:** `whisper.WithTracer` and `inference.WithTracer` add OpenTelemetry spans.
