package epicgames

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Sentinel is the type of this package's Err constants. Being constants,
// they cannot be reassigned. Test for one with [errors.Is].
type Sentinel string

// Error returns the sentinel's text.
func (s Sentinel) Error() string { return string(s) }

// What can go wrong, as a caller needs to tell it apart.
const (
	// ErrCodeRefused: Epic does not know the authorization code. It was
	// mistyped, has expired or has been used before: Epic answers the same
	// for all three. The player gets a new code.
	ErrCodeRefused Sentinel = "epicgames: Epic refused the authorization code"
	// ErrSignInAgain: the refresh token no longer works, so the stored
	// sign-in is dead and the player must sign in again.
	ErrSignInAgain Sentinel = "epicgames: the sign-in no longer works, the player must sign in again"
	// ErrCorrectiveAction: Epic wants the player to do something on its own
	// site first, such as accept a new EULA or privacy policy. The sign-in is
	// not dead; it is refused until they have.
	ErrCorrectiveAction Sentinel = "epicgames: Epic wants the player to accept something on its site first"
	// ErrUnauthorized: Epic answered 401, so the access token is no longer
	// accepted and renewing the sign-in is the thing to try. From the store
	// that means every entry in the failed answer has status 401, as for
	// [ErrNotFound]. It is also what a call that needs a sign-in fails with
	// when it is given none, and what a call that asks by the player's
	// account id fails with when the sign-in has none: such a call is not
	// sent to Epic.
	ErrUnauthorized Sentinel = "epicgames: Epic did not accept the access token"
	// ErrForbidden: the sign-in is good but may not read what was asked for,
	// such as another account's entitlements.
	ErrForbidden Sentinel = "epicgames: the sign-in may not read this"
	// ErrNotFound: Epic says what was asked for does not exist. From the
	// store that means every entry in the failed answer has status 404: with
	// other statuses among them, the [*Error] is of no kind. A partial answer
	// is [ErrPartial] instead, whatever is missing from it.
	ErrNotFound Sentinel = "epicgames: Epic has no such thing"
	// ErrPartial: the call ran to its end and Epic gave some of what was
	// asked for, but failed for the rest. The result returned with the error
	// is everything Epic would give. What Epic said about each failure is in
	// the GraphQL field of the [*Error], which [errors.As] finds. A call that
	// a failure cut short, or that Epic gave nothing, is not of this kind.
	ErrPartial Sentinel = "epicgames: Epic failed for part of what was asked for"
	// ErrRateLimited: Epic answered 429, and waiting as long as the client
	// was allowed to did not help.
	ErrRateLimited Sentinel = "epicgames: rate limited by Epic"
	// ErrUnreachable: the request got no answer from Epic.
	ErrUnreachable Sentinel = "epicgames: Epic could not be reached"
	// ErrUnexpectedAnswer: Epic answered with something the client does not
	// understand: a page that is not JSON, JSON of another shape than
	// expected, or a redirect, whether or not the HTTP client followed it. It
	// usually means Epic has changed, or no longer accepts the client's
	// user-agent.
	ErrUnexpectedAnswer Sentinel = "epicgames: Epic answered with something unexpected"
	// ErrSearchLimit: a search of the store found more offers than Epic lets
	// anyone read, which is the first 10,000. Those are returned with the
	// error; a narrower search reaches the others.
	ErrSearchLimit Sentinel = "epicgames: the search found more offers than Epic gives"
)

// Epic's error codes that the client gives a meaning.
const (
	codeAuthorizationCodeNotFound = "errors.com.epicgames.account.oauth.authorization_code_not_found"
	codeInvalidRefreshToken       = "errors.com.epicgames.account.auth_token.invalid_refresh_token" //nolint:gosec // An error code, not a credential.
	codeCorrectiveActionRequired  = "errors.com.epicgames.oauth.corrective_action_required"
)

// Error is a failure Epic answered with. It says which service answered
// what, so "Epic changed" can be told from "the player must sign in again".
type Error struct {
	// Service is the service that was asked and Call what it was asked for,
	// in words. Neither holds a token or an account id.
	Service Service
	Call    string
	// Status is the HTTP status of the answer.
	Status int

	// RedirectedTo is the host that answered, when Epic redirected the
	// request there and the caller's HTTP client followed. It is empty for an
	// answer to the request as it was sent. What the host answered is then
	// left out, but for Status and ContentType: it is no answer to what was
	// asked. Only the host is kept, as an address can hold an account id.
	RedirectedTo string

	// Code, NumericCode, Message and MessageVars are Epic's error document:
	// errorCode, numericErrorCode, errorMessage and messageVars. They are
	// empty when the answer was not one.
	Code        string
	NumericCode int
	Message     string
	MessageVars []string

	// GraphQL holds the errors of an answer from the store's GraphQL
	// service, without those that only say Epic has no such offer or no store
	// page for one, where the call takes that for an answer.
	GraphQL []GraphQLError

	// ContentType and Body describe an answer that was neither of the two:
	// Body is the start of what Epic sent. After a redirect there is only
	// ContentType.
	ContentType string
	Body        string

	// Err is why the answer could not be read, when that is what failed.
	Err error

	// reach is how much of the call the entries in GraphQL speak for.
	reach reach
}

// reach is how much of what a call was asked for the entries in an [Error]
// speak for. Only the call can tell: it knows what it was asked for and what
// it kept.
type reach int

const (
	// reachAll: Epic gave nothing of what was asked for.
	reachAll reach = iota
	// reachPart: the call returned a partial answer.
	reachPart
	// reachEarlier: a failure of another kind ended the call after these.
	// The kind of the whole is that failure's, so these have none.
	reachEarlier
)

// GraphQLError is one entry of the errors list in an answer from the store's
// GraphQL service.
type GraphQLError struct {
	Message         string            `json:"message"`
	Status          int               `json:"status"`
	Path            []any             `json:"path"`
	CorrelationID   string            `json:"correlationId"`
	ServiceResponse string            `json:"serviceResponse"`
	Locations       []GraphQLLocation `json:"locations"`
}

// GraphQLLocation is a place in the query a [GraphQLError] points at.
type GraphQLLocation struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// maxMessage is how much of a GraphQL error's message Error prints. The
// whole message is in the GraphQL field.
const maxMessage = 200

func (e *Error) Error() string {
	if e.RedirectedTo != "" {
		return fmt.Sprintf("epicgames: %s: the %s service redirected the request to %s, which answered %d with %q",
			e.Call, e.Service, e.RedirectedTo, e.Status, e.ContentType)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "epicgames: %s: the %s service answered %d", e.Call, e.Service, e.Status)
	switch {
	case e.Code != "":
		fmt.Fprintf(&b, " %s", e.Code)
		if e.NumericCode != 0 {
			fmt.Fprintf(&b, " (%d)", e.NumericCode)
		}
		if e.Message != "" {
			fmt.Fprintf(&b, ": %s", e.Message)
		}
	case len(e.GraphQL) > 0:
		// Epic's messages can run to many thousands of characters.
		msg := e.GraphQL[0].Message
		if len(msg) > maxMessage {
			msg = msg[:maxMessage] + "…"
		}
		fmt.Fprintf(&b, ": %s", msg)
		if e.GraphQL[0].Status != 0 {
			fmt.Fprintf(&b, " (status %d)", e.GraphQL[0].Status)
		}
		if n := len(e.GraphQL) - 1; n > 0 {
			fmt.Fprintf(&b, " and %d more", n)
		}
	case e.Err != nil:
		fmt.Fprintf(&b, ", which could not be read: %v", e.Err)
	default:
		fmt.Fprintf(&b, " with %q, not an Epic error", e.ContentType)
	}
	return b.String()
}

// Unwrap returns why the answer could not be read, if that is what failed.
func (e *Error) Unwrap() error { return e.Err }

// Is reports whether the error is of the kind target names, so that
// errors.Is(err, ErrSignInAgain) and the like work.
func (e *Error) Is(target error) bool {
	s, ok := target.(Sentinel)
	if !ok {
		return false
	}
	if e.RedirectedTo != "" || e.Status >= 300 && e.Status < 400 {
		return s == ErrUnexpectedAnswer
	}
	switch s {
	case ErrCodeRefused:
		return e.Code == codeAuthorizationCodeNotFound
	case ErrSignInAgain:
		return e.Code == codeInvalidRefreshToken
	case ErrCorrectiveAction:
		return e.Code == codeCorrectiveActionRequired
	case ErrUnauthorized:
		return e.Status == http.StatusUnauthorized || e.storeGaveOnly(http.StatusUnauthorized)
	case ErrForbidden:
		return e.Status == http.StatusForbidden && e.Code != ""
	case ErrNotFound:
		return e.Status == http.StatusNotFound || e.storeGaveOnly(http.StatusNotFound)
	case ErrPartial:
		return e.reach == reachPart
	case ErrUnexpectedAnswer:
		// A bare 429 is a rate limit, which is nothing unexpected.
		return e.Code == "" && len(e.GraphQL) == 0 && e.Status != http.StatusTooManyRequests
	}
	return false
}

// storeGaveOnly reports whether the store gave nothing of what was asked for
// and every entry it sent has the given status. The store answers 200 itself
// and puts the status of the service that refused in each entry.
func (e *Error) storeGaveOnly(status int) bool {
	return e.reach == reachAll && len(e.GraphQL) > 0 &&
		!slices.ContainsFunc(e.GraphQL, func(g GraphQLError) bool { return g.Status != status })
}

// UnreachableError is a request that got no answer: the name did not
// resolve, the connection failed, or it timed out. A context that was
// cancelled or ran out is not one: that error is returned as it is.
type UnreachableError struct {
	Service Service
	Call    string
	Err     error
}

func (e *UnreachableError) Error() string {
	return fmt.Sprintf("epicgames: %s: the %s service could not be reached: %v", e.Call, e.Service, e.Err)
}

// Unwrap returns the transport's error.
func (e *UnreachableError) Unwrap() error { return e.Err }

// Is reports whether target is [ErrUnreachable].
func (e *UnreachableError) Is(target error) bool { return target == ErrUnreachable }

// RateLimitError is a rate limit the client could not wait out, within the
// patience it was given or before the context ended.
type RateLimitError struct {
	Service Service
	Call    string
	// Waited is how long the client waited before giving up.
	Waited time.Duration
	// RetryAfter is how long Epic said to wait, when it said: zero
	// otherwise.
	RetryAfter time.Duration
	// Answer is the answer that carried the limit. The client always sets it;
	// it is nil only when a caller constructs a RateLimitError without one.
	Answer *Error
	// Cause is the context's error, when the context ended the waiting.
	Cause error
}

func (e *RateLimitError) Error() string {
	s := fmt.Sprintf("epicgames: %s: rate limited by the %s service", e.Call, e.Service)
	if e.Answer != nil {
		s += fmt.Sprintf(" (status %d)", e.Answer.Status)
	}
	s += fmt.Sprintf(", gave up after waiting %s", e.Waited.Round(time.Second))
	if e.RetryAfter > 0 {
		s += fmt.Sprintf("; Epic said to wait %s", e.RetryAfter.Round(time.Second))
	}
	return s
}

// Unwrap returns the answer that carried the limit, unless a caller
// constructed the error without one, and the context's error when the
// context ended the waiting.
func (e *RateLimitError) Unwrap() []error {
	var errs []error
	if e.Answer != nil {
		errs = append(errs, e.Answer)
	}
	if e.Cause != nil {
		errs = append(errs, e.Cause)
	}
	return errs
}

// Is reports whether target is [ErrRateLimited].
func (e *RateLimitError) Is(target error) bool { return target == ErrRateLimited }
