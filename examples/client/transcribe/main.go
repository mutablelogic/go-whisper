// Transcribe an audio file with a gowhisper server, printing each segment
// as it's transcribed. The model is pulled first, when it isn't.
//
//	go run ./examples/client/transcribe -url http://localhost:8081/api samples/jfk.wav
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"time"

	// Packages
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	schema "github.com/mutablelogic/go-whisper/schema"
)

func main() {
	url := flag.String("url", "http://localhost:8081/api", "The server's API")
	model := flag.String("model", "ggml-tiny.en", "Model id")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: transcribe [-url url] [-model id] <audio file>")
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

	// Transcribe the file, which is sent as it's read
	r, err := os.Open(flag.Arg(0))
	if err != nil {
		log.Fatal(err)
	}
	defer r.Close()
	var req schema.TranscribeRequest
	req.Model = *model
	result, err := client.Transcribe(ctx, r, req, func(s *schema.Segment) error {
		fmt.Printf("[%v --> %v] %s\n", time.Duration(s.Start), time.Duration(s.End), s.Text)
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s, %v\n", result.Language, time.Duration(result.Duration))
}
