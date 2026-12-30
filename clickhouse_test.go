package norm_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/leisurelicht/norm"
	native "github.com/leisurelicht/norm/operator/clickhouse/clickhouse-go"
	chsql "github.com/leisurelicht/norm/operator/clickhouse/clickhouse-go-2"
)

type clickHouseEvent struct {
	ID    uint64 `ch:"id"`
	Label string `ch:"label"`
}

func TestClickHouseIntegration(t *testing.T) {
	addr := os.Getenv("CLICKHOUSE_ADDRESS")
	if addr == "" {
		addr = "127.0.0.1:9000"
	}
	opts := clickhouse.Options{Addr: []string{addr}, DialTimeout: 5 * time.Second}
	conn, err := native.Open(&opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	table := fmt.Sprintf("norm_test_events_%d", time.Now().UnixNano())
	if err := conn.Exec(ctx, "CREATE TABLE "+table+" (id UInt64, label String) ENGINE = Memory"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := conn.Exec(cleanup, "DROP TABLE "+table); err != nil {
			t.Error(err)
		}
	})
	events := norm.NewController(native.NewOperator(conn).SetTableName(table), clickHouseEvent{})
	if _, err := events(ctx).Create(map[string]any{"id": uint64(1), "label": "alpha"}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	n, err := events(ctx).Create([]map[string]any{
		{"id": uint64(2), "label": "beta"},
		{"id": uint64(3), "label": "gamma"},
	})
	if err != nil || n != 2 {
		t.Fatalf("batch insert: got %d, %v; want 2, nil", n, err)
	}

	t.Run("database_sql_readback", func(t *testing.T) {
		db := chsql.OpenDB(&opts)
		defer db.Close()
		var count, sum uint64
		err := db.QueryRowContext(ctx, "SELECT count(), sum(id) FROM "+table).Scan(&count, &sum)
		if err != nil || count != 3 || sum != 6 {
			t.Fatalf("readback: got %d, %d, %v; want 3, 6, nil", count, sum, err)
		}
	})
	t.Run("find_one", func(t *testing.T) {
		var got clickHouseEvent
		err := events(ctx).Filter(norm.Cond{"id": 1}).FindOneModel(&got)
		want := clickHouseEvent{1, "alpha"}
		if err != nil || got != want {
			t.Fatalf("got %+v, %v; want %+v, nil", got, err, want)
		}
	})
	t.Run("not_found", func(t *testing.T) {
		err := events(ctx).Filter(norm.Cond{"id": 99}).FindOneModel(&clickHouseEvent{})
		if !errors.Is(err, norm.ErrNotFound) {
			t.Fatalf("got %v; want ErrNotFound", err)
		}
	})
	t.Run("count", func(t *testing.T) {
		n, err := events(ctx).Filter(norm.Cond{"id__in": []int{3, 1}}).Count()
		if err != nil || n != 2 {
			t.Fatalf("got %d, %v; want 2, nil", n, err)
		}
	})
	t.Run("exists", func(t *testing.T) {
		for _, tc := range []struct {
			id   int
			want bool
		}{{2, true}, {99, false}} {
			got, err := events(ctx).Where("id = ?", tc.id).Exist()
			if err != nil || got != tc.want {
				t.Errorf("id %d: got %v, %v; want %v, nil", tc.id, got, err, tc.want)
			}
		}
	})
	t.Run("list_like_and_order", func(t *testing.T) {
		var got []clickHouseEvent
		err := events(ctx).Filter(norm.Cond{"label__contains": []string{"ph", "mm"}}).OrderBy("-id").FindAllModel(&got)
		want := []clickHouseEvent{{3, "gamma"}, {1, "alpha"}}
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %+v, %v; want %+v, nil", got, err, want)
		}
	})
	t.Run("pagination", func(t *testing.T) {
		total, rows, err := events(ctx).Filter(norm.Cond{"id__gte": 2}).OrderBy("id").Limit(1, 2).List()
		if err != nil || total != 2 || len(rows) != 1 || rows[0]["id"] != uint64(3) || rows[0]["label"] != "gamma" {
			t.Fatalf("got %d, %+v, %v; want 2, [gamma (3)], nil", total, rows, err)
		}
	})
}
