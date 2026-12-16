package querybuilder

import (
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/model"
)

// Scope allows filter[name]=true, applying a model scope when the value is
// true (or 1, yes, on) and nothing when it is false (or 0, no, off). Any
// other value responds with a 400. Pass the scope functions your models
// already have:
//
//	querybuilder.Scope("published", models.Published)
func Scope[T any](name string, scope func(*model.Builder[T]) *model.Builder[T]) Filter {
	return Filter{name: name, kind: scopeFilter, callback: scope}
}

// Callback allows filter[name]=value and filters with a function of your
// own. The function receives the request's [Value] and returns the query.
// An error it returns responds with a 400 unless it has a status code of
// its own:
//
//	querybuilder.Callback("search", func(q *model.Builder[models.Order], v querybuilder.Value) (*model.Builder[models.Order], error) {
//		return q.WhereGroup(func(q *model.Builder[models.Order]) *model.Builder[models.Order] {
//			return q.WhereLike("number", "%"+v.String()+"%", false).OrWhereGroup(func(q *model.Builder[models.Order]) *model.Builder[models.Order] {
//				return q.WhereLike("customer_name", "%"+v.String()+"%", false)
//			})
//		}), nil
//	})
//
// The filter takes no operator unless you name some with [Filter.Operators].
func Callback[T any](name string, filter func(q *model.Builder[T], v Value) (*model.Builder[T], error)) Filter {
	return Filter{name: name, kind: callbackFilter, callback: filter}
}

// applyFilter adds what one filter parameter asks for to b.
func applyFilter[T any](b *model.Builder[T], f Filter, in filterInput, delimiter string) (*model.Builder[T], error) {
	items := f.items(in.values, delimiter)
	if len(items) == 0 {
		return b, nil
	}
	if in.operator != "" && !f.accepts(in.operator) {
		if len(f.ops) == 0 {
			return b, invalid(PartFilter, "The filter `%s` doesn't take an operator, but the request gives it `%s`.", f.name, in.operator)
		}
		return b, invalid(PartFilter, "The filter `%s` doesn't take the operator `%s`. Allowed operator(s) are `%s`.", f.name, in.operator, joinOps(f.ops))
	}

	switch f.kind {
	case exactFilter:
		return exact(b, f, items)
	case partialFilter:
		return partial(b, f, items), nil
	case operatorFilter:
		return compare(b, f, Op(in.operator), items)
	case scopeFilter:
		return scope(b, f, items)
	default:
		return callback(b, f, Value{Name: f.name, Operator: Op(in.operator), Raw: strings.Join(in.values, delimiter), Items: items})
	}
}

// exact keeps rows whose column equals one of items.
func exact[T any](b *model.Builder[T], f Filter, items []string) (*model.Builder[T], error) {
	values, null, err := f.values(items)
	if err != nil {
		return b, err
	}

	if relation, column, ok := relationColumn(f.column); ok {
		var conditions []func(*model.Builder[T]) *model.Builder[T]
		if null {
			values = append(values, nil)
		}
		for _, value := range values {
			conditions = append(conditions, func(q *model.Builder[T]) *model.Builder[T] {
				// Where with a nil value writes "is null".
				return q.WhereRelationEq(relation, column, value)
			})
		}
		return anyOf(b, conditions), nil
	}

	return equals(b, f.column, values, null), nil
}

// equals keeps rows whose column equals one of values, or is NULL when null
// is true.
func equals[T any](b *model.Builder[T], column string, values []any, null bool) *model.Builder[T] {
	var conditions []func(*model.Builder[T]) *model.Builder[T]
	if null {
		conditions = append(conditions, func(q *model.Builder[T]) *model.Builder[T] { return q.WhereNull(column) })
	}
	switch len(values) {
	case 0:
	case 1:
		conditions = append(conditions, func(q *model.Builder[T]) *model.Builder[T] { return q.WhereEq(column, values[0]) })
	default:
		conditions = append(conditions, func(q *model.Builder[T]) *model.Builder[T] { return q.WhereIn(column, values) })
	}

	return anyOf(b, conditions)
}

// partial keeps rows whose column contains one of items.
func partial[T any](b *model.Builder[T], f Filter, items []string) *model.Builder[T] {
	relation, column, related := relationColumn(f.column)
	var conditions []func(*model.Builder[T]) *model.Builder[T]
	for _, item := range items {
		null := f.nullable && strings.EqualFold(item, "null")
		switch {
		case related && null:
			conditions = append(conditions, func(q *model.Builder[T]) *model.Builder[T] {
				return q.WhereRelationEq(relation, column, nil)
			})
		case related:
			conditions = append(conditions, func(q *model.Builder[T]) *model.Builder[T] {
				return q.WhereRelation(relation, column, "like", "%"+item+"%")
			})
		case null:
			conditions = append(conditions, func(q *model.Builder[T]) *model.Builder[T] { return q.WhereNull(f.column) })
		default:
			conditions = append(conditions, func(q *model.Builder[T]) *model.Builder[T] { return q.WhereLike(f.column, "%"+item+"%", false) })
		}
	}

	return anyOf(b, conditions)
}

// compare applies an Operator filter's comparison.
func compare[T any](b *model.Builder[T], f Filter, op Op, items []string) (*model.Builder[T], error) {
	values, null, err := f.values(items)
	if err != nil {
		return b, err
	}

	switch op {
	case "", OpEq:
		return equals(b, f.column, values, null), nil
	case OpNe:
		if null {
			b = b.WhereNotNull(f.column)
		}
		switch len(values) {
		case 0:
			return b, nil
		case 1:
			return b.WhereNe(f.column, values[0]), nil
		default:
			return b.WhereNotIn(f.column, values), nil
		}
	case OpBetween:
		if null || len(values) != 2 {
			return b, invalid(PartFilter, "The filter `%s` takes two values with `between`, such as 10,20, but the request gives `%s`.", f.name, strings.Join(items, ","))
		}
		return b.WhereBetween(f.column, values[0], values[1]), nil
	}

	sql, ok := comparisons[op]
	if !ok {
		// Operators narrows the built-in operators; an operator of your own
		// needs a Callback filter.
		return b, invalid(PartFilter, "The filter `%s` doesn't take the operator `%s`.", f.name, op)
	}
	if null || len(values) != 1 {
		return b, invalid(PartFilter, "The filter `%s` compares with `%s` one value, but the request gives `%s`.", f.name, op, strings.Join(items, ","))
	}

	return b.Where(f.column, sql, values[0]), nil
}

// scope applies a Scope filter when its value is true.
func scope[T any](b *model.Builder[T], f Filter, items []string) (*model.Builder[T], error) {
	apply, ok := f.callback.(func(*model.Builder[T]) *model.Builder[T])
	if !ok {
		panic(fmt.Sprintf("querybuilder: the scope of filter %q is a %T, but the query reads %s models", f.name, f.callback, modelName[T]()))
	}
	if len(items) != 1 {
		return b, invalid(PartFilter, "The filter `%s` takes true or false, but the request gives `%s`.", f.name, strings.Join(items, ","))
	}
	on, err := truthy(items[0])
	if err != nil {
		return b, invalid(PartFilter, "The filter `%s` takes true or false, but the request gives `%s`.", f.name, items[0])
	}
	if !on {
		return b, nil
	}

	return b.Scope(apply), nil
}

// callback applies a Callback filter.
func callback[T any](b *model.Builder[T], f Filter, v Value) (*model.Builder[T], error) {
	apply, ok := f.callback.(func(*model.Builder[T], Value) (*model.Builder[T], error))
	if !ok {
		panic(fmt.Sprintf("querybuilder: the callback of filter %q is a %T, but the query reads %s models", f.name, f.callback, modelName[T]()))
	}
	q, err := apply(b, v)
	if err != nil {
		var status interface{ StatusCode() int }
		if errors.As(err, &status) {
			return b, err
		}
		return b, invalid(PartFilter, "The filter `%s` has an invalid value `%s`: %v.", f.name, v.Raw, err)
	}

	return q, nil
}

// anyOf adds conditions joined with OR, in parentheses, to b. One condition
// is added as it is, and none leaves b unchanged.
func anyOf[T any](b *model.Builder[T], conditions []func(*model.Builder[T]) *model.Builder[T]) *model.Builder[T] {
	switch len(conditions) {
	case 0:
		return b
	case 1:
		return conditions[0](b)
	}

	return b.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
		q = conditions[0](q)
		for _, condition := range conditions[1:] {
			q = q.OrWhereGroup(condition)
		}
		return q
	})
}

// relationColumn splits a column such as customer.email, or
// items.product.sku, into its relationship and the related model's column.
func relationColumn(column string) (relation, related string, ok bool) {
	i := strings.LastIndexByte(column, '.')
	if i < 0 {
		return "", column, false
	}

	return column[:i], column[i+1:], true
}

func joinOps(ops []Op) string {
	names := make([]string, len(ops))
	for i, op := range ops {
		names[i] = string(op)
	}

	return strings.Join(names, ", ")
}
