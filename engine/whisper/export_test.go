package whisper

import gowhisper "github.com/mutablelogic/go-whisper"

// SessionPrompt returns the prompt for a session's next run
func SessionPrompt(s gowhisper.Session) string {
	return s.(*session).params.Prompt()
}
