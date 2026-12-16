package querybuilder

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Op is a comparison a request may ask an [Operator] filter for, as the
// second bracket of filter[total][gte]=100.
type Op string

const (
	// OpEq keeps rows whose column equals the value, or one of a list of
	// values. A filter without an operator compares with OpEq.
	OpEq Op = "eq"
	// OpNe keeps rows whose column differs from the value, or from every
	// value of a list.
	OpNe Op = "ne"
	// OpGt keeps rows whose column is greater than the value.
	OpGt Op = "gt"
	// OpGte keeps rows whose column is greater than or equal to the value.
	OpGte Op = "gte"
	// OpLt keeps rows whose column is less than the value.
	OpLt Op = "lt"
	// OpLte keeps rows whose column is less than or equal to the value.
	OpLte Op = "lte"
	// OpBetween keeps rows whose column is between two values, inclusive, as
	// in filter[total][between]=10,20.
	OpBetween Op = "between"
)

// comparisons maps the operators that compare with one value to SQL.
var comparisons = map[Op]string{OpGt: ">", OpGte: ">=", OpLt: "<", OpLte: "<="}

// allOps is every built-in operator, which an Operator filter allows unless
// told otherwise.
var allOps = []Op{OpEq, OpNe, OpGt, OpGte, OpLt, OpLte, OpBetween}

type filterKind uint8

const (
	exactFilter filterKind = iota
	partialFilter
	operatorFilter
	scopeFilter
	callbackFilter
)

// Filter is a filter a query allows, built with [Exact], [Partial],
// [Operator], [Scope], or [Callback]. Its methods return a changed copy:
//
//	querybuilder.Exact("status").Default("pending").Ignore("all")
type Filter struct {
	name     string
	column   string
	kind     filterKind
	defaults []string
	nullable bool
	ignored  []string
	ops      []Op
	parse    func(string) (any, error)
	whole    bool
	// callback is a func(*model.Builder[T]) *model.Builder[T] for a scope
	// filter, and a func(*model.Builder[T], Value) (*model.Builder[T], error)
	// for a callback filter. The query checks T when it applies the filter.
	callback any
}

// Exact allows filter[name]=value, keeping rows whose column equals the
// value. A list such as filter[status]=paid,shipped keeps rows that equal any
// of them. The column is name unless you pass another. The values true and
// false compare as booleans; call [Filter.Parse] to read values another way.
//
// A column of a relationship, such as customer.email, keeps rows that have a
// related row with that value.
func Exact(name string, column ...string) Filter {
	return Filter{name: name, column: columnOf(name, column), kind: exactFilter}
}

// Partial allows filter[name]=text, keeping rows whose column contains the
// text, ignoring case. The text's % and _ match themselves. A list keeps rows
// that contain any of the texts. The column is name unless you pass another.
//
// A column of a relationship, such as customer.name, keeps rows that have a
// related row containing the text. There, % and _ in the text match any
// characters, and PostgreSQL compares case.
func Partial(name string, column ...string) Filter {
	return Filter{name: name, column: columnOf(name, column), kind: partialFilter}
}

// Operator allows filter[name][op]=value for each [Op], so a request may ask
// for ranges such as filter[total][gte]=10&filter[total][lte]=100. A filter
// without an operator compares with [OpEq]. The column is name unless you
// pass another, and it must be a column of the model itself. Values are
// compared as text unless you call [Filter.Parse]:
//
//	querybuilder.Operator("total").Parse(querybuilder.ParseInt)
func Operator(name string, column ...string) Filter {
	c := columnOf(name, column)
	if strings.Contains(c, ".") {
		panic(fmt.Sprintf("querybuilder: Operator filter %q compares the model's own columns, but %q is a relationship's column: use Callback with WhereRelation", name, c))
	}

	return Filter{name: name, column: c, kind: operatorFilter, ops: allOps}
}

func columnOf(name string, column []string) string {
	switch len(column) {
	case 0:
		return name
	case 1:
		return column[0]
	default:
		panic(fmt.Sprintf("querybuilder: filter %q takes at most one column", name))
	}
}

// Default gives the filter values to use when the request doesn't name the
// filter.
func (f Filter) Default(values ...string) Filter {
	f.defaults = slices.Clone(values)

	return f
}

// Nullable lets the value null mean NULL: filter[shipped_at]=null keeps rows
// whose column is NULL, and filter[shipped_at][ne]=null keeps the others.
func (f Filter) Nullable() Filter {
	f.nullable = true

	return f
}

// Ignore skips the given values, so a filter[status]=all from a select box
// filters nothing.
func (f Filter) Ignore(values ...string) Filter {
	f.ignored = append(slices.Clone(f.ignored), values...)

	return f
}

// Operators sets the operators the filter accepts. For an [Operator] filter
// it narrows the built-in ones. For a [Callback] filter it may name
// operators of your own, which the callback reads from [Value.Operator].
func (f Filter) Operators(ops ...Op) Filter {
	f.ops = slices.Clone(ops)

	return f
}

// Parse reads each value with parse before the query compares it, so the
// database receives a typed value. A parse error responds with a 400:
//
//	querybuilder.Operator("total").Parse(querybuilder.ParseInt)
func (f Filter) Parse(parse func(string) (any, error)) Filter {
	f.parse = parse

	return f
}

// Whole keeps the value whole instead of splitting it into a list on the
// delimiter, for values that may contain commas.
func (f Filter) Whole() Filter {
	f.whole = true

	return f
}

// Name returns the name the request gives the filter.
func (f Filter) Name() string {
	return f.name
}

// accepts reports whether the filter takes operator op.
func (f Filter) accepts(op string) bool {
	return slices.Contains(f.ops, Op(op))
}

// items returns the values the filter compares, split on delimiter unless
// the filter is whole, without ignored values.
func (f Filter) items(values []string, delimiter string) []string {
	var items []string
	if f.whole {
		items = trimmed(values)
	} else {
		items = split(values, delimiter)
	}

	return slices.DeleteFunc(items, func(item string) bool { return slices.Contains(f.ignored, item) })
}

// values parses items, taking null out when the filter is nullable.
func (f Filter) values(items []string) (values []any, null bool, err error) {
	for _, item := range items {
		if f.nullable && strings.EqualFold(item, "null") {
			null = true
			continue
		}
		value, err := f.value(item)
		if err != nil {
			return nil, false, invalid(PartFilter, "The filter `%s` has an invalid value `%s`: %v.", f.name, item, err)
		}
		values = append(values, value)
	}

	return values, null, nil
}

// value parses one item: with the filter's parser, or as a boolean for true
// and false and as text otherwise.
func (f Filter) value(item string) (any, error) {
	if f.parse != nil {
		return f.parse(item)
	}
	switch strings.ToLower(item) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}

	return item, nil
}

// Value is what a request gives a [Callback] filter.
type Value struct {
	// Name is the filter's name.
	Name string
	// Operator is the second bracket of filter[name][operator], or "" when
	// the request gives none.
	Operator Op
	// Raw is the value as the request gives it, joined with the delimiter
	// if the request gives it more than once.
	Raw string
	// Items is the value split on the delimiter, trimmed, without empty and
	// ignored items.
	Items []string
}

// String returns the first item, or "" when there is none.
func (v Value) String() string {
	if len(v.Items) == 0 {
		return ""
	}

	return v.Items[0]
}

// Bool reads the first item as a boolean: true, 1, yes, and on, or false,
// 0, no, and off.
func (v Value) Bool() (bool, error) {
	on, err := truthy(v.String())
	if err != nil {
		return false, invalid(PartFilter, "The filter `%s` has an invalid value `%s`: %v.", v.Name, v.String(), err)
	}

	return on, nil
}

// Int reads the first item as a whole number.
func (v Value) Int() (int64, error) {
	n, err := strconv.ParseInt(v.String(), 10, 64)
	if err != nil {
		return 0, invalid(PartFilter, "The filter `%s` has an invalid value `%s`: it isn't a whole number.", v.Name, v.String())
	}

	return n, nil
}

// Float reads the first item as a number.
func (v Value) Float() (float64, error) {
	n, err := strconv.ParseFloat(v.String(), 64)
	if err != nil {
		return 0, invalid(PartFilter, "The filter `%s` has an invalid value `%s`: it isn't a number.", v.Name, v.String())
	}

	return n, nil
}

// truthy reads a boolean the way a query string writes one.
func truthy(text string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	}

	return false, fmt.Errorf("it isn't true or false")
}

// ParseInt reads a value as an int64, for [Filter.Parse].
func ParseInt(text string) (any, error) {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("it isn't a whole number")
	}

	return n, nil
}

// ParseFloat reads a value as a float64, for [Filter.Parse].
func ParseFloat(text string) (any, error) {
	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, fmt.Errorf("it isn't a number")
	}

	return n, nil
}

// ParseBool reads true, 1, yes, and on as true, and false, 0, no, and off as
// false, for [Filter.Parse].
func ParseBool(text string) (any, error) {
	return truthy(text)
}

// ParseTime returns a parser that reads a value as a time.Time in layout,
// such as time.DateOnly or time.RFC3339, for [Filter.Parse].
func ParseTime(layout string) func(string) (any, error) {
	return func(text string) (any, error) {
		t, err := time.Parse(layout, text)
		if err != nil {
			return nil, fmt.Errorf("it isn't a time in the form %s", layout)
		}

		return t, nil
	}
}
