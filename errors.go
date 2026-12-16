package querybuilder

import (
	"fmt"
	"net/http"
	"strings"
)

// Part names the part of a query string that an [InvalidQueryError] is about.
type Part string

const (
	// PartFilter is the filter parameter, such as filter[status].
	PartFilter Part = "filter"
	// PartSort is the sort parameter.
	PartSort Part = "sort"
	// PartInclude is the include parameter.
	PartInclude Part = "include"
	// PartFields is the fields parameter, such as fields[orders].
	PartFields Part = "fields"
	// PartPagination is the page and per_page parameters.
	PartPagination Part = "pagination"
)

// InvalidQueryError reports a query parameter the query doesn't allow, or a
// value it can't use. It responds with a 400 Bad Request whose message names
// the allowed values, so passing it to web.Fail is all a handler needs:
//
//	{"message": "Requested filter(s) `colour` are not allowed. Allowed filter(s) are `status, total`."}
type InvalidQueryError struct {
	// Part is the part of the query string that is invalid.
	Part Part
	// Unknown holds the names the request gave that aren't allowed, if the
	// error is about names.
	Unknown []string
	// Allowed holds the names the query allows, if the error is about names.
	Allowed []string
	// Message is the message the client sees.
	Message string
}

// Error returns the message the client sees.
func (e *InvalidQueryError) Error() string {
	return e.Message
}

// StatusCode returns 400, so web.Fail responds with a 400 Bad Request.
func (e *InvalidQueryError) StatusCode() int {
	return http.StatusBadRequest
}

// notAllowed builds the error for names a request gave that the query
// doesn't allow, in the words spatie/laravel-query-builder uses.
func notAllowed(part Part, noun string, unknown, allowed []string) *InvalidQueryError {
	message := fmt.Sprintf("Requested %s(s) `%s` are not allowed.", noun, strings.Join(unknown, ", "))
	if len(allowed) == 0 {
		message += fmt.Sprintf(" No %ss are allowed.", noun)
	} else {
		message += fmt.Sprintf(" Allowed %s(s) are `%s`.", noun, strings.Join(allowed, ", "))
	}

	return &InvalidQueryError{Part: part, Unknown: unknown, Allowed: allowed, Message: message}
}

// invalid builds the error for a value the query can't use.
func invalid(part Part, format string, args ...any) *InvalidQueryError {
	return &InvalidQueryError{Part: part, Message: fmt.Sprintf(format, args...)}
}
