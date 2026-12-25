package platform

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"salescompel/internal/contract"
	gql "salescompel/internal/graphql"
	"salescompel/internal/metadata"
	soqleng "salescompel/internal/soql"
)

// gqlConnection is one resolved record page. Edges and page info read it.
type gqlConnection struct {
	rows      []any
	start     int
	hasNext   bool
	total     *int
	aggregate map[string]any
}

// gqlEdge is one row and its opaque cursor.
type gqlEdge struct {
	node   any
	cursor string
}

// gqlCursor encodes an offset as an opaque cursor. The shape is private to
// this server: clients only echo it back.
func gqlCursor(n int) string {
	return base64.RawURLEncoding.EncodeToString([]byte("o:" + strconv.Itoa(n)))
}

// gqlDecodeCursor reads one of gqlCursor's cursors.
func gqlDecodeCursor(s string) (int, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return 0, err
	}
	text, ok := strings.CutPrefix(string(raw), "o:")
	if !ok {
		return 0, fmt.Errorf("bad cursor")
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("bad cursor")
	}
	return n, nil
}

// gqlPageArgs reads first and after for a child connection, whose arguments
// are not coerced by the executor.
func gqlPageArgs(args map[string]any) (first, offset int, err error) {
	first = gqlFirst(args)
	if after, ok := args["after"].(string); ok && after != "" {
		offset, err = gqlDecodeCursor(after)
	}
	return first, offset, err
}

// gqlRequestState is what belongs to one request and must not live in the
// cached schema: who is asking, with their current sharing and catalog, and
// how many SOQL statements the request has compiled.
type gqlRequestState struct {
	account Principal
	queries int
}

type gqlRequestKey struct{}

// withGQLRequest starts one request's state.
func withGQLRequest(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, gqlRequestKey{}, &gqlRequestState{account: p})
}

// gqlRequestOf returns the state withGQLRequest stored. Running a record query
// without one is a programming error, so it fails instead of guessing a caller.
func gqlRequestOf(ctx context.Context) (*gqlRequestState, error) {
	state, ok := ctx.Value(gqlRequestKey{}).(*gqlRequestState)
	if !ok {
		return nil, errors.New("graphql: the request has no caller")
	}
	return state, nil
}

// chargeQuery counts one SOQL statement against the request's budget. A page,
// an aggregate and a child subquery each run one, so many aliases cannot
// multiply the database work of a single request.
func chargeQuery(ctx context.Context) error {
	state, err := gqlRequestOf(ctx)
	if err != nil {
		return err
	}
	state.queries++
	if state.queries > gqlMaxRecordQueries {
		return gqlErr("QUERY_TOO_COMPLEX", "The query asks for too many record queries")
	}
	return nil
}

// connectionResolver answers a top-level object connection with one SOQL query.
func (b *gqlBuilder) connectionResolver(o metadata.Object) gql.Resolver {
	return func(ctx *gql.Context, _ any, args map[string]any, sel []gql.Selection) (any, error) {
		page, err := b.planPage(ctx, o, args, sel)
		if err != nil {
			return nil, err
		}
		res, err := b.store.queryGraphQL(ctx.Context, page.query, soqleng.Options{MaxResultRows: page.first + 1})
		if err != nil {
			return nil, gqlWrap(err)
		}
		conn := &gqlConnection{start: page.offset, hasNext: len(res.Records) > page.first}
		for i, row := range res.Records {
			if i >= page.first {
				break
			}
			conn.rows = append(conn.rows, row)
		}
		if page.wantsTotal || page.wantsAggregate {
			if err := b.fillAggregates(ctx, page, conn); err != nil {
				return nil, err
			}
		}
		return conn, nil
	}
}

// childConnectionResolver answers a child relationship from the parent row's
// subquery result; the subquery ran with the parent page.
func (b *gqlBuilder) childConnectionResolver(rel metadata.ChildRelationship) gql.Resolver {
	return func(_ *gql.Context, src any, args map[string]any, _ []gql.Selection) (any, error) {
		first, offset, err := gqlPageArgs(args)
		if err != nil {
			return nil, gqlErr("INVALID_CURSOR", "The after cursor is not valid")
		}
		row, _ := src.(map[string]any)
		conn := &gqlConnection{start: offset}
		data, _ := row[rel.RelationshipName].(map[string]any)
		if data == nil {
			return conn, nil
		}
		records, _ := data["records"].([]map[string]any)
		conn.hasNext = len(records) > first
		total := offset + len(records)
		if !conn.hasNext {
			conn.total = &total // the subquery total is exact only when it did not overflow
		}
		for i, record := range records {
			if i >= first {
				break
			}
			conn.rows = append(conn.rows, record)
		}
		return conn, nil
	}
}

// fillAggregates runs the COUNT and aggregate query the selection asked for.
func (b *gqlBuilder) fillAggregates(ctx *gql.Context, page *gqlPage, conn *gqlConnection) error {
	if err := chargeQuery(ctx); err != nil {
		return err
	}
	q := &soqleng.Query{From: page.query.From, Where: page.query.Where}
	q.Select = []soqleng.SelectItem{&soqleng.Aggregate{Func: "COUNT", Arg: &soqleng.FieldRef{Path: []string{"Id"}}, Alias: "count"}}
	type target struct{ field, op string }
	targets := map[string]target{}
	fields := make([]string, 0, len(page.aggregateFields))
	for field := range page.aggregateFields {
		if field != "count" {
			fields = append(fields, field)
		}
	}
	sort.Strings(fields)
	n := 0
	for _, field := range fields {
		for _, op := range page.aggregateFields[field] {
			n++
			alias := "a" + strconv.Itoa(n)
			q.Select = append(q.Select, &soqleng.Aggregate{Func: strings.ToUpper(op),
				Arg: &soqleng.FieldRef{Path: []string{field}}, Alias: alias})
			targets[alias] = target{field: field, op: op}
		}
	}
	res, err := b.store.queryGraphQL(ctx.Context, q, soqleng.Options{})
	if err != nil {
		return gqlWrap(err)
	}
	conn.aggregate = map[string]any{}
	row := map[string]any{}
	if len(res.Records) > 0 {
		row = res.Records[0]
	}
	count, _ := gqlNumber(row["count"])
	countInt := int(count)
	conn.total = &countInt
	conn.aggregate["count"] = map[string]any{"value": countInt}
	for alias, t := range targets {
		value, _ := gqlNumber(row[alias])
		entry, _ := conn.aggregate[t.field].(map[string]any)
		if entry == nil {
			entry = map[string]any{}
			conn.aggregate[t.field] = entry
		}
		entry[t.op] = value
	}
	return nil
}

// queryGraphQL runs one statement as the caller of the current request.
func (s *Store) queryGraphQL(ctx context.Context, q *soqleng.Query, opt soqleng.Options) (soqleng.Result, error) {
	state, err := gqlRequestOf(ctx)
	if err != nil {
		return soqleng.Result{}, err
	}
	return s.queryAST(ctx, state.account, q, opt)
}

// queryAST runs one hand-built SOQL statement in the caller's tenant
// transaction.
func (s *Store) queryAST(ctx context.Context, p Principal, q *soqleng.Query, opt soqleng.Options) (soqleng.Result, error) {
	var out soqleng.Result
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		var e error
		out, e = s.recordTx(p).QueryAST(ctx, q, opt)
		return e
	})
	return out, e
}

// gqlError is a GraphQL error with a Salesforce-style code extension.
type gqlError struct {
	msg string
	ext map[string]any
}

func (e *gqlError) Error() string              { return e.msg }
func (e *gqlError) Extensions() map[string]any { return e.ext }

// gqlErr builds a coded GraphQL error.
func gqlErr(code, msg string) error { return &gqlError{msg: msg, ext: map[string]any{"code": code}} }

// gqlWrap carries an API error's code and fields into the GraphQL response.
func gqlWrap(err error) error {
	var api *contract.APIError
	if !errors.As(err, &api) {
		return err
	}
	ext := map[string]any{"code": api.Code}
	if len(api.Fields) > 0 {
		ext["fields"] = api.Fields
	}
	return &gqlError{msg: api.Message, ext: ext}
}
