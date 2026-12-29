package epicgames

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestARateLimitErrorKeepsItsKindWithOrWithoutAnAnswer(t *testing.T) {
	sentinels := []Sentinel{
		ErrCodeRefused, ErrSignInAgain, ErrCorrectiveAction, ErrUnauthorized,
		ErrForbidden, ErrNotFound, ErrPartial, ErrRateLimited, ErrUnreachable,
		ErrUnexpectedAnswer, ErrSearchLimit,
	}

	for _, answer := range []struct {
		name string
		err  *Error
	}{
		{"without answer", nil},
		{"with answer", &Error{Status: http.StatusTooManyRequests}},
	} {
		for _, cause := range []struct {
			name string
			err  error
		}{
			{"without cause", nil},
			{"with deadline", context.DeadlineExceeded},
			{"with cancellation", context.Canceled},
		} {
			t.Run(answer.name+"/"+cause.name, func(t *testing.T) {
				err := &RateLimitError{Answer: answer.err, Cause: cause.err}
				for _, sentinel := range sentinels {
					if got, want := errors.Is(err, sentinel), sentinel == ErrRateLimited; got != want {
						t.Errorf("errors.Is(err, %q) = %t, want %t", sentinel, got, want)
					}
				}

				var found *Error
				if got := errors.As(err, &found); got != (answer.err != nil) || found != answer.err {
					t.Errorf("errors.As(err, &found) = %t, found %p, want answer %p", got, found, answer.err)
				}
				for _, target := range []error{context.DeadlineExceeded, context.Canceled} {
					if got, want := errors.Is(err, target), cause.err == target; got != want {
						t.Errorf("errors.Is(err, %q) = %t, want %t", target, got, want)
					}
				}

				var wrapped []error
				if answer.err != nil {
					wrapped = append(wrapped, answer.err)
				}
				if cause.err != nil {
					wrapped = append(wrapped, cause.err)
				}
				if got := err.Unwrap(); !slices.Equal(got, wrapped) {
					t.Errorf("Unwrap() = %v, want %v", got, wrapped)
				}
			})
		}
	}
}

func TestARateLimitErrorMessageIncludesTheStatusOnlyWithAnAnswer(t *testing.T) {
	for _, tt := range []struct {
		name       string
		answer     *Error
		retryAfter time.Duration
		want       string
	}{
		{
			name: "without answer or retry-after",
			want: "epicgames: read library: rate limited by the library service, gave up after waiting 2s",
		},
		{
			name:       "without answer, with retry-after",
			retryAfter: 5 * time.Second,
			want:       "epicgames: read library: rate limited by the library service, gave up after waiting 2s; Epic said to wait 5s",
		},
		{
			name:   "with answer, without retry-after",
			answer: &Error{Status: http.StatusTooManyRequests},
			want:   "epicgames: read library: rate limited by the library service (status 429), gave up after waiting 2s",
		},
		{
			name:       "with answer and retry-after",
			answer:     &Error{Status: http.StatusTooManyRequests},
			retryAfter: 5 * time.Second,
			want:       "epicgames: read library: rate limited by the library service (status 429), gave up after waiting 2s; Epic said to wait 5s",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := &RateLimitError{
				Call: "read library", Service: ServiceLibrary, Waited: 2 * time.Second,
				Answer: tt.answer, RetryAfter: tt.retryAfter,
			}
			if got := err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}
