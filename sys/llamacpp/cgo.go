package llamacpp

///////////////////////////////////////////////////////////////////////////////
// CGO

// The C++ wrapper in this directory is compiled by cgo, against ggml and
// llama.cpp as shared libraries (see the Makefile). GPU backends are not
// chosen at build time: on Linux they are loaded at runtime, and on macOS
// Metal is built into ggml. libmtmd, installed with llama.cpp, is the
// audio generation for speech, and llama.cpp's common library renders some
// models' text to speak.

/*
#cgo pkg-config: llama mtmd llama-common
#cgo CXXFLAGS: -std=c++17
*/
import "C"
