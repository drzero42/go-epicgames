package epicgames

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// call is one request to Epic.
type call struct {
	service Service
	// name says what is asked for, in words, for error messages.
	name   string
	method string
	url    string
	// auth is the whole Authorization header; empty sends none.
	auth string
	// contentType and body are set for a POST.
	contentType string
	body        []byte
}

// bearer is the Authorization header for a sign-in, or empty for the zero
// sign-in: the calls Epic answers without one are made without the header.
func bearer(s SignIn) string {
	if s.AccessToken == "" {
		return ""
	}
	return "bearer " + s.AccessToken
}

// The waits between tries when Epic limits the requests and does not say how
// long to wait.
//
// Nobody has seen Epic limit a request yet, so what follows a 429 here is the
// one thing the client does that the description does not back: see
// docs/adr/0002-rate-limits-before-seeing-one.md.
const (
	firstBackoff = 5 * time.Second
	maxBackoff   = time.Minute
)

// send makes the request, paced, and returns the body of a 2xx answer. When
// Epic answers 429 it waits, for as long as a Retry-After header says or for
// a time of its own, and tries again, for as long as the client's patience
// and ctx allow.
func (c *Client) send(ctx context.Context, r call) ([]byte, error) {
	pace := c.pacers[r.service]
	var waited time.Duration
	for try := 0; ; try++ {
		if err := c.sleep(ctx, pace.reserve(c.now())); err != nil {
			return nil, fmt.Errorf("epicgames: %s: %w", r.name, err)
		}
		status, header, body, err := c.roundTrip(ctx, r)
		if err != nil {
			return nil, err
		}
		if status >= 200 && status < 300 {
			return body, nil
		}
		answer := answerError(r, status, header, body)
		if status != http.StatusTooManyRequests {
			return nil, answer
		}

		said := retryAfter(header, c.now())
		wait := said
		if wait <= 0 {
			wait = min(firstBackoff<<min(try, 10), maxBackoff)
		}
		limit := &RateLimitError{Service: r.service, Call: r.name, Waited: waited, RetryAfter: said, Answer: answer}
		// The service is held back for the client's other calls too, also
		// when this one gives up.
		pace.hold(c.now().Add(wait))
		if waited+wait > c.patience {
			return nil, limit
		}
		if err := c.sleep(ctx, wait); err != nil {
			limit.Cause = err
			return nil, limit
		}
		waited += wait
	}
}

// roundTrip makes the request once.
func (c *Client) roundTrip(ctx context.Context, r call) (int, http.Header, []byte, error) {
	var reqBody io.Reader
	if r.body != nil {
		reqBody = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, reqBody)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("epicgames: %s: %w", r.name, err)
	}
	ua := c.identity.UserAgent
	if r.service == ServiceStore {
		ua = c.identity.StoreUserAgent
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json")
	if r.auth != "" {
		req.Header.Set("Authorization", r.auth)
	}
	if r.contentType != "" {
		req.Header.Set("Content-Type", r.contentType)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, nil, c.transportError(ctx, r, err)
	}
	body, err := io.ReadAll(resp.Body)
	if cerr := resp.Body.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, nil, nil, c.transportError(ctx, r, err)
	}
	return resp.StatusCode, resp.Header, body, nil
}

// transportError turns a failure to get an answer into what the caller sees.
// The address is left out of it: it can hold an account id.
func (c *Client) transportError(ctx context.Context, r call, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	if ctx.Err() != nil {
		return fmt.Errorf("epicgames: %s: %w", r.name, ctx.Err())
	}
	return &UnreachableError{Service: r.service, Call: r.name, Err: err}
}

// bodyStart is how much of an answer that is not an Epic error is kept in an
// [Error].
const bodyStart = 300

// answerError describes an answer that is not a success.
func answerError(r call, status int, header http.Header, body []byte) *Error {
	e := &Error{Service: r.service, Call: r.name, Status: status}
	var doc struct {
		ErrorCode        string         `json:"errorCode"`
		ErrorMessage     string         `json:"errorMessage"`
		NumericErrorCode int            `json:"numericErrorCode"`
		MessageVars      []string       `json:"messageVars"`
		Errors           []GraphQLError `json:"errors"`
	}
	if err := json.Unmarshal(body, &doc); err == nil && (doc.ErrorCode != "" || len(doc.Errors) > 0) {
		e.Code = doc.ErrorCode
		e.Message = doc.ErrorMessage
		e.NumericCode = doc.NumericErrorCode
		e.MessageVars = doc.MessageVars
		e.GraphQL = doc.Errors
		return e
	}
	e.ContentType = header.Get("Content-Type")
	e.Body = string(body[:min(len(body), bodyStart)])
	return e
}

// retryAfter reads how long Epic says to wait from a Retry-After header: a
// number of seconds or a date. It returns zero when the answer has none.
func retryAfter(header http.Header, now time.Time) time.Duration {
	v := strings.TrimSpace(header.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		return max(time.Duration(secs)*time.Second, 0)
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0)
	}
	return 0
}

// getJSON makes a GET and decodes the answer into v.
func (c *Client) getJSON(ctx context.Context, r call, v any) error {
	body, err := c.send(ctx, get(r))
	if err != nil {
		return err
	}
	return decode(r, body, v)
}

// decode reads an answer into v. What it could not read is not put in the
// error: it may hold tokens.
func decode(r call, body []byte, v any) error {
	if err := json.Unmarshal(body, v); err != nil {
		return &Error{Service: r.service, Call: r.name, Status: http.StatusOK, Err: err}
	}
	return nil
}

// decodeList reads a JSON list of records, keeping each record's own JSON
// for setRaw to store.
func decodeList[T any](r call, body []byte, setRaw func(*T, json.RawMessage)) ([]T, error) {
	var raws []json.RawMessage
	if err := decode(r, body, &raws); err != nil {
		return nil, err
	}
	return decodeRecords(r, raws, setRaw)
}

// decodeRecords reads each of raws into a T and gives it its own JSON.
func decodeRecords[T any](r call, raws []json.RawMessage, setRaw func(*T, json.RawMessage)) ([]T, error) {
	out := make([]T, len(raws))
	for i, raw := range raws {
		if err := decode(r, raw, &out[i]); err != nil {
			return nil, err
		}
		setRaw(&out[i], raw)
	}
	return out, nil
}

// get returns r as a GET.
func get(r call) call {
	r.method = http.MethodGet
	return r
}
