package cmd

import (
	"fmt"
	"io"
	"strings"
	"time"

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

// textPrinter prints the text of the segments, a paragraph for each
// speaker
type textPrinter struct {
	w       io.Writer
	started bool // A segment's text was printed
	turn    bool // The speaker changed after the last segment
}

// subtitlePrinter prints the segments as subtitles, whose cues are segments
// joined to be read, which end where the speaker changes, and the next
// starts with the mark of a new speaker
type subtitlePrinter struct {
	w      *subtitle.Writer
	joiner *subtitle.Joiner
	added  bool // A segment was added to the joiner
	turn   bool // The speaker changed, so the next cue starts with turnMark
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// turnMark starts a cue whose speaker isn't the last one's, as captions
// mark a new speaker who isn't named
const turnMark = ">> "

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
		return &subtitlePrinter{w: writer, joiner: subtitle.NewJoiner(writer)}, nil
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

// Segment prints the segment's text, after a space, or a blank line when
// the speaker changed before it
func (p *textPrinter) Segment(s *schema.Segment) error {
	text := strings.Join(strings.Fields(s.Text), " ")
	if text != "" {
		separator := ""
		switch {
		case p.started && p.turn:
			separator = "\n\n"
		case p.started:
			separator = " "
		}
		if _, err := fmt.Fprint(p.w, separator+text); err != nil {
			return err
		}
		p.started, p.turn = true, false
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
	cue := subtitle.Cue{Start: time.Duration(s.Start), End: time.Duration(s.End), Text: strings.TrimSpace(s.Text)}
	if cue.Text != "" {
		if !p.added && p.turn {
			cue.Text = turnMark + cue.Text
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
		p.joiner, p.added, p.turn = subtitle.NewJoiner(p.w), false, true
	}
	return nil
}

// Close writes the last cue, and the WebVTT header without any
func (p *subtitlePrinter) Close() error {
	return p.joiner.Close()
}
