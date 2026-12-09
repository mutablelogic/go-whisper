// Speak text with a gowhisper server, writing the audio to a file in the
// format of its extension: .wav, .mp3, .opus, .flac or .pcm. The model is
// pulled first, when it isn't.
//
//	go run ./examples/client/speak -url http://localhost:8081/api -o hello.mp3 "Hello, world."
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	// Packages
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	schema "github.com/mutablelogic/go-whisper/schema"
)

func main() {
	url := flag.String("url", "http://localhost:8081/api", "The server's API")
	model := flag.String("model", "Kokoro-82M-F32", "Model id")
	voice := flag.String("voice", "af_heart", "One of the model's voices, or a stored voice")
	out := flag.String("o", "speech.wav", "File to write the audio to")
	flag.Parse()
	if flag.NArg() == 0 {
		log.Fatal("usage: speak [-url url] [-model id] [-voice name] [-o file] <text>")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	client, err := httpclient.New(*url)
	if err != nil {
		log.Fatal(err)
	}

	// Pull the model, which returns at once when it's pulled already
	if _, err := client.PullModel(ctx, schema.ModelPullRequest{Model: *model}, nil); err != nil {
		log.Fatal(err)
	}

	// Speak, writing the audio as it's made
	w, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	defer w.Close()
	audio, err := client.Speak(ctx, schema.SpeakRequest{
		Model:  *model,
		Voice:  *voice,
		Text:   strings.Join(flag.Args(), " "),
		Format: strings.TrimPrefix(filepath.Ext(*out), "."),
	}, w)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s: %s, %d bytes\n", *out, audio.ContentType, audio.Size)
}
