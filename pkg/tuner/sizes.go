package tuner

import (
	"context"
	"sort"

	"github.com/koskenai/pgtuner/internal/pg"
	"github.com/koskenai/pgtuner/pkg/pgtuner"
)

// largestTables is the number of tables in Sizes.Largest.
const largestTables = 10

// readDBSizes reads the size of each database that the user can connect to. It returns nil when
// the query fails.
func readDBSizes(ctx context.Context, conn *pg.Conn) *pgtuner.Sizes {
	rows, err := conn.Query(ctx, `SELECT datname, pg_database_size(datname)::bigint FROM pg_database
		WHERE datallowconn AND NOT datistemplate AND has_database_privilege(datname, 'CONNECT')`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	sz := &pgtuner.Sizes{Databases: []pgtuner.DBSize{}}
	for rows.Next() {
		var name string
		var n int64
		if rows.Scan(&name, &n) != nil {
			continue
		}
		sz.Databases = append(sz.Databases, pgtuner.DBSize{Name: name, Total: uint64(max(n, 0))})
		sz.Total += uint64(max(n, 0))
	}
	if rows.Err() != nil {
		return nil
	}
	sort.SliceStable(sz.Databases, func(i, j int) bool {
		a, b := sz.Databases[i], sz.Databases[j]
		return a.Total > b.Total || a.Total == b.Total && a.Name < b.Name
	})
	return sz
}

// readTables reads the number of user tables of the database of conn and its largest tables.
func readTables(ctx context.Context, conn *pg.Conn, db string) (int, []pgtuner.TableSize) {
	const where = `c.relkind IN ('r', 'm', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_toast%'`
	var count int
	if conn.QueryRow(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE `+where).Scan(&count) != nil {
		return 0, nil
	}
	rows, err := conn.Query(ctx, `SELECT n.nspname, c.relname, pg_relation_size(c.oid)::bigint, pg_indexes_size(c.oid)::bigint, pg_total_relation_size(c.oid)::bigint,
		GREATEST(c.reltuples, 0)::bigint FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE `+where+`
		ORDER BY pg_total_relation_size(c.oid) DESC, n.nspname, c.relname LIMIT $1`, largestTables)
	if err != nil {
		return count, nil
	}
	defer rows.Close()
	var out []pgtuner.TableSize
	for rows.Next() {
		var t pgtuner.TableSize
		var data, idx, total, n int64
		if rows.Scan(&t.Schema, &t.Name, &data, &idx, &total, &n) != nil {
			continue
		}
		t.Database, t.Data, t.Index, t.Total, t.Rows = db, uint64(max(data, 0)), uint64(max(idx, 0)), uint64(max(total, 0)), uint64(max(n, 0))
		out = append(out, t)
	}
	return count, out
}

// addTables puts the tables of one database in the sizes and keeps the largest ones.
func addTables(sz *pgtuner.Sizes, db string, count int, tables []pgtuner.TableSize) {
	if sz == nil {
		return
	}
	for i := range sz.Databases {
		if sz.Databases[i].Name == db {
			sz.Databases[i].Tables = count
		}
	}
	sz.Largest = append(sz.Largest, tables...)
	sort.SliceStable(sz.Largest, func(i, j int) bool { return sz.Largest[i].Total > sz.Largest[j].Total })
	if len(sz.Largest) > largestTables {
		sz.Largest = sz.Largest[:largestTables]
	}
}
