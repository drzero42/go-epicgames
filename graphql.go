package epicgames

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// graphql sends one query to the store's GraphQL service and decodes the
// data of the answer into data. r holds the call's name, its sign-in and
// what it needs of it; the rest of r is filled in here.
//
// It returns the errors Epic sent in the answer, for the call to give to
// outcome; data holds whatever came beside them. Those that say an offer has
// no store page are left out: see [GraphQLError.saysNoStorePage]. The error
// means that the request failed whole, and then data is not to be used: there
// was no answer, its status was not 2xx, it came from where a redirect led, it
// did not decode, or it had neither data nor errors.
func (c *Client) graphql(ctx context.Context, r call, query string, variables map[string]any, data any) ([]GraphQLError, error) {
	if variables == nil {
		variables = map[string]any{}
	}
	body, err := json.Marshal(struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}{query, variables})
	if err != nil {
		return nil, fmt.Errorf("epicgames: %s: %w", r.name, err)
	}
	r.service = ServiceStore
	r.method = http.MethodPost
	r.url = c.endpoints.Store
	r.contentType = "application/json"
	r.body = body
	answer, err := c.send(ctx, r)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Data   json.RawMessage `json:"data"`
		Errors []GraphQLError  `json:"errors"`
	}
	if err := decode(r, answer, &doc); err != nil {
		return nil, err
	}
	failed := slices.DeleteFunc(doc.Errors, GraphQLError.saysNoStorePage)
	hasData := len(doc.Data) > 0 && string(doc.Data) != "null"
	if hasData {
		if err := decode(r, doc.Data, data); err != nil {
			return nil, err
		}
	}
	if !hasData && len(failed) == 0 {
		return nil, unexpectedAnswer(r.service, r.name, errors.New("the answer has neither data nor errors"))
	}
	return failed, nil
}

// saysNoStorePage reports whether the error says that an offer has no store
// page, which Epic answers for some offers with a 404 for their offerMappings.
// That is an answer, not a failure, whichever call asked for the offer.
func (g GraphQLError) saysNoStorePage() bool {
	return g.Status == http.StatusNotFound && len(g.Path) > 0 && g.Path[len(g.Path)-1] == "offerMappings"
}

// outcome is the error of a call to the store, and the one place that says
// whether the call got a partial answer. entries are the errors Epic sent for
// the parts that failed, kept says whether the call kept anything Epic gave,
// and ended is the failure that ended the call, or nil when it ran to its end.
//
//   - Without entries it is ended: nil for a call that got everything.
//   - A call that ran to its end has the entries in one [*Error], which is
//     [ErrPartial] when the call kept something, and not when Epic gave
//     nothing or the call takes nothing that comes with errors.
//   - A call that was cut short has ended's kind. The entries are joined to
//     it in an [*Error] of their own, which [errors.As] finds first.
func outcome(name string, entries []GraphQLError, kept bool, ended error) error {
	if len(entries) == 0 {
		return ended
	}
	e := &Error{Service: ServiceStore, Call: name, Status: http.StatusOK, GraphQL: entries}
	switch {
	case ended != nil:
		e.reach = reachEarlier
		return errors.Join(e, ended)
	case kept:
		e.reach = reachPart
	}
	return e
}

// unexpectedAnswer is the error for an answer of a shape the client does not
// understand. reason says what is wrong with it.
func unexpectedAnswer(service Service, name string, reason error) *Error {
	return &Error{Service: service, Call: name, Status: http.StatusOK, Err: reason}
}

// What the store accepts in one request. A field may be asked for at most
// 60 times under one top-level field: 61 are refused with status 400. A query
// may hold at most 2500 tokens: one of 2501 is refused with status 500. The
// client stays a little under the second, in case it counts tokens another
// way than Epic does.
const (
	maxAliases  = 60
	tokenBudget = 2400
)

// argument is an argument of a field: its name and its GraphQL type, such as
// sandboxId and String!. The variable that gives its value is named after it,
// with a suffix where one query gives the argument several times.
type argument struct {
	name, kind string
}

// variable is the name of the argument's variable, without the $.
func (a argument) variable(suffix string) string { return a.name + suffix }

// declare declares the argument's variable.
func (a argument) declare(suffix string) string {
	return "$" + a.variable(suffix) + ": " + a.kind
}

// pass gives the argument its variable.
func (a argument) pass(suffix string) string {
	return a.name + ": $" + a.variable(suffix)
}

// given is an argument with its value, for one a query gives a single value.
type given struct {
	argument
	value any
}

// declarations declares the variables of args, in parentheses and with a
// space after them, or is empty when there are none.
func declarations(args []given) string {
	if len(args) == 0 {
		return ""
	}
	decl := make([]string, len(args))
	for i, a := range args {
		decl[i] = a.declare("")
	}
	return "(" + strings.Join(decl, ", ") + ") "
}

// variablesOf holds the value of each of args under its variable's name.
func variablesOf(args []given) map[string]any {
	variables := make(map[string]any, len(args))
	for _, a := range args {
		variables[a.variable("")] = a.value
	}
	return variables
}

// selectionSet is what a query asks for of a thing: the fields, written out,
// and the variables they use, which the query is to declare.
type selectionSet struct {
	text string
	uses []given
}

// with is the selection with the fields of other after its own.
func (s selectionSet) with(other selectionSet) selectionSet {
	return selectionSet{text: s.text + " " + other.text, uses: slices.Concat(s.uses, other.uses)}
}

// aliased describes a query that asks for one field several times under one
// top-level field, each time under an alias: n0, n1 and so on. The store
// allows five top-level fields a request, but many fields below one.
type aliased struct {
	// top is the top-level field and field the field asked for under it.
	top, field string
	// each are the field's arguments that differ from thing to thing.
	each []argument
	// shared are the field's arguments that are the same for every thing.
	shared []given
	// selection is what is asked for of each.
	selection selectionSet
	// missing says that the store answers null for a thing it does not
	// have, with an error of status 404 beside it. That is an answer, not a
	// failure.
	missing bool
}

// query writes the query for n aliases.
func (q aliased) query(n int) string {
	var decl, fields []string
	for _, a := range slices.Concat(q.shared, q.selection.uses) {
		decl = append(decl, a.declare(""))
	}
	for i := range n {
		var args []string
		for _, a := range q.each {
			decl = append(decl, a.declare(strconv.Itoa(i)))
			args = append(args, a.pass(strconv.Itoa(i)))
		}
		for _, a := range q.shared {
			args = append(args, a.pass(""))
		}
		fields = append(fields, fmt.Sprintf("%s: %s(%s) { %s }", alias(i), q.field, strings.Join(args, ", "), q.selection.text))
	}
	return fmt.Sprintf("query (%s) { %s { %s } }", strings.Join(decl, ", "), q.top, strings.Join(fields, " "))
}

// variables holds the variables of the query for n aliases. values gives the
// values of the arguments in each for one alias, in their order.
func (q aliased) variables(n int, values func(alias int) []any) map[string]any {
	variables := variablesOf(slices.Concat(q.shared, q.selection.uses))
	for i := range n {
		of := values(i)
		for j, a := range q.each {
			variables[a.variable(strconv.Itoa(i))] = of[j]
		}
	}
	return variables
}

// fit is how many aliases one request holds: as many as the store allows,
// or fewer when the selection is long.
func (q aliased) fit() int {
	fixed := countTokens(q.query(0))
	each := countTokens(q.query(1)) - fixed
	return max(1, min(maxAliases, (tokenBudget-fixed)/each))
}

// alias is the alias of the field numbered i.
func alias(i int) string { return fmt.Sprintf("n%d", i) }

// countTokens counts the tokens of a GraphQL query: each name, number and
// punctuation mark is one, "..." is one, and spaces and commas are none.
// It does not know strings or comments, which the client's queries do not
// use.
func countTokens(query string) int {
	n := 0
	inWord := false
	for i := 0; i < len(query); i++ {
		ch := query[i]
		switch {
		case ch == '_' || ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z':
			if !inWord {
				n++
			}
			inWord = true
			continue
		case ch == ' ' || ch == ',' || ch == '\n' || ch == '\t' || ch == '\r':
		case strings.HasPrefix(query[i:], "..."):
			n++
			i += 2
		default:
			n++
		}
		inWord = false
	}
	return n
}

// aliasOf returns the alias an error is about: the second step of a path
// that starts at top.
func aliasOf(g GraphQLError, top string) (string, bool) {
	if len(g.Path) < 2 || g.Path[0] != top {
		return "", false
	}
	a, ok := g.Path[1].(string)
	return a, ok
}

// askEach asks q of n things, as many a request as fit, and hands each
// answer to keep: nil where Epic answered null. r is what every request is
// made from, as graphql takes it. values gives the values of q's arguments
// in each for one thing, in their order.
//
// When the store answers a request with data and errors both, the things
// the errors are about are not kept, the rest are, and the asking goes on.
// The error returned at the end holds those errors. A request that fails
// whole, or that Epic gives nothing but errors for, ends the asking.
func askEach[T any](ctx context.Context, c *Client, r call, q aliased, n int,
	values func(thing int) []any, keep func(thing int, answer *T),
) error {
	perRequest := q.fit()
	var failed []GraphQLError
	kept := false
	for start := 0; start < n; start += perRequest {
		size := min(n-start, perRequest)
		variables := q.variables(size, func(alias int) []any { return values(start + alias) })
		var data map[string]map[string]*T
		entries, err := c.graphql(ctx, r, q.query(size), variables, &data)
		answers := data[q.top]
		if err == nil && answers == nil {
			err = outcome(r.name, entries, false, nil)
		}
		if err != nil {
			return outcome(r.name, failed, kept, err)
		}

		bad := map[string]bool{}
		for _, g := range entries {
			a, ok := aliasOf(g, q.top)
			if ok && q.missing && g.Status == http.StatusNotFound && len(g.Path) == 2 {
				continue
			}
			if ok {
				bad[a] = true
			}
			failed = append(failed, g)
		}
		lost := 0
		for a := range size {
			answer, ok := answers[alias(a)]
			switch {
			case bad[alias(a)]:
			case ok:
				keep(start+a, answer)
				kept = true
			default:
				lost++
			}
		}
		if lost > 0 {
			return outcome(r.name, failed, kept, unexpectedAnswer(ServiceStore, r.name,
				fmt.Errorf("the answer leaves out %d of the %d things asked for, without an error for them", lost, size)))
		}
	}
	return outcome(r.name, failed, kept, nil)
}

// follow reads a list page by page. page reads the page a cursor leads to,
// the first for the empty cursor, and returns its records and the cursor of
// the page after it, empty on the last.
//
// An error from page ends the reading, and so does a cursor Epic has given
// before, which would never end. What was read is returned either way.
func follow[T any](service Service, name string, page func(cursor string) ([]T, string, error)) ([]T, error) {
	var all []T
	seen := map[string]bool{}
	cursor := ""
	for {
		records, next, err := page(cursor)
		if err != nil {
			return all, err
		}
		all = append(all, records...)
		if next == "" {
			return all, nil
		}
		if seen[next] {
			return all, unexpectedAnswer(service, name, errors.New("the answer names a cursor Epic has given before"))
		}
		seen[next] = true
		cursor = next
	}
}
