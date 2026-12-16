package querybuilder_test

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"github.com/crenspire/laravel-go-querybuilder"
)

func get(t *testing.T, client *laraveltest.Client, query string) page {
	t.Helper()

	return client.Get("/api/orders?" + query).AssertOK().JSON[page]()
}

func assertIDs(t *testing.T, got page, want ...int64) {
	t.Helper()
	if !slices.Equal(got.ids(), want) {
		t.Fatalf("got orders %v, want %v", got.ids(), want)
	}
}

func TestExactFilters(t *testing.T) {
	client := newApp(t)
	o := seed(t, client.Context())

	assertIDs(t, get(t, client, "filter[status]=paid"), o[0].ID)
	assertIDs(t, get(t, client, "filter[status]=paid,shipped"), o[0].ID, o[2].ID)
	assertIDs(t, get(t, client, "filter[status][]=paid&filter[status][]=pending"), o[0].ID, o[1].ID)
	// Ignored values filter nothing.
	assertIDs(t, get(t, client, "filter[status]=all"), o[0].ID, o[1].ID, o[2].ID, o[3].ID)
	// true and false compare as booleans.
	assertIDs(t, get(t, client, "filter[paid]=false"), o[1].ID, o[3].ID)
	// An empty value filters nothing.
	assertIDs(t, get(t, client, "filter[status]="), o[0].ID, o[1].ID, o[2].ID, o[3].ID)
}

func TestNullableFilters(t *testing.T) {
	client := newApp(t)
	o := seed(t, client.Context())

	assertIDs(t, get(t, client, "filter[shipped_at]=null"), o[1].ID, o[3].ID)
}

func TestRelationshipFilters(t *testing.T) {
	client := newApp(t)
	o := seed(t, client.Context())

	assertIDs(t, get(t, client, "filter[customer_email]=grace@example.com"), o[2].ID, o[3].ID)
	assertIDs(t, get(t, client, "filter[customer_name]=love"), o[0].ID, o[1].ID)
	assertIDs(t, get(t, client, "filter[customer_name]=love,hop"), o[0].ID, o[1].ID, o[2].ID, o[3].ID)
}

func TestOperatorFilters(t *testing.T) {
	client := newApp(t)
	o := seed(t, client.Context())

	assertIDs(t, get(t, client, "filter[total][gte]=1500"), o[1].ID, o[2].ID)
	assertIDs(t, get(t, client, "filter[total][gt]=100&filter[total][lt]=2000"), o[0].ID, o[1].ID)
	assertIDs(t, get(t, client, "filter[total][between]=50,500"), o[0].ID, o[3].ID)
	assertIDs(t, get(t, client, "filter[total]=50"), o[3].ID)
	assertIDs(t, get(t, client, "filter[total][ne]=50,500"), o[1].ID, o[2].ID)

	client.Get("/api/orders?filter[total][gte]=lots").AssertBadRequest()
	client.Get("/api/orders?filter[total][near]=10").AssertBadRequest()
	client.Get("/api/orders?filter[status][gte]=a").AssertBadRequest()
}

func TestScopeAndCallbackFilters(t *testing.T) {
	client := newApp(t)
	o := seed(t, client.Context())

	assertIDs(t, get(t, client, "filter[large]=true"), o[1].ID, o[2].ID)
	assertIDs(t, get(t, client, "filter[large]=0"), o[0].ID, o[1].ID, o[2].ID, o[3].ID)
	client.Get("/api/orders?filter[large]=maybe").AssertBadRequest()

	assertIDs(t, get(t, client, "filter[sku]=NUT-2"), o[0].ID, o[2].ID)
}

func TestUnknownFiltersFailWithTheAllowedOnes(t *testing.T) {
	client := newApp(t)
	seed(t, client.Context())

	res := client.Get("/api/orders?filter[colour]=red").AssertBadRequest()
	message := res.JSON[map[string]any]()["message"].(string)
	if !strings.Contains(message, "`colour`") || !strings.Contains(message, "status, paid") {
		t.Fatalf("got message %q", message)
	}
}

func TestIgnoringUnknownFilters(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"QUERYBUILDER_IGNORE_INVALID_FILTERS": "true"}))
	o := seed(t, client.Context())

	assertIDs(t, get(t, client, "filter[colour]=red&filter[status]=paid"), o[0].ID)
}

func TestSorts(t *testing.T) {
	client := newApp(t)
	o := seed(t, client.Context())

	assertIDs(t, get(t, client, "sort=-total"), o[2].ID, o[1].ID, o[0].ID, o[3].ID)
	assertIDs(t, get(t, client, "sort=total"), o[3].ID, o[0].ID, o[1].ID, o[2].ID)
	assertIDs(t, get(t, client, "sort=-total,newest"), o[2].ID, o[1].ID, o[0].ID, o[3].ID)
	// The default sort applies without a sort parameter.
	assertIDs(t, get(t, client, ""), o[0].ID, o[1].ID, o[2].ID, o[3].ID)

	client.Get("/api/orders?sort=-paid").AssertBadRequest()
	client.Get("/api/orders?sort=password").AssertBadRequest()
}

func TestIncludes(t *testing.T) {
	client := newApp(t)
	seed(t, client.Context())

	got := get(t, client, "include=customer,items,itemsCount")
	first := got.Data[0]
	if first["customer"].(map[string]any)["name"] != "Ada Lovelace" {
		t.Fatalf("got customer %v", first["customer"])
	}
	if items := first["items"].([]any); len(items) != 2 {
		t.Fatalf("got items %v", items)
	}
	if first["items_count"].(float64) != 2 {
		t.Fatalf("got items_count %v", first["items_count"])
	}

	without := get(t, client, "")
	if _, ok := without.Data[0]["customer"]; ok {
		t.Fatalf("loaded customer without include: %v", without.Data[0])
	}

	client.Get("/api/orders?include=secrets").AssertBadRequest()
}

func TestSparseFieldsets(t *testing.T) {
	client := newApp(t)
	seed(t, client.Context())

	got := get(t, client, "fields[orders]=total&include=customer&fields[customer]=name")
	first := got.Data[0]
	keys := make([]string, 0, len(first))
	for key := range first {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"customer", "id", "total"}) {
		t.Fatalf("got keys %v", keys)
	}
	customer := first["customer"].(map[string]any)
	if len(customer) != 2 || customer["name"] != "Ada Lovelace" {
		t.Fatalf("got customer %v", customer)
	}
	if got.Total != 4 {
		t.Fatalf("lost the paginator's total: %+v", got)
	}

	client.Get("/api/orders?fields[orders]=customer_id").AssertBadRequest()
	client.Get("/api/orders?fields[customer]=email").AssertBadRequest()
}

func TestPagination(t *testing.T) {
	client := newApp(t)
	o := seed(t, client.Context())

	got := get(t, client, "per_page=2&page=2&sort=-total")
	assertIDs(t, got, o[0].ID, o[3].ID)
	if got.PerPage != 2 {
		t.Fatalf("got per_page %d", got.PerPage)
	}

	if got := get(t, client, "per_page=500"); got.PerPage != 10 {
		t.Fatalf("got per_page %d, want the maximum of 10", got.PerPage)
	}
	client.Get("/api/orders?per_page=none").AssertBadRequest()
}

func TestForValuesWithoutARequest(t *testing.T) {
	client := newApp(t)
	o := seed(t, client.Context())

	orders, err := querybuilder.ForValues[Order](client.Context(), url.Values{"filter[status]": {"pending"}}).
		AllowedFilters(querybuilder.Exact("status")).
		Get(client.Context())
	must(t, err)
	if len(orders) != 1 || orders[0].ID != o[1].ID {
		t.Fatalf("got %v", orders)
	}

	base := model.Query[Order]().WhereEq("paid", true)
	_, err = querybuilder.ForValues(client.Context(), url.Values{"sort": {"total"}}, base).Get(client.Context())
	var invalid *querybuilder.InvalidQueryError
	if !errors.As(err, &invalid) || invalid.StatusCode() != 400 || invalid.Part != querybuilder.PartSort {
		t.Fatalf("got %v, want an invalid sort", err)
	}
}

func TestCustomParameterNames(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{
		"QUERYBUILDER_FILTER_PARAM": "where",
		"QUERYBUILDER_SORT_PARAM":   "order",
	}))
	o := seed(t, client.Context())

	assertIDs(t, get(t, client, "where[status]=paid,pending&order=-total"), o[1].ID, o[0].ID)
}

func TestSharedParameterNamesStopTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"QUERYBUILDER_SORT_PARAM": "filter"}),
		Packages: []laravel.Package{querybuilder.New()},
	})

	if err == nil || !strings.Contains(err.Error(), "SortParam") {
		t.Fatalf("got %v, want an error about the sort parameter", err)
	}
}
