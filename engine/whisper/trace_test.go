package whisper_test

import (
	"context"
	"testing"
	"time"

	// Packages
	gowhisper "github.com/mutablelogic/go-whisper"
	whisper "github.com/mutablelogic/go-whisper/engine/whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
	codes "go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	tracetest "go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func Test_Trace_001(t *testing.T) {
	// The engine's and model's methods are traced, with a span for each
	// window of audio inside the transcription's
	assert := assert.New(t)
	recorder := tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)).Tracer("test")
	engine, err := whisper.New(modelDir(t, modelTiny), whisper.WithTracer(tracer))
	if !assert.NoError(err) {
		t.FailNow()
	}
	ctx := context.Background()

	_, err = engine.Catalog(ctx)
	assert.NoError(err)
	_, err = engine.Load(ctx, &schema.Model{Path: "missing.bin"})
	assert.Error(err)
	model, err := engine.Load(ctx, &schema.Model{Path: modelTiny})
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer model.Close()
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "tiny"}}
	assert.NoError(model.(gowhisper.Transcriber).Transcribe(ctx, audioOf(t, sampleEN, 3*time.Second, sampleEN), req, nil))
	assert.Error(model.(gowhisper.Translator).Translate(ctx, open(t, sampleEN), schema.TranslateRequest{}, nil))

	spans := recorder.Ended()
	var names []string
	for _, span := range spans {
		names = append(names, span.Name())
	}
	assert.Equal([]string{"whisper.Catalog", "whisper.Load", "whisper.Load", "whisper.Window", "whisper.Window", "whisper.Transcribe", "whisper.Translate"}, names)
	if len(spans) != 7 {
		t.FailNow()
	}
	assert.Equal(codes.Unset, spans[0].Status().Code)
	assert.Equal(codes.Error, spans[1].Status().Code)
	assert.Equal(codes.Unset, spans[2].Status().Code)
	assert.Equal(codes.Error, spans[6].Status().Code)

	// The windows are in the transcription's span
	transcribe := spans[5]
	for _, window := range spans[3:5] {
		assert.Equal(transcribe.SpanContext().SpanID(), window.Parent().SpanID())
	}
	assert.Contains(attr(transcribe, "arg.req"), `"tiny"`)
	assert.Equal("0s", attr(spans[3], "start"))
	assert.NotEmpty(attr(spans[4], "duration"))
}

// attr returns a span's attribute, or an empty string
func attr(span sdktrace.ReadOnlySpan, key string) string {
	for _, kv := range span.Attributes() {
		if string(kv.Key) == key {
			return kv.Value.Emit()
		}
	}
	return ""
}
