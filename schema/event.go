package schema

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// The names of the events in a text/event-stream response
const (
	EventProgress = "progress" // How far a pull has got, as a Progress in bytes
	EventTask     = "task"     // The task's record, once it's added
	EventSegment  = "segment"  // A segment of a transcription or translation
	EventPartial  = "partial"  // The text of the audio so far since the last segment, which the next segments replace
	EventDone     = "done"     // The result, which is the last event
	EventError    = "error"    // Why it failed, which is the last event
)
