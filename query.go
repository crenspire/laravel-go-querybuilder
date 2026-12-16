package querybuilder

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/pagination"
	"go.laravel.com/web"
)

// Query builds a model query from a request's query string. Start one with
// [For], [ForQuery], or [ForValues], name what the request may ask for, then
// run it with [Query.Get], [Query.Paginate], or the other methods that take
// a context. Like a model query, every method that names what's allowed
// returns a new Query and leaves the original unchanged.
type Query[T any] struct {
	ctx          context.Context
	values       url.Values
	base         *model.Builder[T]
	filters      []Filter
	sorts        []Sort
	defaultSorts []string
	includes     []Include
	fields       []string
	key          string
	configure    []func(cfg *Config)
}

// For starts a query of T models built from r's query string:
//
//	orders, err := querybuilder.For[models.Order](r).
//		AllowedFilters(querybuilder.Exact("status")).
//		AllowedSorts("created_at", "total").
//		Paginate(r)
func For[T any](r *web.Request) *Query[T] {
	return ForQuery(r, model.Query[T]())
}

// ForQuery starts from a model query of your own, such as one scoped to the
// signed-in user, and adds what r's query string asks for:
//
//	mine := model.Query[models.Order]().WhereEq("user_id", user.ID)
//	orders, err := querybuilder.ForQuery(r, mine).AllowedSorts("total").Get(r)
func ForQuery[T any](r *web.Request, base *model.Builder[T]) *Query[T] {
	return ForValues(r, r.URL.Query(), base)
}

// ForValues starts from base with the parameters in values, for code that
// has no request, such as a console command or a test. Without base, it
// starts from model.Query[T]().
func ForValues[T any](ctx context.Context, values url.Values, base ...*model.Builder[T]) *Query[T] {
	b := model.Query[T]()
	if len(base) > 0 && base[0] != nil {
		b = base[0]
	}

	return &Query[T]{ctx: ctx, values: values, base: b, key: "id"}
}

// clone returns a copy of q whose slices the copy may append to.
func (q *Query[T]) clone() *Query[T] {
	c := *q
	c.filters = slices.Clone(q.filters)
	c.sorts = slices.Clone(q.sorts)
	c.defaultSorts = slices.Clone(q.defaultSorts)
	c.includes = slices.Clone(q.includes)
	c.fields = slices.Clone(q.fields)
	c.configure = slices.Clone(q.configure)

	return &c
}

// AllowedFilters names the filters a request may give, as filter[name]=value.
// A filter given again replaces the earlier one of the same name.
func (q *Query[T]) AllowedFilters(filters ...Filter) *Query[T] {
	c := q.clone()
	for _, f := range filters {
		c.filters = slices.DeleteFunc(c.filters, func(other Filter) bool { return other.name == f.name })
		c.filters = append(c.filters, f)
	}

	return c
}

// AllowedSorts names the columns a request may sort by, as sort=name for
// ascending order and sort=-name for descending order.
func (q *Query[T]) AllowedSorts(columns ...string) *Query[T] {
	sorts := make([]Sort, len(columns))
	for i, column := range columns {
		column = strings.TrimPrefix(column, "-")
		sorts[i] = SortColumn(column, column)
	}

	return q.AllowedSortsOf(sorts...)
}

// AllowedSortsOf names sorts with public names or callbacks of their own,
// built with [SortColumn] and [SortCallback].
func (q *Query[T]) AllowedSortsOf(sorts ...Sort) *Query[T] {
	c := q.clone()
	for _, s := range sorts {
		c.sorts = slices.DeleteFunc(c.sorts, func(other Sort) bool { return other.name == s.name })
		c.sorts = append(c.sorts, s)
	}

	return c
}

// DefaultSort sorts the query when the request gives no sort, as in
// DefaultSort("-created_at", "id"). A name that isn't an allowed sort orders
// by the column of that name.
func (q *Query[T]) DefaultSort(sorts ...string) *Query[T] {
	c := q.clone()
	c.defaultSorts = slices.Clone(sorts)

	return c
}

// AllowedIncludes names the relationships a request may load, as
// include=customer,items. A dotted path such as items.product also allows
// each relationship on its way, here items.
func (q *Query[T]) AllowedIncludes(relations ...string) *Query[T] {
	var includes []Include
	for _, relation := range relations {
		segments := strings.Split(relation, ".")
		for i := range segments {
			path := strings.Join(segments[:i+1], ".")
			includes = append(includes, IncludeRelation(path, path))
		}
	}

	return q.AllowedIncludesOf(includes...)
}

// AllowedIncludesOf names includes with public names, counts, or callbacks
// of their own, built with [IncludeRelation], [IncludeCount],
// [IncludeExists], and [IncludeCallback].
func (q *Query[T]) AllowedIncludesOf(includes ...Include) *Query[T] {
	c := q.clone()
	for _, include := range includes {
		c.includes = slices.DeleteFunc(c.includes, func(other Include) bool { return other.name == include.name })
		c.includes = append(c.includes, include)
	}

	return c
}

// AllowedFields names the fields a request may ask for in a sparse
// fieldset. Name the queried model's fields by their JSON keys, such as
// total, and a related model's fields by the relationship's path, such as
// customer.name. A name ending in .* allows every field of a relationship:
//
//	AllowedFields("id", "status", "total", "customer.name", "items.*")
//
// A request then asks for fields as fields[orders]=status,total (naming the
// model's table) or fields=status,total, and fields[customer]=name. Model
// queries read every column, so fieldsets apply to the JSON that
// [Query.JSON] writes: each model keeps its key and the keys of its
// includes beside the fields the request asks for.
func (q *Query[T]) AllowedFields(fields ...string) *Query[T] {
	c := q.clone()
	c.fields = append(c.fields, fields...)

	return c
}

// Key sets the JSON key of every model's primary key, which sparse
// fieldsets always keep. It is id unless set.
func (q *Query[T]) Key(key string) *Query[T] {
	c := q.clone()
	c.key = key

	return c
}

// Configure changes the settings for this query alone, such as letting one
// endpoint ignore filters it doesn't know:
//
//	q.Configure(func(cfg *querybuilder.Config) { cfg.IgnoreInvalidFilters = true })
func (q *Query[T]) Configure(configure func(cfg *Config)) *Query[T] {
	c := q.clone()
	c.configure = append(c.configure, configure)

	return c
}

// config returns the settings the query runs with.
func (q *Query[T]) config() (Config, error) {
	cfg := configFrom(q.ctx)
	if len(q.configure) == 0 {
		return cfg, nil
	}
	for _, change := range q.configure {
		change(&cfg)
	}

	return cfg, cfg.Validate()
}

// Build returns the model query with every filter, include, and sort the
// request asks for, ready for clauses of your own or a method that runs it.
// A parameter the query doesn't allow returns an [*InvalidQueryError].
func (q *Query[T]) Build() (*model.Builder[T], error) {
	b, _, err := q.build()

	return b, err
}

// build returns the model query and the projection of the request's
// sparse fieldsets, or nil when it gives none.
func (q *Query[T]) build() (*model.Builder[T], *projection, error) {
	cfg, err := q.config()
	if err != nil {
		return nil, nil, err
	}
	in, err := parseInput(q.values, cfg)
	if err != nil {
		return nil, nil, err
	}

	b, err := q.applyFilters(q.base, in, cfg)
	if err != nil {
		return nil, nil, err
	}
	includes, err := q.requestedIncludes(in, cfg)
	if err != nil {
		return nil, nil, err
	}
	b = applyIncludes(b, includes)
	if b, err = q.applySorts(b, in, cfg); err != nil {
		return nil, nil, err
	}

	sets, err := fieldsets(in.fields, q.fields, tableName[T](), cfg.IgnoreInvalidFields)
	if err != nil {
		return nil, nil, err
	}

	return b, newProjection(sets, includes, q.key), nil
}

// applyFilters adds the request's filters, and the defaults of the filters
// it doesn't give, to b.
func (q *Query[T]) applyFilters(b *model.Builder[T], in input, cfg Config) (*model.Builder[T], error) {
	allowed := make([]string, len(q.filters))
	for i, f := range q.filters {
		allowed[i] = f.name
	}
	var unknown []string
	for _, name := range in.names {
		if !slices.Contains(allowed, name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 && !cfg.IgnoreInvalidFilters {
		return nil, notAllowed(PartFilter, "filter", unknown, allowed)
	}

	for _, f := range q.filters {
		inputs, given := in.filters[f.name]
		if !given {
			if f.defaults == nil {
				continue
			}
			inputs = []filterInput{{values: f.defaults}}
		}
		for _, input := range inputs {
			filtered, err := applyFilter(b, f, input, cfg.Delimiter)
			if err != nil {
				if cfg.IgnoreInvalidFilters && isInvalidQuery(err) {
					continue
				}
				return nil, err
			}
			b = filtered
		}
	}

	return b, nil
}

// requestedIncludes returns the allowed includes the request names.
func (q *Query[T]) requestedIncludes(in input, cfg Config) ([]Include, error) {
	var requested []Include
	var unknown []string
	for _, name := range in.includes {
		i := slices.IndexFunc(q.includes, func(include Include) bool { return include.name == name })
		if i < 0 {
			unknown = append(unknown, name)
			continue
		}
		requested = append(requested, q.includes[i])
	}
	if len(unknown) > 0 && !cfg.IgnoreInvalidIncludes {
		return nil, notAllowed(PartInclude, "include", unknown, q.includeNames())
	}

	return requested, nil
}

func (q *Query[T]) includeNames() []string {
	names := make([]string, len(q.includes))
	for i, include := range q.includes {
		names[i] = include.name
	}

	return names
}

// applySorts orders b by the request's sorts, or by the default sorts when
// it gives none that are allowed.
func (q *Query[T]) applySorts(b *model.Builder[T], in input, cfg Config) (*model.Builder[T], error) {
	type sorting struct {
		sort       Sort
		descending bool
	}

	var sorts []sorting
	var unknown []string
	for _, requested := range in.sorts {
		name, descending := strings.CutPrefix(requested, "-")
		i := slices.IndexFunc(q.sorts, func(s Sort) bool { return s.name == name })
		if i < 0 {
			unknown = append(unknown, name)
			continue
		}
		sorts = append(sorts, sorting{q.sorts[i], descending})
	}
	if len(unknown) > 0 && !cfg.IgnoreInvalidSorts {
		allowed := make([]string, len(q.sorts))
		for i, s := range q.sorts {
			allowed[i] = s.name
		}
		return nil, notAllowed(PartSort, "sort", unknown, allowed)
	}

	if len(sorts) == 0 {
		for _, fallback := range q.defaultSorts {
			name, descending := strings.CutPrefix(fallback, "-")
			s := SortColumn(name, name)
			if i := slices.IndexFunc(q.sorts, func(s Sort) bool { return s.name == name }); i >= 0 {
				s = q.sorts[i]
			}
			sorts = append(sorts, sorting{s, descending})
		}
	}

	for _, s := range sorts {
		b = applySort(b, s.sort, s.descending)
	}

	return b, nil
}

// Get runs the query and returns every matching model.
func (q *Query[T]) Get(ctx context.Context) ([]T, error) {
	b, err := q.Build()
	if err != nil {
		return nil, err
	}

	return b.Get(ctx)
}

// First runs the query and returns the first matching model, or a
// *db.NotFoundError when none matches.
func (q *Query[T]) First(ctx context.Context) (T, error) {
	b, err := q.Build()
	if err != nil {
		var zero T
		return zero, err
	}

	return b.First(ctx)
}

// Count runs the query's filters and returns how many models match.
func (q *Query[T]) Count(ctx context.Context) (int, error) {
	b, err := q.Build()
	if err != nil {
		return 0, err
	}

	return b.Count(ctx)
}

// Paginate runs the query for the page that r asks for, with the page size
// from per_page (or Config.DefaultPerPage), lowered to Config.MaxPerPage.
// The page links keep the request's query string, so its filters and sorts
// carry over to other pages.
func (q *Query[T]) Paginate(r *web.Request) (*pagination.Paginator[T], error) {
	b, page, err := q.paged(r)
	if err != nil {
		return nil, err
	}
	paginator, err := b.Paginate(r, page)
	if err != nil {
		return nil, err
	}

	return paginator.WithQueryString(), nil
}

// SimplePaginate is [Query.Paginate] without the count query, for pages
// with only previous and next links.
func (q *Query[T]) SimplePaginate(r *web.Request) (*pagination.SimplePaginator[T], error) {
	b, page, err := q.paged(r)
	if err != nil {
		return nil, err
	}
	paginator, err := b.SimplePaginate(r, page)
	if err != nil {
		return nil, err
	}

	return paginator.WithQueryString(), nil
}

// CursorPaginate is [Query.Paginate] with cursor pagination, reading the
// cursor from Config.PageParam (or the framework's cursor parameter when
// that is page). Give the query a default sort that ends with a unique
// column, such as DefaultSort("-created_at", "-id").
func (q *Query[T]) CursorPaginate(r *web.Request) (*pagination.CursorPaginator[T], error) {
	b, page, err := q.paged(r)
	if err != nil {
		return nil, err
	}
	paginator, err := b.CursorPaginate(r, page)
	if err != nil {
		return nil, err
	}

	return paginator.WithQueryString(), nil
}

// paged returns the built query and the page r asks for.
func (q *Query[T]) paged(r *web.Request) (*model.Builder[T], pagination.Page, error) {
	b, err := q.Build()
	if err != nil {
		return nil, pagination.Page{}, err
	}
	cfg, err := q.config()
	if err != nil {
		return nil, pagination.Page{}, err
	}

	size := cfg.DefaultPerPage
	if raw := strings.TrimSpace(r.URL.Query().Get(cfg.PerPageParam)); raw != "" {
		n, err := strconv.Atoi(raw)
		switch {
		case err == nil && n >= 1:
			size = min(n, cfg.MaxPerPage)
		case !cfg.IgnoreInvalidPagination:
			return nil, pagination.Page{}, invalid(PartPagination, "The page size `%s` isn't valid: give %s a whole number from 1 to %d.", raw, cfg.PerPageParam, cfg.MaxPerPage)
		}
	}

	if cfg.PageParam == "page" {
		return b, r.Page(size), nil
	}

	return b, r.PageNamed(cfg.PageParam, size), nil
}

// JSON returns a JSON response of v, a model, a slice of models, or a
// paginator from this query, keeping only the fields of the request's
// sparse fieldsets. Without fieldsets, it is web.JSON(v). An invalid
// fieldset responds with a 400.
func (q *Query[T]) JSON(v any) *web.Response {
	res := web.JSON(v)
	_, p, err := q.build()
	if err != nil {
		return web.Fail(err)
	}
	if p == nil || len(res.Body) == 0 {
		// An empty body is a value web.JSON couldn't encode, and res
		// already carries the error.
		return res
	}

	body, err := wrap(p, v).apply(res.Body)
	if err != nil {
		return web.Fail(fmt.Errorf("querybuilder: applying sparse fieldsets: %w", err))
	}
	res.Body = body

	return res
}

// Project returns v as JSON, encoded as web.JSON encodes it, keeping only
// the fields of the request's sparse fieldsets. Use it when the models are
// part of a larger response.
func (q *Query[T]) Project(v any) ([]byte, error) {
	res := web.JSON(v)
	if len(res.Body) == 0 {
		return nil, fmt.Errorf("querybuilder: %T can't be encoded as JSON", v)
	}
	_, p, err := q.build()
	if err != nil || p == nil {
		return res.Body, err
	}

	return wrap(p, v).apply(res.Body)
}

// wrap projects a paginator's data rather than the paginator itself.
func wrap(p *projection, v any) *projection {
	if _, ok := v.(interface{ HasMorePages() bool }); ok {
		return &projection{children: map[string]*projection{"data": p}}
	}

	return p
}

// isInvalidQuery reports whether err is about the request's parameters
// rather than the application.
func isInvalidQuery(err error) bool {
	var invalid *InvalidQueryError

	return errors.As(err, &invalid)
}

// tableName returns T's table, as the model package names it: TableName()
// when T has the method, and its name in snake case, made plural, otherwise.
func tableName[T any]() string {
	t := reflect.TypeFor[T]()
	if named, ok := reflect.New(t).Interface().(interface{ TableName() string }); ok {
		return named.TableName()
	}

	return db.TableName(t.Name())
}

// modelName returns T's name for messages.
func modelName[T any]() string {
	return reflect.TypeFor[T]().String()
}
