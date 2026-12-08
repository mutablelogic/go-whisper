package cmd

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	// Packages
	subtitle "github.com/mutablelogic/go-metadata/pkg/subtitle"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// printer prints the segments of a transcription, as they arrive, in a
// format, and what's left once they have
type printer interface {
	Segment(*schema.Segment) error
	Close() error
}

// segmentPrinter prints each segment on a line, with its times
type segmentPrinter struct {
	w io.Writer
}

// textPrinter prints the text of the segments, as it is, a paragraph for
// each speaker
type textPrinter struct {
	w       io.Writer
	started bool   // A segment's text was printed
	turn    bool   // The speaker changed after the last segment
	space   string // The whitespace the last segment ended with
}

// subtitlePrinter prints the segments as subtitles, whose cues are segments
// joined to be read, which end where the speaker changes, and the next
// starts with the mark of a new speaker
type subtitlePrinter struct {
	w      *subtitle.Writer
	joiner *subtitle.Joiner
	escape bool // The text is escaped, as WebVTT's text is markup
	added  bool // A segment was added to the joiner
	turn   bool // The speaker changed, so the next cue starts with turnMark
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// turnMark starts a cue whose speaker isn't the last one's, as captions
// mark a new speaker who isn't named
const turnMark = ">> "

// vttEscape escapes text as WebVTT's, whose cues' text is markup. SubRip
// has no escapes which players agree on, so its text isn't escaped.
var vttEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// newPrinter returns a printer of segments to w in the format, which is
// segments, text, srt or vtt
func newPrinter(w io.Writer, format string) (printer, error) {
	switch format {
	case "", "segments":
		return &segmentPrinter{w: w}, nil
	case "text":
		return &textPrinter{w: w}, nil
	case string(subtitle.SRT), string(subtitle.VTT):
		writer, err := subtitle.NewWriter(w, subtitle.Format(format))
		if err != nil {
			return nil, err
		}
		return &subtitlePrinter{w: writer, joiner: newJoiner(writer), escape: format == string(subtitle.VTT)}, nil
	default:
		return nil, httpresponse.ErrBadRequest.Withf("invalid format %q", format)
	}
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

func (p *segmentPrinter) Segment(s *schema.Segment) error {
	_, err := fmt.Fprintln(p.w, line(s))
	return err
}

func (p *segmentPrinter) Close() error {
	return nil
}

// Segment prints the segment's text as it is, as the transcription's text
// is the segments' put together, or after a blank line when the speaker
// changed before it. A paragraph's text is trimmed: the whitespace a
// segment ends with is printed before the next one's text, in the same
// paragraph.
func (p *textPrinter) Segment(s *schema.Segment) error {
	if strings.TrimSpace(s.Text) != "" {
		text := s.Text
		switch {
		case !p.started:
			text = strings.TrimLeftFunc(text, unicode.IsSpace)
		case p.turn:
			text = "\n\n" + strings.TrimLeftFunc(text, unicode.IsSpace)
		default:
			text = p.space + text
		}
		trimmed := strings.TrimRightFunc(text, unicode.IsSpace)
		if _, err := fmt.Fprint(p.w, trimmed); err != nil {
			return err
		}
		p.started, p.turn, p.space = true, false, text[len(trimmed):]
	}
	p.turn = p.turn || s.SpeakerTurn
	return nil
}

// Close ends the last line
func (p *textPrinter) Close() error {
	if !p.started {
		return nil
	}
	_, err := fmt.Fprintln(p.w)
	return err
}

// Segment adds the segment to the cue being joined, and ends the cue when
// the speaker changes after it. whisper.cpp marks where the speaker
// changes, but not who speaks, so the next cue starts with turnMark, rather
// than a speaker.
func (p *subtitlePrinter) Segment(s *schema.Segment) error {
	cue := subtitle.Cue{Start: time.Duration(s.Start), End: time.Duration(s.End), Text: s.Text}
	if p.escape {
		cue.Text = vttEscape.Replace(cue.Text)
	}
	if strings.TrimSpace(cue.Text) != "" {
		if !p.added && p.turn {
			cue.Text = turnMark + strings.TrimLeftFunc(cue.Text, unicode.IsSpace)
		}
		if err := p.joiner.Add(&cue); err != nil {
			return err
		}
		p.added = true
	}
	if s.SpeakerTurn && p.added {
		// Closing the joiner writes its cue, and a new one joins the next
		if err := p.joiner.Close(); err != nil {
			return err
		}
		p.joiner, p.added, p.turn = newJoiner(p.w), false, true
	}
	return nil
}

// Close writes the last cue, and the WebVTT header without any
func (p *subtitlePrinter) Close() error {
	return p.joiner.Close()
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// newJoiner returns a joiner of segments into cues, which puts their text
// together as it is, as whisper.cpp's segments have their own spaces, or
// none, such as in Chinese
func newJoiner(w *subtitle.Writer) *subtitle.Joiner {
	joiner := subtitle.NewJoiner(w)
	joiner.Separator = ""
	return joiner
}
