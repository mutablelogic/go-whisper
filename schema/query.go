package schema

import (
	"net/url"
	"strconv"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Query returns the request as a URL's query, without the values which
// aren't set
func (r ModelListRequest) Query() url.Values {
	values := page(r.Offset, r.Limit)
	set(values, "owned_by", r.OwnedBy)
	return values
}

// Query returns the request as a URL's query, without the values which
// aren't set
func (r VoiceListRequest) Query() url.Values {
	values := page(r.Offset, r.Limit)
	set(values, "model", r.Model)
	set(values, "language", r.Language)
	return values
}

// Query returns the request as a URL's query, without the values which
// aren't set
func (r TaskListRequest) Query() url.Values {
	values := page(r.Offset, r.Limit)
	set(values, "state", string(r.State))
	set(values, "kind", r.Kind)
	return values
}

// Query returns the request as a URL's query, without the values which
// aren't set
func (r TranslateRequest) Query() url.Values {
	values := url.Values{}
	set(values, "model", r.Model)
	if r.Prompt != nil {
		values.Set("prompt", *r.Prompt)
	}
	if r.Temperature != nil {
		values.Set("temperature", strconv.FormatFloat(*r.Temperature, 'g', -1, 64))
	}
	if r.Language != nil {
		values.Set("language", *r.Language)
	}
	if r.Window != nil {
		values.Set("window", r.Window.String())
	}
	if r.Gap != nil {
		values.Set("gap", r.Gap.String())
	}
	return values
}

// Query returns the request as a URL's query, without the values which
// aren't set
func (r TranscribeRequest) Query() url.Values {
	values := r.TranslateRequest.Query()
	if r.Diarize != nil {
		values.Set("diarize", strconv.FormatBool(*r.Diarize))
	}
	return values
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// page returns a query with the offset and limit, when they're set
func page(offset uint64, limit *uint64) url.Values {
	values := url.Values{}
	if offset > 0 {
		values.Set("offset", strconv.FormatUint(offset, 10))
	}
	if limit != nil {
		values.Set("limit", strconv.FormatUint(*limit, 10))
	}
	return values
}

// set sets a value, when it isn't empty
func set(values url.Values, key, value string) {
	if value != "" {
		values.Set(key, value)
	}
}
