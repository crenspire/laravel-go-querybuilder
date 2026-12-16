package querybuilder

import (
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/model"
)

type includeKind uint8

const (
	relationInclude includeKind = iota
	countInclude
	existsInclude
	callbackInclude
)

// Include is an include a query allows, built with [IncludeRelation],
// [IncludeCount], [IncludeExists], or [IncludeCallback]. Pass plain
// relationship names to [Query.AllowedIncludes] instead when the name a
// request gives is the relationship.
type Include struct {
	name     string
	relation string
	kind     includeKind
	// keys are the JSON keys the include adds to each model, which sparse
	// fieldsets keep.
	keys []string
	// callback is a func(*model.Builder[T]) *model.Builder[T].
	callback any
}

// IncludeRelation allows include=name, eager-loading relation, which may be
// a dotted path such as items.product. Use it to give a relationship a
// public name of its own:
//
//	querybuilder.IncludeRelation("buyer", "customer")
func IncludeRelation(name, relation string) Include {
	return Include{name: name, relation: relation, kind: relationInclude, keys: []string{firstSegment(relation)}}
}

// IncludeCount allows include=name, counting relation into each model's
// count field with WithCount. The model needs the count field, such as
// ItemsCount *int `json:"items_count,omitzero" model:"count"`:
//
//	querybuilder.IncludeCount("itemsCount", "items")
func IncludeCount(name, relation string) Include {
	return Include{name: name, relation: relation, kind: countInclude, keys: []string{relation + "_count"}}
}

// IncludeExists allows include=name, setting each model's exists field for
// relation with WithExists. The model needs the field, tagged
// model:"exists=relation". Call [Include.Keys] with the field's JSON key so
// sparse fieldsets keep it:
//
//	querybuilder.IncludeExists("hasItems", "items").Keys("has_items")
func IncludeExists(name, relation string) Include {
	return Include{name: name, relation: relation, kind: existsInclude, keys: []string{relation + "_exists"}}
}

// IncludeCallback allows include=name and changes the query with a function
// of your own, such as a constrained eager load. Call [Include.Keys] with the
// JSON keys it adds so sparse fieldsets keep them:
//
//	querybuilder.IncludeCallback("recentItems", func(q *model.Builder[models.Order]) *model.Builder[models.Order] {
//		return q.WithWhere("items", func(q *model.Builder[models.Item]) *model.Builder[models.Item] {
//			return q.Latest().Limit(5)
//		})
//	}).Keys("items")
func IncludeCallback[T any](name string, include func(q *model.Builder[T]) *model.Builder[T]) Include {
	return Include{name: name, kind: callbackInclude, callback: include}
}

// Keys sets the JSON keys the include adds to each model, which sparse
// fieldsets keep beside the fields a request asks for.
func (i Include) Keys(keys ...string) Include {
	i.keys = append([]string(nil), keys...)

	return i
}

// Name returns the name the request gives the include.
func (i Include) Name() string {
	return i.name
}

// applyIncludes adds includes to b, loading every relationship with one
// call to With. A relationship that another one's path already loads, such
// as items beside items.product, loads once.
func applyIncludes[T any](b *model.Builder[T], includes []Include) *model.Builder[T] {
	var relations []string
	for _, include := range includes {
		switch include.kind {
		case relationInclude:
			relations = append(relations, include.relation)
		case countInclude:
			b = b.WithCount(include.relation)
		case existsInclude:
			b = b.WithExists(include.relation)
		default:
			apply, ok := include.callback.(func(*model.Builder[T]) *model.Builder[T])
			if !ok {
				panic(fmt.Sprintf("querybuilder: the callback of include %q is a %T, but the query reads %s models", include.name, include.callback, modelName[T]()))
			}
			b = apply(b)
		}
	}

	var load []string
	for _, relation := range relations {
		covered := false
		for _, other := range relations {
			if strings.HasPrefix(other, relation+".") {
				covered = true
				break
			}
		}
		if !covered && !slices.Contains(load, relation) {
			load = append(load, relation)
		}
	}
	if len(load) == 0 {
		return b
	}

	return b.With(load...)
}

func firstSegment(path string) string {
	first, _, _ := strings.Cut(path, ".")

	return first
}
