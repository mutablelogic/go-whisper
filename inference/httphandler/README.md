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
- The values are `model`, and optionally `language`, a two-letter code which is detected when it isn't given, and must be one of the model's `languages`, `prompt`, `temperature` and `diarize`.
- The audio is transcribed as it's uploaded.
- With `Accept: text/event-stream`, the response is a `task` event with the task, then a `segment` event for each segment, then `done` with the transcription, without its segments, or `error` with the error response.
- Closing the request cancels the task.
- Returns 400 if the request is invalid, the model can't transcribe, or the audio can't be read or decoded, or 404 if no engine has the model.

### GET /transcribe

Transcribe live audio over a WebSocket, as `POST /transcribe` transcribes an upload.

- The values are in the query, as they are for `POST /transcribe`.
- The client sends binary messages of audio: mono signed 16-bit little-endian samples at 16 kHz. An empty one ends the audio.
- The server sends JSON text messages of the same events as the POST's stream: `{"event": "task", "data": ...}`, then `segment`, then `done` or `error`.
- A segment is sent when a gap of silence (the server's `--gap`) ends it.
- While it's spoken, `partial` events have its text so far, every `--segment-live`. A partial is a segment with `partial` true, replaced by the next partial or the segments.
- Partial text isn't in the result. It runs at most half the time, so a slow model sends less.
- The server closes the connection after `done`, or with 4000 plus the error's status, such as 4404 if no engine has the model.
- Closing the connection before the audio ends cancels the task.

### POST /translate

Translate audio into English, as `/transcribe` transcribes it. The values are `model`, and optionally `language`, which is the language of the audio, `prompt` and `temperature`. Returns 400 if the request is invalid, or the model can't translate, or 404 if no engine has the model.

### GET /translate

Translate live audio into English over a WebSocket, as `GET /transcribe` transcribes it, with the values of `POST /translate`.

## Speech Operations

Speech runs as a task, with a model which can `speak`. A model speaks in its own voices, which are in its record, the first its default, or, when it can `clone`, in a stored voice: a clip of someone speaking.

### POST /speak

Speak text, and stream the audio as it's made.

- The body has the `model`, the `text`, and optionally the `voice`, `language`, `speed` (1 is the model's pace), `seed` and `format`.
- The `voice` is one of the model's own, or else a stored voice, when the model clones voices. Without one, it's the model's default.
- Text is spoken a paragraph's sentences at a time: a line break within a paragraph is a space, and a paragraph which doesn't end with a stop, such as a heading, gets one, so there's a pause. Web and email addresses are said in the `language`, or the voice's, or the model's: `apache.org/licenses` is "apache dot org slash licenses" in English. In a language which isn't known, a web address is just its site.
- The `format` is one of:
  - `wav`, the default, whose sizes are the most they can be, as the length isn't known.
  - `pcm`: signed 16-bit little-endian samples, with the `rate` and `channels` in the content type.
  - `mp3`, `opus` (in Ogg, `audio/ogg;codecs=opus`) or `flac`, encoded as it's spoken.
- Closing the request cancels the task.
- An error before the audio starts is an error response. An error after it aborts the response, so the client sees it is short. Returns 400 if the body is invalid, or the model can't speak, or 404 if no engine has the model, or there's no stored voice.

### GET /voice

List the voices models speak in, in the order of their names, a page at a time. A page has at most `limit` voices, starting at `offset`, and `count` is the number which match.

- A voice is one of a model's own, from its catalog, or a stored voice, which has a `file`. A model's own comes before a stored voice with its name.
- Each has the `models` which speak in it. A stored voice's are the models which `clone`, and speak its language.
- Filter by `model`, the voices it speaks in, and `language`. A model's own voices are in its languages, and have its `language` when it has one.
- Returns 404 if no engine has the model.

### POST /voice

Store a voice, from a clip of someone speaking: a WAV, MP3 or FLAC file, of 3 to 30 seconds.

- The clip is the body, with the values in the query, or a `multipart/form-data` file, after the values.
- The values are the `name`, a letter then letters, digits, underscores or hyphens, which ignores case, and optionally the `transcript` of the clip, its `language` and a `description`. Models clone a voice better with its transcript.
- Returns 400 if the name or clip is invalid, or 409 if there's a voice with the name.

### GET /voice/{name}

Get a stored voice. Returns 404 if there's none.

### PATCH /voice/{name}

Replace a stored voice's `description`, `transcript` and `language`. Returns 404 if there's none.

### DELETE /voice/{name}

Delete a stored voice, and return it. Returns 404 if there's none.
