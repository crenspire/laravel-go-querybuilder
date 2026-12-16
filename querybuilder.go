// Package querybuilder builds model queries from a request's query string,
// in the spirit of spatie/laravel-query-builder.
//
// Every filter, sort, include, and field a client may ask for is named in an
// allow-list, so column names never come from the request:
//
//	func Index(r *web.Request) *web.Response {
//		q := querybuilder.For[models.Order](r).
//			AllowedFilters(
//				querybuilder.Exact("status"),
//				querybuilder.Partial("customer_name"),
//				querybuilder.Operator("total").Parse(querybuilder.ParseInt),
//			).
//			AllowedSorts("created_at", "total").
//			DefaultSort("-created_at").
//			AllowedIncludes("customer", "items")
//
//		orders, err := q.Paginate(r)
//		if err != nil {
//			return web.Fail(err)
//		}
//
//		return q.JSON(orders)
//	}
//
// The handler above answers requests such as
// /orders?filter[status]=paid,shipped&filter[total][gte]=100&sort=-total&include=customer&per_page=50.
// A parameter that isn't allowed fails with an [*InvalidQueryError], which
// responds with a 400 listing the allowed values.
//
// Installing the package is optional: without it, queries use [DefaultConfig].
// Install it to read the settings from the environment:
//
//	Packages: []laravel.Package{querybuilder.New()},
package querybuilder

import (
	"context"
	"fmt"

	laravel "go.laravel.com"
)

// Config is the package's settings. Each field names the environment
// variable that sets it in [QueryBuilder.Register].
type Config struct {
	// FilterParam is the query parameter that holds filters, as in
	// filter[status]=paid. QUERYBUILDER_FILTER_PARAM sets it, and it is
	// "filter" unless set.
	FilterParam string
	// SortParam is the query parameter that holds sorts, as in
	// sort=-created_at,name. QUERYBUILDER_SORT_PARAM sets it, and it is
	// "sort" unless set.
	SortParam string
	// IncludeParam is the query parameter that names relationships to load,
	// as in include=customer,items. QUERYBUILDER_INCLUDE_PARAM sets it, and
	// it is "include" unless set.
	IncludeParam string
	// FieldsParam is the query parameter that holds sparse fieldsets, as in
	// fields[orders]=id,total. QUERYBUILDER_FIELDS_PARAM sets it, and it is
	// "fields" unless set.
	FieldsParam string
	// PageParam is the query parameter that holds the page number (or the
	// cursor, for CursorPaginate). QUERYBUILDER_PAGE_PARAM sets it, and it is
	// "page" unless set.
	PageParam string
	// PerPageParam is the query parameter that holds the page size.
	// QUERYBUILDER_PER_PAGE_PARAM sets it, and it is "per_page" unless set.
	PerPageParam string
	// DefaultPerPage is the page size when the request doesn't give one.
	// QUERYBUILDER_DEFAULT_PER_PAGE sets it, and it is 15 unless set.
	DefaultPerPage int
	// MaxPerPage is the largest page size a request may ask for. Larger
	// sizes are lowered to it. QUERYBUILDER_MAX_PER_PAGE sets it, and it is
	// 100 unless set.
	MaxPerPage int
	// Delimiter separates the values of a list, as in
	// filter[status]=paid,shipped and sort=-total,name.
	// QUERYBUILDER_DELIMITER sets it, and it is "," unless set.
	Delimiter string
	// IgnoreInvalidFilters skips filters that aren't allowed or have invalid
	// values instead of failing with a 400.
	// QUERYBUILDER_IGNORE_INVALID_FILTERS sets it, and it is off unless set.
	IgnoreInvalidFilters bool
	// IgnoreInvalidSorts skips sorts that aren't allowed instead of failing
	// with a 400. QUERYBUILDER_IGNORE_INVALID_SORTS sets it, and it is off
	// unless set.
	IgnoreInvalidSorts bool
	// IgnoreInvalidIncludes skips includes that aren't allowed instead of
	// failing with a 400. QUERYBUILDER_IGNORE_INVALID_INCLUDES sets it, and it
	// is off unless set.
	IgnoreInvalidIncludes bool
	// IgnoreInvalidFields skips fields that aren't allowed instead of failing
	// with a 400. QUERYBUILDER_IGNORE_INVALID_FIELDS sets it, and it is off
	// unless set.
	IgnoreInvalidFields bool
	// IgnoreInvalidPagination uses DefaultPerPage when per_page isn't a
	// positive whole number instead of failing with a 400.
	// QUERYBUILDER_IGNORE_INVALID_PAGINATION sets it, and it is off unless
	// set.
	IgnoreInvalidPagination bool
}

// DefaultConfig returns the settings the package uses when nothing in the
// environment or in code changes them.
func DefaultConfig() Config {
	return Config{
		FilterParam:    "filter",
		SortParam:      "sort",
		IncludeParam:   "include",
		FieldsParam:    "fields",
		PageParam:      "page",
		PerPageParam:   "per_page",
		DefaultPerPage: 15,
		MaxPerPage:     100,
		Delimiter:      ",",
	}
}

// Validate reports the first setting that can't work, such as two features
// sharing one query parameter.
func (cfg Config) Validate() error {
	params := []struct{ name, env, value string }{
		{"FilterParam", "QUERYBUILDER_FILTER_PARAM", cfg.FilterParam},
		{"SortParam", "QUERYBUILDER_SORT_PARAM", cfg.SortParam},
		{"IncludeParam", "QUERYBUILDER_INCLUDE_PARAM", cfg.IncludeParam},
		{"FieldsParam", "QUERYBUILDER_FIELDS_PARAM", cfg.FieldsParam},
		{"PageParam", "QUERYBUILDER_PAGE_PARAM", cfg.PageParam},
		{"PerPageParam", "QUERYBUILDER_PER_PAGE_PARAM", cfg.PerPageParam},
	}
	seen := map[string]string{}
	for _, p := range params {
		if p.value == "" {
			return fmt.Errorf("querybuilder: %s is empty: set %s to a query parameter name", p.name, p.env)
		}
		if other, ok := seen[p.value]; ok {
			return fmt.Errorf("querybuilder: %s and %s both read the query parameter %q: give each its own name", other, p.name, p.value)
		}
		seen[p.value] = p.name
	}
	if cfg.DefaultPerPage < 1 {
		return fmt.Errorf("querybuilder: the default page size is %d, but it must be at least 1: set QUERYBUILDER_DEFAULT_PER_PAGE", cfg.DefaultPerPage)
	}
	if cfg.MaxPerPage < cfg.DefaultPerPage {
		return fmt.Errorf("querybuilder: the largest page size (%d) is below the default page size (%d): set QUERYBUILDER_MAX_PER_PAGE", cfg.MaxPerPage, cfg.DefaultPerPage)
	}
	if cfg.Delimiter == "" {
		return fmt.Errorf("querybuilder: the list delimiter is empty: set QUERYBUILDER_DELIMITER, for example to a comma")
	}

	return nil
}

// QueryBuilder is the package. Installing it with laravel.Options.Packages
// reads its settings from the environment.
type QueryBuilder struct {
	configure []func(cfg *Config)
	cfg       Config
}

// New returns the package. Each configure function changes the settings that
// the package read from the environment:
//
//	querybuilder.New(func(cfg *querybuilder.Config) {
//		cfg.MaxPerPage = 50
//	})
func New(configure ...func(cfg *Config)) *QueryBuilder {
	return &QueryBuilder{configure: configure, cfg: DefaultConfig()}
}

// Register installs the package in an application.
func (p *QueryBuilder) Register(app *laravel.Registrar) error {
	env := app.Env()
	d := DefaultConfig()
	cfg := Config{
		FilterParam:             env.String("QUERYBUILDER_FILTER_PARAM", d.FilterParam),
		SortParam:               env.String("QUERYBUILDER_SORT_PARAM", d.SortParam),
		IncludeParam:            env.String("QUERYBUILDER_INCLUDE_PARAM", d.IncludeParam),
		FieldsParam:             env.String("QUERYBUILDER_FIELDS_PARAM", d.FieldsParam),
		PageParam:               env.String("QUERYBUILDER_PAGE_PARAM", d.PageParam),
		PerPageParam:            env.String("QUERYBUILDER_PER_PAGE_PARAM", d.PerPageParam),
		DefaultPerPage:          env.Int("QUERYBUILDER_DEFAULT_PER_PAGE", d.DefaultPerPage),
		MaxPerPage:              env.Int("QUERYBUILDER_MAX_PER_PAGE", d.MaxPerPage),
		Delimiter:               env.String("QUERYBUILDER_DELIMITER", d.Delimiter),
		IgnoreInvalidFilters:    env.Bool("QUERYBUILDER_IGNORE_INVALID_FILTERS", false),
		IgnoreInvalidSorts:      env.Bool("QUERYBUILDER_IGNORE_INVALID_SORTS", false),
		IgnoreInvalidIncludes:   env.Bool("QUERYBUILDER_IGNORE_INVALID_INCLUDES", false),
		IgnoreInvalidFields:     env.Bool("QUERYBUILDER_IGNORE_INVALID_FIELDS", false),
		IgnoreInvalidPagination: env.Bool("QUERYBUILDER_IGNORE_INVALID_PAGINATION", false),
	}
	for _, change := range p.configure {
		change(&cfg)
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	p.cfg = cfg

	app.Services(p)

	return nil
}

// Config returns the settings the package registered with.
func (p *QueryBuilder) Config() Config {
	return p.cfg
}

// From returns the QueryBuilder that ctx's application installed. It panics
// if the application didn't list the package in laravel.Options.Packages.
func From(ctx context.Context) *QueryBuilder {
	return laravel.ServicesOf[*QueryBuilder](ctx)
}

// configFrom returns the installed package's settings, or [DefaultConfig]
// when ctx's application didn't install the package.
func configFrom(ctx context.Context) (cfg Config) {
	defer func() {
		// laravel.ServicesOf panics when the package isn't installed, or
		// when ctx carries no application.
		if recover() != nil {
			cfg = DefaultConfig()
		}
	}()

	return From(ctx).Config()
}
