package querybuilder

import (
	"fmt"
	"strings"

	"go.laravel.com/model"
)

// Sort is a sort a query allows, built with [SortColumn] or [SortCallback].
// Pass plain column names to [Query.AllowedSorts] instead when the name a
// request gives is the column.
type Sort struct {
	name   string
	column string
	// callback is a func(*model.Builder[T], bool) *model.Builder[T].
	callback any
}

// SortColumn allows sort=name and sort=-name, ordering by column. Use it to
// give a column a public name of its own:
//
//	querybuilder.SortColumn("newest", "created_at")
func SortColumn(name, column string) Sort {
	return Sort{name: strings.TrimPrefix(name, "-"), column: column}
}

// SortCallback allows sort=name and sort=-name, ordering with a function of
// your own. descending is true for -name:
//
//	querybuilder.SortCallback("comments", func(q *model.Builder[models.Post], descending bool) *model.Builder[models.Post] {
//		if descending {
//			return q.OrderByCountDesc("comments")
//		}
//		return q.OrderByCount("comments")
//	})
func SortCallback[T any](name string, sort func(q *model.Builder[T], descending bool) *model.Builder[T]) Sort {
	return Sort{name: strings.TrimPrefix(name, "-"), callback: sort}
}

// Name returns the name the request gives the sort.
func (s Sort) Name() string {
	return s.name
}

// applySort orders b by s.
func applySort[T any](b *model.Builder[T], s Sort, descending bool) *model.Builder[T] {
	if s.callback != nil {
		apply, ok := s.callback.(func(*model.Builder[T], bool) *model.Builder[T])
		if !ok {
			panic(fmt.Sprintf("querybuilder: the callback of sort %q is a %T, but the query reads %s models", s.name, s.callback, modelName[T]()))
		}
		return apply(b, descending)
	}
	if descending {
		return b.OrderByDesc(s.column)
	}

	return b.OrderBy(s.column)
}
