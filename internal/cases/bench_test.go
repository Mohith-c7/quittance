package cases

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// BenchmarkCases measures reading at the size that the requirements name (section 7), 10,000 cases and 100,000 observations,
// with the database on the same machine. It logs the query plans:
//
//	go test ./internal/cases -run '^$' -bench Cases -benchtime 20x -timeout 30m
func BenchmarkCases(b *testing.B) {
	g := generate(b, 10_000, 20)
	b.Logf("%d cases, %d runs, %d observations, %d entries", len(g.cases), g.runs, g.observations, g.entries)
	who := Caller{Actor: evidencetest.User("analyst"), MayWork: true, MayProve: true}
	args := func(ctx context.Context, tx store.Tx, f filter) []any {
		a, err := around(ctx, tx, g.org, g.now, nil)
		if err != nil {
			b.Fatal(err)
		}
		return arguments(g.org, g.now, a.policy.Policy.QuorumM, a.available, who, f)
	}
	measure := func(name string, fn func(context.Context, store.Tx) error) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				g.read(b, fn)
			}
		})
	}
	page := func(f filter, order sortOrder, limit int, after bool) func(context.Context, store.Tx) error {
		return func(ctx context.Context, tx store.Tx) error {
			var from *position
			if after {
				from = &position{Keys: [3]int64{1, 1, -1}, Title: "claim m"}
			}
			places, err := listCases(ctx, tx, args(ctx, tx, f), order, from, limit)
			if err != nil {
				return err
			}
			var ids []any
			for _, p := range places[:min(limit, len(places))] {
				ids = append(ids, p.ID.String())
			}
			cases, err := queryCases(ctx, tx, g.org, `and c.id = any ($2::uuid[])`, ids)
			if err != nil {
				return err
			}
			bodies, _, err := caseBodies(ctx, tx, g.org, g.now, who, cases)
			if err != nil {
				return err
			}
			_, err = json.Marshal(bodies)
			return err
		}
	}
	open, all := filter{View: ViewOpen}, filter{View: ViewAll}
	measure("list/next/50", page(open, "next", httpx.DefaultPageSize, false))
	measure("list/next/200", page(all, "next", httpx.MaxPageSize, false))
	measure("list/title/50/later page", page(all, "title", httpx.DefaultPageSize, true))
	measure("list/last_run/50", page(all, "-last_run", httpx.DefaultPageSize, false))
	measure("list/search/50", page(filter{View: ViewAll, Search: "claim b 1"}, "next", httpx.DefaultPageSize, false))
	measure("counts", func(ctx context.Context, tx store.Tx) error {
		_, err := countCases(ctx, tx, args(ctx, tx, open))
		return err
	})
	// The case with the most entries.
	busiest := slices.MaxFunc(g.cases, func(x, y *stored) int { return x.FixAttempts + x.Watches - y.FixAttempts - y.Watches })
	measure("detail", func(ctx context.Context, tx store.Tx) error {
		d, err := detail(ctx, tx, g.org, g.now, who, busiest.ID)
		if err != nil {
			return err
		}
		_, err = json.Marshal(d)
		return err
	})
	measure("nothing due", func(ctx context.Context, tx store.Tx) error {
		_, err := hasDueCases(ctx, tx, g.org, g.now.Add(-time.Hour), 1)
		return err
	})
	g.read(b, func(ctx context.Context, tx store.Tx) error {
		for _, q := range []struct {
			name, sql string
			args      []any
		}{
			{"list by next step", listSQL("next"), append(args(ctx, tx, open), false, int64(0), int64(0), int64(0), g.org, "", 51)},
			{"counts", countSQL, args(ctx, tx, open)},
			{"entries of a case", `select seq from public.case_entries where org_id = $1 and case_id = $2 order by seq desc limit 51`, []any{g.org, busiest.ID}},
			{"due", `select id from public.cases c where c.org_id = $1 and ` + isDue, []any{g.org, g.now, 1}},
		} {
			rows, err := tx.Query(ctx, `explain (analyze, buffers) `+q.sql, q.args...)
			if err != nil {
				return err
			}
			plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			b.Logf("%s:\n%s", q.name, strings.Join(plan, "\n"))
		}
		return nil
	})
}
