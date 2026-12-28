package epicgames

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// graphql sends one query to the store's GraphQL service and decodes the
// data of the answer into data. An answer with errors is an [*Error]; data
// is still filled with whatever came beside them.
func (c *Client) graphql(ctx context.Context, s SignIn, name, query string, variables map[string]any, data any) error {
	if variables == nil {
		variables = map[string]any{}
	}
	body, err := json.Marshal(struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}{query, variables})
	if err != nil {
		return fmt.Errorf("epicgames: %s: %w", name, err)
	}
	r := call{
		service:     ServiceStore,
		name:        name,
		method:      http.MethodPost,
		url:         c.endpoints.Store,
		auth:        bearer(s),
		contentType: "application/json",
		body:        body,
	}
	answer, err := c.send(ctx, r)
	if err != nil {
		return err
	}
	var doc struct {
		Data   json.RawMessage `json:"data"`
		Errors []GraphQLError  `json:"errors"`
	}
	if err := decode(r, answer, &doc); err != nil {
		return err
	}
	if len(doc.Data) > 0 && string(doc.Data) != "null" {
		if err := decode(r, doc.Data, data); err != nil {
			return err
		}
	}
	if len(doc.Errors) > 0 {
		return &Error{Service: r.service, Call: r.name, Status: http.StatusOK, GraphQL: doc.Errors}
	}
	return nil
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

// aliased describes a query that asks for one field several times under one
// top-level field, each time under an alias: n0, n1 and so on. The store
// allows five top-level fields a request, but many fields below one.
type aliased struct {
	// top is the top-level field and field the field asked for under it.
	top, field string
	// shared declares the variables every alias uses, such as
	// "$l: String!". It may be empty.
	shared string
	// decl declares the variables alias i uses and args is the field's
	// arguments for alias i.
	decl, args func(i int) string
	// selection is what is asked for of each.
	selection string
}

// query writes the query for n aliases.
func (a aliased) query(n int) string {
	var b strings.Builder
	b.WriteString("query (")
	b.WriteString(a.shared)
	for i := range n {
		if i > 0 || a.shared != "" {
			b.WriteString(", ")
		}
		b.WriteString(a.decl(i))
	}
	fmt.Fprintf(&b, ") { %s {", a.top)
	for i := range n {
		fmt.Fprintf(&b, " %s: %s(%s) { %s }", alias(i), a.field, a.args(i), a.selection)
	}
	b.WriteString(" } }")
	return b.String()
}

// fit is how many aliases one request holds: as many as the store allows,
// or fewer when the selection is long.
func (a aliased) fit() int {
	fixed := countTokens(a.query(0))
	each := countTokens(a.query(1)) - fixed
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

// onlyMissing reports whether err is an answer whose every error says that
// one aliased field was not found. The store answers so when one of several
// things asked for does not exist, and gives null for it and the rest as
// usual.
func onlyMissing(err error) bool {
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusOK || len(e.GraphQL) == 0 {
		return false
	}
	for _, g := range e.GraphQL {
		if g.Status != http.StatusNotFound || len(g.Path) != 2 {
			return false
		}
	}
	return true
}
