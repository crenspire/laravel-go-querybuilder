# Query Builder

<!-- crenspire:header -->
[![Go Reference](https://pkg.go.dev/badge/github.com/crenspire/laravel-go-querybuilder.svg)](https://pkg.go.dev/github.com/crenspire/laravel-go-querybuilder) ![Laravel Go 0.3](https://img.shields.io/badge/Laravel%20Go-0.3-ff2d20) ![Go 1.27+](https://img.shields.io/badge/go-1.27%2B-00add8) [![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Also available for Laravel Rust: [crenspire/laravel-rust-querybuilder](https://github.com/crenspire/laravel-rust-querybuilder).

<!-- crenspire:docs -->
**Documentation:** [crenspire.github.io/laravel-go-querybuilder](https://crenspire.github.io/laravel-go-querybuilder/)

Build model queries from a request's query string with [Laravel Go](https://laravel.com/go), in the spirit of `spatie/laravel-query-builder`.

> [!NOTE]
> Laravel Go is in beta (0.x). This package targets `go.laravel.com` v0.3 and may need changes when the framework releases breaking changes.

- [Installation](#installation)
- [Configuration](#configuration)
- [Basic usage](#basic-usage)
- [Filtering](#filtering)
- [Sorting](#sorting)
- [Including relationships](#including-relationships)
- [Sparse fieldsets](#sparse-fieldsets)
- [Pagination](#pagination)
- [Errors](#errors)
- [Testing](#testing)
- [Roadmap](#roadmap)

## Installation

```shell
go get github.com/crenspire/laravel-go-querybuilder
```

The package works without being installed, using its default settings. To read the settings from your environment, list it in `bootstrap/app.go`:

```go
import "github.com/crenspire/laravel-go-querybuilder"

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{querybuilder.New()},
		// ...
	}
}
```

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `QUERYBUILDER_FILTER_PARAM` | `filter` | Parameter that holds filters: `filter[status]=paid` |
| `QUERYBUILDER_SORT_PARAM` | `sort` | Parameter that holds sorts: `sort=-created_at,name` |
| `QUERYBUILDER_INCLUDE_PARAM` | `include` | Parameter that names relationships: `include=customer,items` |
| `QUERYBUILDER_FIELDS_PARAM` | `fields` | Parameter that holds sparse fieldsets: `fields[orders]=id,total` |
| `QUERYBUILDER_PAGE_PARAM` | `page` | Parameter that holds the page number (or cursor) |
| `QUERYBUILDER_PER_PAGE_PARAM` | `per_page` | Parameter that holds the page size |
| `QUERYBUILDER_DEFAULT_PER_PAGE` | `15` | Page size when the request gives none |
| `QUERYBUILDER_MAX_PER_PAGE` | `100` | Largest page size; larger sizes are lowered to it |
| `QUERYBUILDER_DELIMITER` | `,` | Separates list values |
| `QUERYBUILDER_IGNORE_INVALID_FILTERS` | `false` | Skip unknown or invalid filters instead of responding with a 400 |
| `QUERYBUILDER_IGNORE_INVALID_SORTS` | `false` | Skip unknown sorts |
| `QUERYBUILDER_IGNORE_INVALID_INCLUDES` | `false` | Skip unknown includes |
| `QUERYBUILDER_IGNORE_INVALID_FIELDS` | `false` | Skip unknown fields |
| `QUERYBUILDER_IGNORE_INVALID_PAGINATION` | `false` | Use the default page size when `per_page` isn't a positive whole number |

You may also change settings in code, for every query or for one:

```go
querybuilder.New(func(cfg *querybuilder.Config) {
	cfg.MaxPerPage = 50
})

querybuilder.For[models.Order](r).Configure(func(cfg *querybuilder.Config) {
	cfg.IgnoreInvalidFilters = true
})
```

## Basic usage

Start with `querybuilder.For`, name everything a request may ask for, and run the query:

```go
func Index(r *web.Request) *web.Response {
	q := querybuilder.For[models.Order](r).
		AllowedFilters(
			querybuilder.Exact("status"),
			querybuilder.Partial("customer_name"),
			querybuilder.Operator("total").Parse(querybuilder.ParseInt),
		).
		AllowedSorts("created_at", "total").
		DefaultSort("-created_at").
		AllowedIncludes("customer", "items").
		AllowedFields("id", "status", "total", "customer.name")

	orders, err := q.Paginate(r)
	if err != nil {
		return web.Fail(err)
	}

	return q.JSON(orders)
}
```

```
GET /api/orders?filter[status]=paid,shipped&filter[total][gte]=100&sort=-total&include=customer&per_page=50
```

Column names only ever come from your allow-lists. Every value from the request is a bound parameter.

To start from a query of your own, such as the signed-in user's orders, use `ForQuery`. `Build` returns the model query without running it, and `Get`, `First`, `Count`, `Paginate`, `SimplePaginate`, and `CursorPaginate` run it:

```go
mine := model.Query[models.Order]().WhereEq("user_id", user.ID)

orders, err := querybuilder.ForQuery(r, mine).AllowedSorts("total").Get(r)
```

Outside a request, such as in a command or a test, use `ForValues(ctx, url.Values{...})`.

## Filtering

| Filter | Request | Query |
| --- | --- | --- |
| `Exact("status")` | `filter[status]=paid` | `status = 'paid'` |
| | `filter[status]=paid,shipped` | `status in ('paid', 'shipped')` |
| `Partial("name")` | `filter[name]=ada` | `name` contains `ada`, ignoring case |
| `Operator("total")` | `filter[total][gte]=100&filter[total][lt]=500` | `total >= 100 and total < 500` |
| | `filter[total][between]=10,20` | `total between 10 and 20` |
| `Scope("published", models.Published)` | `filter[published]=true` | applies the model scope |
| `Callback("search", fn)` | `filter[search]=...` | your function |

The operators are `eq` (the default), `ne`, `gt`, `gte`, `lt`, `lte`, and `between`. Narrow them with `.Operators(querybuilder.OpGte, querybuilder.OpLte)`.

Every filter takes an optional column, and a dotted column filters through a relationship:

```go
querybuilder.Exact("email", "customer.email") // orders whose customer has the email
querybuilder.Partial("customer", "customer.name")
```

Filters have options:

```go
querybuilder.Exact("status").Default("pending")     // used when the request gives no status
querybuilder.Exact("status").Ignore("all")          // filter[status]=all filters nothing
querybuilder.Exact("shipped_at").Nullable()         // filter[shipped_at]=null is "is null"
querybuilder.Operator("total").Parse(querybuilder.ParseInt) // compare as numbers, 400 for "lots"
querybuilder.Exact("tag").Whole()                   // don't split the value on commas
```

`Exact` compares `true` and `false` as booleans. `ParseInt`, `ParseFloat`, `ParseBool`, and `ParseTime(layout)` read values into types, and any `func(string) (any, error)` will do.

A callback receives the query and a `querybuilder.Value` with the operator, the raw value, and its items. An error it returns responds with a 400:

```go
querybuilder.Callback("near", func(q *model.Builder[models.Store], v querybuilder.Value) (*model.Builder[models.Store], error) {
	km, err := v.Float()
	if err != nil {
		return nil, err
	}
	return q.WhereRaw("distance_km(lat, lng) < ?", km), nil
}).Operators("lt")
```

## Sorting

`sort=-total,created_at` sorts by `total` descending, then `created_at`. Give a column a public name with `SortColumn`, or sort with a function of your own:

```go
q.AllowedSorts("total", "created_at").
	AllowedSortsOf(
		querybuilder.SortColumn("newest", "created_at"),
		querybuilder.SortCallback("comments", func(q *model.Builder[models.Post], descending bool) *model.Builder[models.Post] {
			if descending {
				return q.OrderByCountDesc("comments")
			}
			return q.OrderByCount("comments")
		}),
	).
	DefaultSort("-created_at", "id")
```

## Including relationships

`include=customer,items.product` eager-loads relationships with the framework's `With`. Allowing `items.product` also allows `items`. Counts, existence, and constrained loads need a name of their own:

```go
q.AllowedIncludes("customer", "items.product").
	AllowedIncludesOf(
		querybuilder.IncludeRelation("buyer", "customer"),
		querybuilder.IncludeCount("itemsCount", "items"), // needs ItemsCount *int `model:"count"`
		querybuilder.IncludeExists("hasItems", "items").Keys("has_items"),
	)
```

## Sparse fieldsets

`fields[orders]=status,total` (naming the model's table, or `fields=status,total`) and `fields[customer]=name` (naming the relationship) keep only those fields. Allow them with `AllowedFields`, naming related fields by relationship, and `customer.*` for all of them.

Model queries in Laravel Go always read every column, so fieldsets apply to the response: return it with `q.JSON(v)`, or get the bytes with `q.Project(v)`. Every model keeps its `id` (change it with `Key`) and the keys of the requested includes. Field names are JSON keys, which match column names when your `json` tags follow the columns.

## Pagination

`Paginate`, `SimplePaginate`, and `CursorPaginate` read the page from `page` and its size from `per_page`, lower it to `QUERYBUILDER_MAX_PER_PAGE`, and keep the query string in page links.

## Errors

A parameter that isn't allowed fails with a `*querybuilder.InvalidQueryError`, which responds with a `400`:

```json
{"message": "Requested filter(s) `colour` are not allowed. Allowed filter(s) are `status, total`."}
```

Its `Part`, `Unknown`, and `Allowed` fields tell you what was wrong. A typo in your own allow-lists, such as a column the model doesn't have, panics when the query is built, as the framework's model queries do.

## Testing

```shell
go test ./...
```

The tests use an in-memory SQLite database, so they need no services.

## Roadmap

- `BeginsWith` and `EndsWith` filters (the framework's `WhereLike` has no escape clause yet)
- Selecting only the requested columns in SQL once model queries support projections
- `append`-style computed attributes
- Filters on morph-to relationships

## More packages

This package is one of crenspire's community packages for Laravel Go. See them all at [github.com/crenspire](https://github.com/crenspire).

## License

MIT
