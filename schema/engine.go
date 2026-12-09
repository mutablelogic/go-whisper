package schema

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// The names of the engines
const (
	EngineWhisper  = "whisper"  // whisper.cpp: speech to text, and translation to English
	EngineParakeet = "parakeet" // whisper.cpp's port of NVIDIA's Parakeet: speech to text, in 25 European languages
	EngineLlamaCpp = "llamacpp" // llama.cpp: text to speech
)
