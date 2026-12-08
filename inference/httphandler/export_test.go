package httphandler

// Spoken returns the language of most of the segments' text
var Spoken = spoken

// SetLiveBacklog sets the most live audio which waits, in bytes, and
// returns the function which restores it
func SetLiveBacklog(n int) func() {
	previous := liveBacklog
	liveBacklog = n
	return func() { liveBacklog = previous }
}
