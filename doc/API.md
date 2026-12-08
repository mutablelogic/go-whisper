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

- The audio is the body, with `model` and the other values in the query, or a `multipart/form-data` file, after the values.
- The values are `model`, `language` (detected when it isn't given), `prompt`, `temperature`, and `diarize` (transcribe only).
- The audio is transcribed as it's uploaded, and closing the request cancels its task.
- The result is the transcription: `task`, `language`, `duration`, `text` and `segments`, with times in seconds.
- With `Accept: text/event-stream`, the response is a `task` event with the task, a `segment` event for each segment, then `done` with the transcription, without its segments, or `error`.

```bash
curl --data-binary @samples/jfk.wav 'localhost:8081/api/transcribe?model=ggml-tiny.en'
curl -F model=ggml-tiny.en -F audio=@samples/jfk.wav localhost:8081/api/translate
```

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
