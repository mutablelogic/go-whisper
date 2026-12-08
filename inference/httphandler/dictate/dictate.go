// Package dictate is a page to try live transcription in a browser: it
// sends the microphone's audio over a WebSocket and shows the text, with
// partial text in grey. It's temporary, until there's a frontend.
package dictate

import "embed"

//go:embed index.html
var FS embed.FS
