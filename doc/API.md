# HTTP API

The server's API is at `/api`, which `--http.prefix` changes. It serves its OpenAPI spec at `/api/openapi.html`, `/api/openapi.json` and `/api/openapi.yaml`. The handlers are in [`inference/httphandler`](../inference/httphandler/README.md).

## Models

| Request | Description |
| --- | --- |
| `GET /api/model` | List models: those in the engines' catalogs, then those only in the cache. Query: `offset`, `limit`, `owned_by` |
| `POST /api/model` | Pull a model: `{"model": "ggml-tiny.en", "keep_alive": 3600000000000}`. A `keep_alive` in nanoseconds loads it, and keeps it loaded that long after each use |
| `GET /api/model/{id}` | Get a model, whether it's pulled, and whether it's loaded |
| `DELETE /api/model/{id}` | Unload a model, and delete it from the cache. 409 when a task is using it |

With `Accept: text/event-stream`, a pull streams `progress` events, then `done` with the model, or `error`.

## Transcription

| Request | Description |
| --- | --- |
| `POST /api/transcribe` | Transcribe audio |
| `POST /api/translate` | Translate audio into English |
| `GET /api/transcribe` | Transcribe live audio over a WebSocket |
| `GET /api/translate` | Translate live audio over a WebSocket |

- The audio is the body, with `model` and the other values in the query, or a `multipart/form-data` file, after the values.
- The values are `model`, `language` (detected when it isn't given; one of the model's `languages`, as a two-letter code), `prompt`, `temperature`, and `diarize` (transcribe only).
- `window` and `gap` (such as `10s` and `500ms`) replace the server's `--window`, and the silence which ends a window.
- The audio is transcribed as it's uploaded, and closing the request cancels its task.
- The result is the transcription: `task`, `language`, `duration`, `text` and `segments`, with times in seconds.
- With `Accept: text/event-stream`, the response is a `task` event with the task, a `segment` event for each segment, then `done` with the transcription, without its segments, or `error`.

```bash
curl --data-binary @samples/jfk.wav 'localhost:8081/api/transcribe?model=ggml-tiny.en'
curl -F model=ggml-tiny.en -F audio=@samples/jfk.wav localhost:8081/api/translate
```

### Live audio

- `GET` upgrades to a WebSocket, with the values in the query.
- The client sends binary messages of mono signed 16-bit little-endian samples at 16 kHz, then an empty one when the audio ends.
- The server sends the stream's events as JSON text messages, such as `{"event": "segment", "data": {...}}`.
- A segment is sent when a pause, or the window's length, ends it: by default a 10s window and a 500ms gap.
- The server closes the connection after `done`, or with 4000 plus the error's status, such as 4404.

## Speech

| Request | Description |
| --- | --- |
| `POST /api/speak` | Speak text, streaming the audio as it's made |
| `GET /api/voice` | List voices: the models' own and stored ones, each with its `models`. Query: `model`, `language`, `offset`, `limit` |
| `POST /api/voice` | Store a voice, from a clip of 3 to 30 seconds |
| `GET /api/voice/{name}` | Get a stored voice |
| `PATCH /api/voice/{name}` | Replace a stored voice's `description`, `transcript` and `language` |
| `DELETE /api/voice/{name}` | Delete a stored voice |

- The body of a speech is `model`, `text`, and optionally `voice`, `language`, `speed` (1 is the model's pace), `seed` and `format`.
- The `voice` is one of the model's own, which are in its record, the first its default, or else a stored voice, when the model can `clone`.
- The `format` is `wav` (the default), `pcm`, `mp3`, `opus` or `flac`.
- `pcm` is signed 16-bit little-endian samples, with the `rate` and `channels` in the content type.
- `opus` is in Ogg (`audio/ogg;codecs=opus`). MP3, Opus and FLAC are encoded by the server.
- The text is spoken a sentence, then longer chunks, at a time, so the audio starts after the first sentence. Closing the request cancels its task.
- An error before the audio starts is an error response. One after it ends the audio early.
- A voice's clip is a WAV, MP3 or FLAC file, the body with the values in the query, or a `multipart/form-data` file, after the values. The values are `name`, and optionally `transcript`, which helps a model clone it, `language` and `description`.

```bash
curl localhost:8081/api/speak -H 'Content-Type: application/json' -d '{"model":"Kokoro-82M-F32","voice":"af_heart","text":"Hello, world."}' -o hello.wav
curl --data-binary @samples/jfk.wav 'localhost:8081/api/voice?name=jfk&language=en&transcript=ask+not+what+your+country+can+do+for+you'
```

## Tasks

Transcriptions, translations and speech run as tasks. A task's record has its `id`, `kind`, `request`, `state` (`queued`, `running`, `done`, `error` or `cancelled`), `progress`, times and `error`, but not its output. Finished tasks' records are deleted after `--task-retention`.

| Request | Description |
| --- | --- |
| `GET /api/task` | List tasks, in the order they were queued. Query: `state`, `kind`, `offset`, `limit` |
| `GET /api/task/{id}` | Get a task |
| `POST /api/task/{id}/cancel` | Cancel a queued or running task. 409 when it's finished |
| `DELETE /api/task/{id}` | Delete a finished task's record. It doesn't cancel the task: 409 when it's running |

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

