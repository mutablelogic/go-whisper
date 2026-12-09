package ggml

import (
	"strings"
	"sync"
	"unsafe"
)

///////////////////////////////////////////////////////////////////////////////
// CGO

/*
#include "log.h"
#include <stdlib.h>
*/
import "C"

///////////////////////////////////////////////////////////////////////////////
// TYPES

// LogLevel is the level of a native log message
type LogLevel int

// LogFn receives native log messages, a line at a time, with the library
// which logged it (ggml, whisper, parakeet, llama or mtmd)
type LogFn func(level LogLevel, source, text string)

// LogSetter sets a library's logger to cb with user_data, which are C
// function and data pointers, or back to its default when cb is nil
type LogSetter func(cb, userData unsafe.Pointer)

type logSource struct {
	name  string
	cName *C.char // user_data, so never freed
	set   LogSetter
	level LogLevel        // Of the line being joined
	line  strings.Builder // Text not yet ended by a newline
}

type logLine struct {
	level LogLevel
	text  string
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	LogLevelNone  LogLevel = C.GGML_LOG_LEVEL_NONE
	LogLevelDebug LogLevel = C.GGML_LOG_LEVEL_DEBUG
	LogLevelInfo  LogLevel = C.GGML_LOG_LEVEL_INFO
	LogLevelWarn  LogLevel = C.GGML_LOG_LEVEL_WARN
	LogLevelError LogLevel = C.GGML_LOG_LEVEL_ERROR
	LogLevelCont  LogLevel = C.GGML_LOG_LEVEL_CONT
)

var (
	logMu      sync.Mutex
	logFn      LogFn
	logSources = []*logSource{newLogSource("ggml", func(cb, userData unsafe.Pointer) {
		C.ggml_log_set(C.ggml_log_callback(cb), userData)
	})}
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// SetLog sends the native libraries' log messages to fn, or back to their
// default, stderr, when fn is nil. ggml's own logger is one for the
// process, which each library's setter also sets, so it's set last. whisper
// and parakeet set it again as they start a GPU backend, so ggml's messages
// from then have their source.
func SetLog(fn LogFn) {
	logMu.Lock()
	defer logMu.Unlock()
	logFn = fn
	for i := len(logSources) - 1; i >= 0; i-- {
		logSources[i].apply(fn != nil)
	}
}

// RegisterLog adds a library's logger, which the bindings call as they're
// initialised, so SetLog sets it too
func RegisterLog(name string, set LogSetter) {
	logMu.Lock()
	defer logMu.Unlock()
	for _, s := range logSources {
		if s.name == name {
			return
		}
	}
	s := newLogSource(name, set)
	logSources = append(logSources, s)

	// Its setter also sets ggml's, so set that again after
	if logFn != nil {
		s.apply(true)
		logSources[0].apply(true)
	}
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func newLogSource(name string, set LogSetter) *logSource {
	return &logSource{name: name, cName: C.CString(name), set: set}
}

func (s *logSource) apply(on bool) {
	if on {
		s.set(unsafe.Pointer(C.ggml_log_callback(C.ggml_go_log)), unsafe.Pointer(s.cName))
	} else {
		s.set(nil, nil)
	}
}

// write joins text into lines, and returns those it ended
func (s *logSource) write(level LogLevel, text string) []logLine {
	var lines []logLine

	// A new message ends one which had no newline
	if level != LogLevelCont {
		if s.line.Len() > 0 {
			lines = append(lines, logLine{s.level, s.line.String()})
			s.line.Reset()
		}
		s.level = level
	}
	s.line.WriteString(text)
	str := s.line.String()
	if i := strings.LastIndexByte(str, '\n'); i >= 0 {
		for _, line := range strings.Split(str[:i], "\n") {
			lines = append(lines, logLine{s.level, line})
		}
		s.line.Reset()
		s.line.WriteString(str[i+1:])
	}
	return lines
}

//export goGGMLLog
func goGGMLLog(level C.int, text *C.char, source unsafe.Pointer) {
	logMu.Lock()
	fn := logFn
	var s *logSource
	for _, src := range logSources {
		if unsafe.Pointer(src.cName) == source {
			s = src
			break
		}
	}
	if fn == nil || s == nil {
		logMu.Unlock()
		return
	}
	lines := s.write(LogLevel(level), C.GoString(text))
	logMu.Unlock()

	for _, line := range lines {
		if text := strings.TrimSpace(line.text); text != "" {
			fn(line.level, s.name, text)
		}
	}
}

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (l LogLevel) String() string {
	switch l {
	case LogLevelNone:
		return "none"
	case LogLevelDebug:
		return "debug"
	case LogLevelInfo:
		return "info"
	case LogLevelWarn:
		return "warn"
	case LogLevelError:
		return "error"
	case LogLevelCont:
		return "cont"
	default:
		return "unknown"
	}
}
