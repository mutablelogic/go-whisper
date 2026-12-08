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
- The values are `model`, `language` (detected when it isn't given), `prompt`, `temperature`, and `diarize` (transcribe only).
- `window` and `gap` (such as `10s` and `500ms`) replace the server's `--window`, and the silence which ends a window.
- `step` (such as `1s`) streams `partial` events with the text of a window so far, which the next partial or the window's segments replace. Off by default.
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
- A segment is sent when a pause, or the window's length, ends it, with `partial` events while it's spoken: by default a 10s window, a 500ms gap and a 1s step.
- The server closes the connection after `done`, or with 4000 plus the error's status, such as 4404.

## Tasks

Transcriptions and translations run as tasks. A task's record has its `id`, `kind`, `request`, `state` (`queued`, `running`, `done`, `error` or `cancelled`), `progress`, times and `error`, but not its output. Finished tasks' records are deleted after `--task-retention`.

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
```

- Models: `ListModels`, `GetModel`, `PullModel` (with a progress function), `DeleteModel`.
- Audio: `Transcribe` and `Translate` send the audio as it's read. With a segment function, segments arrive as they're made. Cancelling the context cancels the task.
- Tasks: `ListTasks`, `GetTask`, `CancelTask`, `DeleteTask`.
- An error is the server's `httpresponse.ErrResponse`, with its `code`.

