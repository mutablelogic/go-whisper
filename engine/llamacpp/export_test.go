package llamacpp

// Hold holds the model, as a request which it's speaking does, until the
// function which it returns is called, for the tests
func (m *Model) Hold() func() {
	m.sem <- struct{}{}
	return func() { <-m.sem }
}

// ContextSize is contextSize, for the tests
var ContextSize = contextSize

// Sentences is sentences, for the tests
var Sentences = sentences

// Chunks is chunks, for the tests
var Chunks = chunks

// VoiceList is voiceList, for the tests
var VoiceList = voiceList

// Clones reports whether the model clones a voice from a clip, for the tests
func (m *Model) Clones() bool {
	return m.speech.Info().SpeakerRef
}

// Speakable is speakable, for the tests
var Speakable = speakable
