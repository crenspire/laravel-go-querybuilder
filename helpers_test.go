package querybuilder_test

import (
	"context"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/schema"
	"go.laravel.com/web"

	"github.com/crenspire/laravel-go-querybuilder"
)

// Customer places orders.
type Customer struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Order is the model the tests query.
type Order struct {
	ID         int64      `json:"id"`
	CustomerID int64      `json:"customer_id"`
	Status     string     `json:"status"`
	Total      int64      `json:"total"`
	Paid       bool       `json:"paid"`
	ShippedAt  *time.Time `json:"shipped_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`

	Customer   *Customer `json:"customer,omitzero" model:"belongs_to"`
	Items      []Item    `json:"items,omitzero" model:"has_many"`
	ItemsCount *int      `json:"items_count,omitzero" model:"count"`
}

// Item is a line of an order.
type Item struct {
	ID       int64  `json:"id"`
	OrderID  int64  `json:"order_id"`
	Sku      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}

// Large is a scope the tests filter with.
func Large(q *model.Builder[Order]) *model.Builder[Order] {
	return q.WhereGe("total", 1000)
}

func createTables(ctx context.Context) error {
	err := schema.Create(ctx, "customers", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("email")
	})
	if err != nil {
		return err
	}
	err = schema.Create(ctx, "orders", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("customer_id")
		table.String("status")
		table.BigInteger("total")
		table.Boolean("paid")
		table.Timestamp("shipped_at").Nullable()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("order_id")
		table.String("sku")
		table.BigInteger("quantity")
	})
}

// ordersIndex is the endpoint most tests call.
func ordersIndex(r *web.Request) *web.Response {
	q := querybuilder.For[Order](r).
		AllowedFilters(
			querybuilder.Exact("status").Ignore("all"),
			querybuilder.Exact("paid"),
			querybuilder.Exact("customer_email", "customer.email"),
			querybuilder.Partial("customer_name", "customer.name"),
			querybuilder.Operator("total").Parse(querybuilder.ParseInt),
			querybuilder.Exact("shipped_at").Nullable(),
			querybuilder.Scope("large", Large),
			querybuilder.Callback("sku", func(q *model.Builder[Order], v querybuilder.Value) (*model.Builder[Order], error) {
				return q.WhereRelationEq("items", "sku", v.String()), nil
			}),
		).
		AllowedSorts("total", "created_at").
		AllowedSortsOf(querybuilder.SortColumn("newest", "created_at")).
		DefaultSort("id").
		AllowedIncludes("customer", "items").
		AllowedIncludesOf(querybuilder.IncludeCount("itemsCount", "items")).
		AllowedFields("id", "status", "total", "customer.name", "items.*")

	orders, err := q.Paginate(r)
	if err != nil {
		return web.Fail(err)
	}

	return q.JSON(orders)
}

func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"DATABASE_URL":                  "sqlite::memory:",
			"QUERYBUILDER_DEFAULT_PER_PAGE": "10",
			"QUERYBUILDER_MAX_PER_PAGE":     "10",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{querybuilder.New()},
		Migrations: []db.Migration{
			{Name: "0001_01_01_000000_create_order_tables", Run: createTables},
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Get("/orders", ordersIndex)
			},
		},
	}, with...)
}

// seed creates two customers with four orders between them, and returns
// the orders in the order they were created.
func seed(t testing.TB, ctx context.Context) []Order {
	t.Helper()

	ada := Customer{Name: "Ada Lovelace", Email: "ada@example.com"}
	grace := Customer{Name: "Grace Hopper", Email: "grace@example.com"}
	must(t, model.Create(ctx, &ada))
	must(t, model.Create(ctx, &grace))

	shipped := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	orders := []Order{
		{CustomerID: ada.ID, Status: "paid", Total: 500, Paid: true, ShippedAt: &shipped},
		{CustomerID: ada.ID, Status: "pending", Total: 1500},
		{CustomerID: grace.ID, Status: "shipped", Total: 2500, Paid: true, ShippedAt: &shipped},
		{CustomerID: grace.ID, Status: "cancelled", Total: 50},
	}
	for i := range orders {
		must(t, model.Create(ctx, &orders[i]))
	}
	for _, item := range []Item{
		{OrderID: orders[0].ID, Sku: "BOLT-1", Quantity: 10},
		{OrderID: orders[0].ID, Sku: "NUT-2", Quantity: 5},
		{OrderID: orders[2].ID, Sku: "NUT-2", Quantity: 1},
	} {
		must(t, model.Create(ctx, &item))
	}

	return orders
}

// page is the JSON of a paginator of orders.
type page struct {
	Data    []map[string]any `json:"data"`
	PerPage int              `json:"per_page"`
	Total   int              `json:"total"`
}

// ids returns the ids of the orders on p.
func (p page) ids() []int64 {
	ids := make([]int64, len(p.Data))
	for i, order := range p.Data {
		ids[i] = int64(order["id"].(float64))
	}

	return ids
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
