# Inference

## Model Operations

Models are in the engines' catalogs, and are pulled into the cache before they're used. A model has its `id`, the engine which has it in `owned_by`, its `capabilities`, such as `transcribe`, and its `files`. Once it's pulled, it has its `path` in the cache and `pulled_at`. It's `loaded` while an engine has it in memory, from `loaded_at`, and until `expires_at` when it's kept alive.

### GET /model

List the models in the engines' catalogs, then those which are only in the cache, a page at a time. A page has at most `limit` models, starting at `offset`, and `count` is the number which match. Filter by engine with `owned_by`. Returns 400 if the query is invalid.

### POST /model

Pull a model into the cache, unless it's there already, and return it.

- The body has the `model` id, and `keep_alive`, in nanoseconds. When it's more than zero, the model is loaded, and kept loaded for that long after each use.
- With `Accept: text/event-stream`, the response is `progress` events, with the `current` and `total` bytes, then `done` with the model, or `error` with the error response.
- An interrupted pull resumes when it's pulled again.
- Returns 400 if the body is invalid, or 404 if no engine has the model.

### GET /model/{id}

Get a model, whether it's pulled, and whether it's loaded. Returns 404 if no engine has the model, and it isn't pulled.

### DELETE /model/{id}

Unload a model, delete it from the cache, and return it. Returns 404 if it isn't pulled, or 409 if a task is using it.

## Transcription Operations

Transcriptions and translations run as tasks, with a model which can `transcribe` or `translate`. The model is loaded when it isn't, from the cache when it's pulled. An error is an error response, with its `code` and `reason`, whether the request fails before its task runs, or its task fails, when the task's record keeps it.

### POST /transcribe

Transcribe audio, and return the transcription: its `text`, `language`, `duration` in seconds, and `segments`, each with its `start` and `end` in seconds, `text` and `language`.

- `language` is the code of the one given, or else of the one detected for most of the audio. whisper.cpp detects it for each 30 seconds.

- The audio is the body, with `model` and the other values in the query, or a `multipart/form-data` file, after the values.
- The values are `model`, and optionally `language`, a two-letter code which is detected when it isn't given, `prompt`, `temperature` and `diarize`.
- The audio is transcribed as it's uploaded.
- With `Accept: text/event-stream`, the response is a `task` event with the task, then a `segment` event for each segment, then `done` with the transcription, without its segments, or `error` with the error response.
- Closing the request cancels the task.
- Returns 400 if the request is invalid, the model can't transcribe, or the audio can't be read or decoded, or 404 if no engine has the model.

### POST /translate

Translate audio into English, as `/transcribe` transcribes it. The values are `model`, and optionally `language`, which is the language of the audio, `prompt` and `temperature`. Returns 400 if the request is invalid, or the model can't translate, or 404 if no engine has the model.
