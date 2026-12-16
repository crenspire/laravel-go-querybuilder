package querybuilder

import (
	"net/url"
	"slices"
	"sort"
	"strings"
)

// input is what a request's query string asks of a query.
type input struct {
	// filters holds each filter the request names, in the order of names.
	filters map[string][]filterInput
	names   []string
	sorts   []string
	// includes holds the include names, without duplicates.
	includes []string
	// fields holds each fieldset by its key: "" for fields=..., and the
	// bracketed name for fields[orders]=....
	fields map[string][]string
}

// filterInput is one filter[name] or filter[name][operator] parameter.
type filterInput struct {
	operator string
	// values holds the parameter's values, before splitting on the
	// delimiter. A parameter given more than once, or as filter[name][],
	// has more than one.
	values []string
}

// parseInput reads what values ask for. A malformed parameter for a part
// whose errors cfg doesn't ignore is an error.
func parseInput(values url.Values, cfg Config) (input, error) {
	in := input{filters: map[string][]filterInput{}, fields: map[string][]string{}}

	// url.Values is a map, so read its keys in a stable order.
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		base, segments, ok := splitKey(key)
		switch base {
		case cfg.FilterParam:
			name, operator, valid := filterKey(segments, ok)
			if !valid {
				if cfg.IgnoreInvalidFilters {
					continue
				}
				return in, invalid(PartFilter, "The filter parameter `%s` isn't valid: name a filter as %s[name] or %[2]s[name][operator].", key, cfg.FilterParam)
			}
			if _, seen := in.filters[name]; !seen {
				in.names = append(in.names, name)
			}
			in.filters[name] = append(in.filters[name], filterInput{operator: operator, values: values[key]})
		case cfg.SortParam:
			if !ok || len(segments) > 0 {
				if cfg.IgnoreInvalidSorts {
					continue
				}
				return in, invalid(PartSort, "The sort parameter `%s` isn't valid: give sorts as %s=-created_at,name.", key, cfg.SortParam)
			}
			in.sorts = append(in.sorts, split(values[key], cfg.Delimiter)...)
		case cfg.IncludeParam:
			if !ok || len(segments) > 0 {
				if cfg.IgnoreInvalidIncludes {
					continue
				}
				return in, invalid(PartInclude, "The include parameter `%s` isn't valid: give includes as %s=customer,items.", key, cfg.IncludeParam)
			}
			for _, name := range split(values[key], cfg.Delimiter) {
				if !slices.Contains(in.includes, name) {
					in.includes = append(in.includes, name)
				}
			}
		case cfg.FieldsParam:
			if !ok || len(segments) > 1 {
				if cfg.IgnoreInvalidFields {
					continue
				}
				return in, invalid(PartFields, "The fields parameter `%s` isn't valid: give fields as %s[resource]=id,name.", key, cfg.FieldsParam)
			}
			resource := ""
			if len(segments) == 1 {
				resource = segments[0]
			}
			in.fields[resource] = append(in.fields[resource], split(values[key], cfg.Delimiter)...)
		}
	}

	return in, nil
}

// filterKey reads a filter's name and operator from the brackets of its key.
func filterKey(segments []string, ok bool) (name, operator string, valid bool) {
	if !ok || len(segments) == 0 || len(segments) > 2 || segments[0] == "" {
		return "", "", false
	}
	if len(segments) == 2 {
		// filter[name][] gives a list, like filter[name]=a,b does.
		operator = segments[1]
	}

	return segments[0], operator, true
}

// splitKey splits a key such as filter[total][gte] into its base, filter,
// and the text inside each pair of brackets, total and gte. It reports false
// for a key whose brackets don't pair up.
func splitKey(key string) (base string, segments []string, ok bool) {
	i := strings.IndexByte(key, '[')
	if i < 0 {
		return key, nil, true
	}
	base, rest := key[:i], key[i:]
	for rest != "" {
		if rest[0] != '[' {
			return base, nil, false
		}
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			return base, nil, false
		}
		segments = append(segments, rest[1:end])
		rest = rest[end+1:]
	}

	return base, segments, true
}

// split splits each value on delimiter, trims spaces, and drops empty items.
func split(values []string, delimiter string) []string {
	var items []string
	for _, value := range values {
		for item := range strings.SplitSeq(value, delimiter) {
			if item = strings.TrimSpace(item); item != "" {
				items = append(items, item)
			}
		}
	}

	return items
}

// trimmed trims spaces from each value and drops empty ones, for a filter
// that doesn't split its values.
func trimmed(values []string) []string {
	var items []string
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			items = append(items, value)
		}
	}

	return items
}
