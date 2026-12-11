# go-whisper

[![Go Reference](https://pkg.go.dev/badge/github.com/mutablelogic/go-whisper.svg)](https://pkg.go.dev/github.com/mutablelogic/go-whisper)
[![License](https://img.shields.io/badge/license-Apache-blue.svg)](LICENSE)

A speech-to-text, translation and text-to-speech server with GPU acceleration.

## Features

- **Speech-to-text**: Transcribe and translate (to English) audio in real-time or from uploaded files
- **Text-to-speech**: Kokoro, tiny-voca, Soprano and Qwen3-TTS, streamed as WAV, PCM, MP3, Opus or FLAC, with voice cloning capability.
- **Docker**: a Docker image which supports CUDA and Vulkan. Metal (macOS) is supported outside of Docker.
- **HTTP API**: pull models from Hugging Face, transcribe and translate audio as it's uploaded with results as JSON or a stream of segments
- **Integration**: Integrate capabilities directly into your applications via the HTTP client or Go Language module

## Quick Start

```bash
# Start the CPU-only server
docker volume create whisper
docker run -d --name whisper-server -v whisper:/data -p 8081:8081 \
  ghcr.io/mutablelogic/go-whisper run

# Install the gowhisper client, and point it at the server
CGO_ENABLED=0 go install -tags client github.com/mutablelogic/go-whisper/cmd/gowhisper@latest
export GOWHISPER_ADDR=localhost:8081

# Pull a model, and keep it loaded for an hour after each use
gowhisper model-pull ggml-medium-q5_0 --keep-alive 1h

# Transcribe, a segment a line as it's transcribed, or as subtitles
gowhisper transcribe ggml-medium-q5_0 your-audio.wav
gowhisper transcribe ggml-medium-q5_0 your-audio.wav --format srt

# Speak in one of Kokoro's voices, which pulls the model first
gowhisper speak af_heart "Hello, world." -o hello.mp3

# Display the OpenAPI spec served by the server (works with server mode only)
gowhisper openapi

```

See the [Command Line Client](#command-line-client), the [API Reference](doc/API.md), or the OpenAPI specification the server serves at `/api/openapi.html`. [Examples](examples/README.md) use the API from Go, or the engines without a server.

## Model Support

Models are pulled from Hugging Face, which run on three inference "engines":

1. [Whisper.cpp](https://huggingface.co/ggerganov/whisper.cpp) Speech-to-text engine
2. [Parakeet](https://huggingface.co/ggml-org/parakeet-GGUF) Speech-to-text engine
3. [Llama.cpp's](https://huggingface.co/ggml-org/llama.cpp) Text-to-speech engine

- *Transcription* is the process of converting spoken language into written text, in any language supported by the model.
- *Translation* is the process of converting spoken language into written text in English, regardless of the original language.
- *Diarization* is the process of identifying and separating different speakers in an audio recording.
- *Realtime* processing allows for transcription or translation of audio streams to be returned as it is being processed, rather than waiting for the entire audio file to be processed before returning results.
- *Voice Cloning* is the process of capturing a speaker's voice from an audio clip and using it to generate speech in that voice.

| Model(s) | Transcription | Translation to English | Diarization | Realtime |
|----------|---------------|-------------|-------------|-----------|
| GGML Whisper `*-en.bin` | ✅ |  |  | ✅ |
| GGML Whisper `*.bin` | ✅ | ✅ |  | ✅ |
| GGML Whisper `ggml-small.en-tdrz.bin` | ✅ |  | ✅ | ✅ |
| GGML Parakeet `ggml-parakeet-tdt-0.6b-v3-*.bin` | ✅ |  |  | ✅ |

Text to speech models are [ggml-org's GGUF](https://huggingface.co/ggml-org) models, each with its mmproj:

| Model(s) | Voices | `clone`: stored voices |
| ---------- | -------- | ------------------------ |
| `Kokoro-82M-F32` | 54, such as `af_heart` | |
| `tiny-voca-F32` | `M2`, `F2` | |
| `Soprano-1.1-80M-*` | one | |
| `Qwen3-TTS-12Hz-1.7B-Base-*` | cloned | ✅ |

## Docker Deployment

Docker images [are available](https://github.com/orgs/mutablelogic/packages?repo_name=go-whisper) for Linux on amd64 and arm64, and for Jetson. One image picks CUDA, Vulkan or the CPU at runtime. See the [Docker Guide](doc/docker.md).

## Running the Server

`gowhisper run` runs the server. Its data folder is `$XDG_DATA_HOME/gowhisper` on Linux, and `~/Library/Application Support/gowhisper` on macOS: models are in its `models` folder, stored voices in its `voices` folder.

| Flag | Description | Default |
| ------ | ------------- | --------- |
| `--http.addr` | Listen address, or `GOWHISPER_ADDR` | `localhost:8084` |
| `--http.prefix` | The API's path | `/api` |
| `--[no-]whisper` | Load whisper.cpp's models | on |
| `--[no-]parakeet` | Load Parakeet's models | on |
| `--[no-]llamacpp` | Load llama.cpp's text to speech models | on |
| `--vad` | Voice activity detection, which decides audio isn't speech: `none`, `quality`, `low-bitrate`, `aggressive` or `very-aggressive` | `none` |
| `--segment-max` | The longest audio a model runs on at once, cut at a pause, 1s to 30m | `5m` |
| `--segment-live` | How often live audio being spoken is transcribed for partial text, or `0` for never | `1s` |
| `--gap` | The shortest silence which ends a segment, so its text is returned | `1s` |
| `--task-retention` | How long a finished task's record is kept, or `0` to keep them | `24h` |
| `--task-concurrency` | How many tasks, such as transcriptions, run at once; the rest are queued, in turn, or `0` for no limit | `1` |
| `--debug` | Debug logging | |

Use `gowhisper run --help` for the rest.

To try live transcription, open `/dictate/` on the server, such as http://localhost:8084/dictate/, and allow the microphone. The page is temporary, until there's a frontend.

## Command Line Client

The same `gowhisper` calls a server at `--http.addr` or `GOWHISPER_ADDR`. `make gowhisper-client` builds a client-only binary without cgo. `transcribe`, `translate` and `speak` pull their model first when it isn't pulled.

| Command | Description |
| --------- | ------------- |
| `models` | List models (`--owned-by`, `--offset`, `--limit`) |
| `model <id>` | Get a model |
| `model-pull <id>` | Pull and load a model (`--keep-alive`, `--[no-]progress`) |
| `model-delete <id>` | Delete a model |
| `transcribe <model> <file>` | Transcribe audio, a segment a line; `-` reads standard input (`--language`, `--prompt`, `--temperature`, `--diarize`) |
| `translate <model> <file>` | Translate audio into English |
| `speak <model-or-voice> <text>` | Speak text to `--out`, or standard output for `-`, or when it isn't a terminal; `-` reads standard input, and `@file` a file. A model speaks in its default voice; a voice in the first of its models which is pulled, or `--model` (`--language`, `--speed`, `--seed`). The format is `--out`'s extension: `.wav`, `.mp3`, `.opus`/`.ogg`, `.flac` or `.pcm`; standard output is WAV |
| `voices` | List voices, the models' own and stored ones, with their models (`--model`, `--language`, `--offset`, `--limit`) |
| `voice <name>` | Get a stored voice |
| `voice-create <name> <file>` | Store a voice from a 3 to 30 second clip (`--transcript`, `--language`, `--description`) |
| `voice-update <name>` | Replace a stored voice's transcript, language and description |
| `voice-delete <name>` | Delete a stored voice |
| `tasks` | List tasks (`--state`, `--kind`, `--offset`, `--limit`) |
| `task <id>` | Get a task |
| `task-cancel <id>` | Cancel a queued or running task |
| `task-delete <id>` | Delete a finished task's record |

`transcribe` and `translate` print each segment with its times, or with `--format` the `text`, or `srt` or `vtt` subtitles, whose cues are segments joined to be read. WebVTT starts with a `NOTE` of the model and language, and marks a cue in another language with a `<lang>` span. With `--debug`, they print the whole result as JSON.

## Development

### Project Structure

- The [root package](https://pkg.go.dev/github.com/mutablelogic/go-whisper) has the interfaces of engines and tasks: an engine loads a model as an instance, whose capabilities, such as `Transcriber`, tasks run on
- `engine` has the engines: [`whisper/`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/engine/whisper) loads whisper.cpp's models, and [`parakeet/`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/engine/parakeet) Parakeet's, with the same options. [`llamacpp/`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/engine/llamacpp) speaks text with llama.cpp's text to speech models. `engine/internal/segmenter` has what they share: their options, and how audio is cut into windows. `engine/internal/encoder` encodes speech. The types they share are in [`schema`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/schema)
- [`inference`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/inference) has the manager of the engines, which makes tasks, such as transcribe and translate, of requests: it loads each request's model with the engine which has it
- [`test`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/test) has fakes for tests: an engine, a task context and a reader
- [`model`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/model) caches models on disk, pulled from Hugging Face
- [`voice`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/voice) stores voices, clips which text to speech models clone
- [`task`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/task) runs tasks, and keeps their records in a store
- `inference/httphandler` is the HTTP API, and `inference/cmd` and `task/cmd` the server's flags
- [`httpclient`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/httpclient) is the API's client
- `cmd/gowhisper` is the server and the command line client
- `sys` contains the bindings to the `whisper.cpp` library, [`sys/whisper`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/sys/whisper), and its port of NVIDIA's Parakeet, [`sys/parakeet`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/sys/parakeet), the bindings to llama.cpp's text to speech, [`sys/llamacpp`](https://pkg.go.dev/github.com/mutablelogic/go-whisper/sys/llamacpp), and `sys/ggml`, which loads ggml's GPU backends at runtime
- `third_party` has submodules: docker-cudaml, which builds ggml, whisper.cpp and llama.cpp, and go-media, which builds FFmpeg

See [Using go-whisper from Go](doc/golang.md) for how the engines and tasks fit together, and [examples](examples/README.md) for programs which transcribe, speak and clone voices, with or without a server.

### Architecture

```mermaid
%%{init: {"flowchart": {"htmlLabels": false}} }%%
flowchart LR
    Client["`gowhisper client,
    HTTP clients`"]

    subgraph Server["cmd/gowhisper"]
        direction TB
        API["`**inference/httphandler**
        HTTP API`"]
        Inference["`**inference**
        Inference manager`"]
        Tasks["`**task**
        Task manager`"]
        Cache["`**model**
        Model cache`"]
        Engine["`**engine/whisper**
        Whisper engine`"]
        Parakeet["`**engine/parakeet**
        Parakeet engine`"]
        LlamaCpp["`**engine/llamacpp**
        Text to speech engine`"]
        Voices["`**voice**
        Stored voices`"]
        SysWhisper["`**sys/whisper**
        whisper.cpp`"]
        SysParakeet["`**sys/parakeet**
        Parakeet`"]
        SysLlamaCpp["`**sys/llamacpp**
        llama.cpp`"]
        GoMedia["`**go-media**
        FFmpeg decoding and encoding`"]
    end

    HF["`Hugging Face`"]

    Client --> API
    API --> Inference
    Inference --> Tasks
    Inference --> Cache
    Inference --> Engine
    Inference --> Parakeet
    Inference --> LlamaCpp
    Inference --> Voices
    Cache --> HF
    Engine --> SysWhisper
    Engine --> GoMedia
    Parakeet --> SysParakeet
    Parakeet --> GoMedia
    LlamaCpp --> SysLlamaCpp
    LlamaCpp --> GoMedia
```

### Building

See the [Build Guide](doc/build.md): `make` builds the libraries and `build/gowhisper`, and `make docker` the image.

### OpenTelemetry

The server and the command line client send traces, logs and metrics to an OpenTelemetry collector, when they're given its endpoint:

| Flag | Environment | Description |
|------|-------------|-------------|
| `--otel.traces-endpoint` | `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | Where traces go |
| `--otel.log-endpoint` | `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` | Where logs go |
| `--otel.metrics-endpoint` | `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` | Where metrics go |
| | `OTEL_EXPORTER_OTLP_ENDPOINT` | All three, unless they're set |
| `--otel.header` | `OTEL_EXPORTER_OTLP_HEADERS` | Headers for the collector, such as an API key |
| `--otel.name` | `OTEL_SERVICE_NAME` | The service's name, `gowhisper` by default |

- An endpoint is an HTTP or HTTPS URL, which can have a base path, or `grpc://` or `grpcs://` with a host and port. A bare `host:port` is HTTPS.
- Each request has a span, with spans within it for the inference manager, the task, the model's engine (such as `whisper.Transcribe` or `llamacpp.Speak`), and each window of audio.
- The client sends its trace with each request, so a command's span is the parent of the server's.
- In Go, the `WithTracer` options of `inference`, `task`, `model`, `voice` and the engines add their spans to your tracer.

```bash
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 gowhisper run
```

## Contributing & License

This project is currently in development and subject to change. Please file feature requests and bugs
in the [GitHub issues](https://github.com/mutablelogic/go-whisper/issues).
The license is Apache 2 so feel free to redistribute. Redistributions in either source
code or binary form must reproduce the copyright notice, and please link back to this
repository for more information:

> **go-whisper**\
> [https://github.com/mutablelogic/go-whisper/](https://github.com/mutablelogic/go-whisper/)\
> Copyright (c) David Thorpe, All rights reserved.
>
> **whisper.cpp**\
> [https://github.com/ggerganov/whisper.cpp](https://github.com/ggerganov/whisper.cpp)\
> Copyright (c) The ggml authors
>
> **llama.cpp**\
> [https://github.com/ggml-org/llama.cpp](https://github.com/ggml-org/llama.cpp)\
> Copyright (c) The ggml authors
>
> **go-media**\
> [https://github.com/mutablelogic/go-media/](https://github.com/mutablelogic/go-media/)
> Copyright (c) 2021-2026 David Thorpe, All rights reserved.
>
> **ffmpeg**\
> [https://ffmpeg.org/](https://ffmpeg.org/)\
> Copyright (c) the FFmpeg developers

This software links to shared libraries of [whisper.cpp](https://github.com/ggerganov/whisper.cpp) and [llama.cpp](https://github.com/ggml-org/llama.cpp) licensed under
the [MIT License](https://opensource.org/licenses/MIT). This software links to static libraries of ffmpeg licensed under the
[LGPL 2.1 License](http://www.gnu.org/licenses/old-licenses/lgpl-2.1.html).
