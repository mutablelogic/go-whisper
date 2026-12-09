# HTTP API

The server's API is at `/api`, which `--http.prefix` changes. It serves its OpenAPI spec, which documents every request, at:

- `/api/openapi.html`, to read in a browser
- `/api/openapi.json` and `/api/openapi.yaml`, for tools and generated clients

The spec's descriptions come from the handlers' READMEs, which describe the requests:

- [Models, transcription and speech](../inference/httphandler/README.md): `/api/model`, `/api/transcribe`, `/api/translate`, `/api/speak` and `/api/voice`
- [Tasks](../task/httphandler/README.md): `/api/task`, the records of transcriptions, translations and speech

## Examples

```bash
curl -X POST localhost:8081/api/model -H 'Content-Type: application/json' -d '{"model":"ggml-tiny.en"}'
curl --data-binary @samples/jfk.wav 'localhost:8081/api/transcribe?model=ggml-tiny.en'
curl -F model=ggml-tiny.en -F audio=@samples/jfk.wav localhost:8081/api/translate
curl localhost:8081/api/speak -H 'Content-Type: application/json' -d '{"model":"Kokoro-82M-F32","voice":"af_heart","text":"Hello, world.","format":"mp3"}' -o hello.mp3
curl --data-binary @samples/jfk.wav 'localhost:8081/api/voice?name=jfk&language=en&transcript=ask+not+what+your+country+can+do+for+you'
```

## Errors

An error is an error response, with its status as `code`:

```json
{ "object": "error", "code": 404, "reason": "Not Found: model \"three\"" }
```

A task which fails keeps its error response in its record, which is what its request returns.

## Go client

`httpclient` is a client of the API, which needs none of the engines' libraries:

```go
import "github.com/mutablelogic/go-whisper/httpclient"

client, err := httpclient.New("http://localhost:8081/api")
model, err := client.PullModel(ctx, schema.ModelPullRequest{Model: "ggml-tiny.en"}, nil)
result, err := client.Transcribe(ctx, file, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "ggml-tiny.en"}}, func(s *schema.Segment) error {
	fmt.Println(s.Text)
	return nil
})
audio, err := client.Speak(ctx, schema.SpeakRequest{Model: "Kokoro-82M-F32", Text: "Hello, world."}, file)
```

- Models: `ListModels`, `GetModel`, `PullModel` (with a progress function), `DeleteModel`.
- Audio: `Transcribe` and `Translate` send the audio as it's read. With a segment function, segments arrive as they're made. Cancelling the context cancels the task.
- Tasks: `ListTasks`, `GetTask`, `CancelTask`, `DeleteTask`.
- An error is the server's `httpresponse.ErrResponse`, with its `code`.

