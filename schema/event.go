package schema

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// The names of the events in a text/event-stream response
const (
	EventProgress = "progress" // How far a pull has got, as a Progress in bytes
	EventTask     = "task"     // The task's record, once it's added
	EventSegment  = "segment"  // A segment of a transcription or translation
	EventDone     = "done"     // The result, which is the last event
	EventError    = "error"    // Why it failed, which is the last event
)
