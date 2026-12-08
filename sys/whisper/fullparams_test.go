package whisper_test

import (
	"testing"

	// Packages
	"github.com/mutablelogic/go-whisper/sys/whisper"
)

func Test_fullparams_00(t *testing.T) {
	var params = whisper.DefaultFullParams(whisper.SAMPLING_GREEDY)
	t.Log(params)
}

func Test_fullparams_01(t *testing.T) {
	// The prompt is set, replaced and removed
	params := whisper.DefaultFullParams(whisper.SAMPLING_GREEDY)
	defer params.Close()
	if params.Prompt() != "" {
		t.Fatal("prompt is set by default")
	}
	for _, prompt := range []string{"one", "two", ""} {
		params.SetPrompt(prompt)
		if got := params.Prompt(); got != prompt {
			t.Errorf("prompt is %q, not %q", got, prompt)
		}
	}
}
