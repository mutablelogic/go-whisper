package ggml

import (
	"slices"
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

type sourceLine struct {
	source string
	line   logLine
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
	goSources  []*logSource // Sources which log through Log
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
// from then have their source. Text of a line not yet ended goes to the
// last function.
func SetLog(fn LogFn) {
	logMu.Lock()
	last := logFn
	var pending []sourceLine
	for _, s := range append(slices.Clone(logSources), goSources...) {
		if line, ok := s.flush(); ok {
			pending = append(pending, sourceLine{s.name, line})
		}
	}
	logFn = fn
	for i := len(logSources) - 1; i >= 0; i-- {
		logSources[i].apply(fn != nil)
	}
	logMu.Unlock()

	if last != nil {
		for _, p := range pending {
			emit(last, p.source, []logLine{p.line})
		}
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

// Log sends a message from a library which logs through Go, such as
// FFmpeg through go-media, to the SetLog function, joined into lines like
// the others. It's dropped when there's no function.
func Log(level LogLevel, source, text string) {
	logMu.Lock()
	fn := logFn
	if fn == nil {
		logMu.Unlock()
		return
	}
	var s *logSource
	for _, src := range goSources {
		if src.name == source {
			s = src
			break
		}
	}
	if s == nil {
		s = &logSource{name: source}
		goSources = append(goSources, s)
	}
	lines := s.write(level, text)
	logMu.Unlock()
	emit(fn, source, lines)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func emit(fn LogFn, source string, lines []logLine) {
	for _, line := range lines {
		if text := strings.TrimSpace(line.text); text != "" {
			fn(line.level, source, text)
		}
	}
}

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

// flush returns the text of a line not yet ended, and forgets it
func (s *logSource) flush() (logLine, bool) {
	defer s.line.Reset()
	if s.line.Len() == 0 {
		return logLine{}, false
	}
	return logLine{s.level, s.line.String()}, true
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
	emit(fn, s.name, lines)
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
