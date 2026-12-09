# Examples

Run them from the repository's root. Each pulls its model first, when it isn't pulled.

## With a server

These use [`httpclient`](../httpclient), and need no cgo or libraries. Start a server first, such as with Docker (see the [README](../README.md#quick-start)).

| Example | What it does |
| --- | --- |
| [`client/transcribe`](client/transcribe/main.go) | Transcribes an audio file, printing each segment as it's transcribed |
| [`client/speak`](client/speak/main.go) | Speaks text into a file, in the format of its extension |

```bash
go run ./examples/client/transcribe -url http://localhost:8081/api samples/jfk.wav
go run ./examples/client/speak -url http://localhost:8081/api -o hello.mp3 "Hello, world."
```

## Without a server

These run the engines in the program, with the inference and task managers. Models, stored voices and task records go in `build/examples`, or `-data`.

They use cgo, and link ggml, whisper.cpp, llama.cpp and FFmpeg. Build them into `build/install` first (see the [Build Guide](../doc/build.md)), then point Go, and on Linux the loader, at them:

```bash
make libs libffmpeg
export PKG_CONFIG_PATH=$PWD/build/install/lib/pkgconfig
export CGO_LDFLAGS_ALLOW='-(W|D|l:).*'
export LD_LIBRARY_PATH=$PWD/build/install/lib   # Linux: macOS's libraries have their paths built in
```

| Example | What it does |
| --- | --- |
| [`library/transcribe`](library/transcribe/main.go) | Transcribes an audio file with a whisper.cpp model |
| [`library/speak`](library/speak/main.go) | Speaks text with Kokoro, in one of its voices |
| [`library/clone`](library/clone/main.go) | Stores a voice from a clip, then speaks in it with Qwen3-TTS (about 1.5 GB) |

```bash
go run ./examples/library/transcribe samples/jfk.wav
go run ./examples/library/speak -o hello.mp3 "Hello, world."
go run ./examples/library/clone -clip samples/jfk.wav \
  -transcript "And so my fellow Americans, ask not what your country can do for you, ask what you can do for your country." \
  -o clone.mp3 "Ask what you can do for go-whisper."
```
