package querybuilder

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// projection keeps the JSON keys of a sparse fieldset. Model queries read
// every column, so the query builder applies fieldsets to the response
// rather than to the SQL.
type projection struct {
	// fields holds the keys a request asks for, or nil to keep every key.
	fields []string
	// keep holds the keys kept beside fields: the model's key and the keys
	// that includes add.
	keep []string
	// children projects the value under a key, such as a relationship.
	children map[string]*projection
}

// fieldsets checks the fields a request asks for against allowed and
// returns them by resource: "" for the queried model, and a relationship
// path such as customer or items.product for related models. table is the
// queried model's table, which a request may name instead of leaving the
// brackets out, as in fields[orders]=id,total.
func fieldsets(requested map[string][]string, allowed []string, table string, ignore bool) (map[string][]string, error) {
	sets := map[string][]string{}
	var unknown []string

	resources := make([]string, 0, len(requested))
	for resource := range requested {
		resources = append(resources, resource)
	}
	slices.Sort(resources)

	for _, resource := range resources {
		path := resource
		if path == table {
			path = ""
		}
		for _, field := range requested[resource] {
			name, wildcard := field, "*"
			if path != "" {
				name, wildcard = path+"."+field, path+".*"
			}
			if !slices.Contains(allowed, name) && !slices.Contains(allowed, wildcard) {
				unknown = append(unknown, name)
				continue
			}
			if !slices.Contains(sets[path], field) {
				sets[path] = append(sets[path], field)
			}
		}
	}
	if len(unknown) > 0 && !ignore {
		return nil, notAllowed(PartFields, "field", unknown, allowed)
	}

	return sets, nil
}

// newProjection builds the projection for the fieldsets sets, keeping key
// on every model and the keys of includes. It returns nil when sets is
// empty, so the response is left as it is.
func newProjection(sets map[string][]string, includes []Include, key string) *projection {
	if len(sets) == 0 {
		return nil
	}

	root := &projection{fields: sets[""], keep: []string{key}}
	for _, include := range includes {
		root.keep = append(root.keep, include.keys...)
		if include.kind != relationInclude {
			continue
		}
		node, path := root, ""
		for segment := range strings.SplitSeq(include.relation, ".") {
			if path == "" {
				path = segment
			} else {
				path += "." + segment
			}
			node.keep = append(node.keep, segment)
			if node.children == nil {
				node.children = map[string]*projection{}
			}
			child, ok := node.children[segment]
			if !ok {
				child = &projection{fields: sets[path], keep: []string{key}}
				node.children[segment] = child
			}
			node = child
		}
	}

	return root
}

// apply returns raw with only the keys the projection keeps, in their
// original order. Arrays are projected element by element, and other values
// are returned as they are.
func (p *projection) apply(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return raw, nil
	}
	switch trimmed[0] {
	case '{':
		return p.object(trimmed)
	case '[':
		return p.array(trimmed)
	}

	return raw, nil
}

func (p *projection) object(raw []byte) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}

	var out bytes.Buffer
	out.WriteByte('{')
	first := true
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, errors.New("querybuilder: a JSON object key isn't a string")
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}

		child := p.children[key]
		if !p.keeps(key) && child == nil {
			continue
		}
		if child != nil {
			if value, err = child.apply(value); err != nil {
				return nil, err
			}
		}

		if !first {
			out.WriteByte(',')
		}
		first = false
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')

	return out.Bytes(), nil
}

func (p *projection) array(raw []byte) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}

	var out bytes.Buffer
	out.WriteByte('[')
	for i := 0; dec.More(); i++ {
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		projected, err := p.apply(value)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			out.WriteByte(',')
		}
		out.Write(projected)
	}
	out.WriteByte(']')

	return out.Bytes(), nil
}

// keeps reports whether the projection keeps key.
func (p *projection) keeps(key string) bool {
	return p.fields == nil || slices.Contains(p.fields, key) || slices.Contains(p.keep, key)
}
