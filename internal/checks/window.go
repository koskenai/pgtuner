package checks

import (
	"context"
	"fmt"
	"time"

	"github.com/koskenai/pgtuner/internal/pg"
)

// Cumulative counters, such as blks_hit or the evictions of pg_stat_io, count from the last stats
// reset. After a change, such as a larger shared_buffers, they still show the history before the
// change. With -sample, pgtuner reads the counters, waits, reads them again, and judges the
// difference. Without -sample, the messages say since when the counters count.

// MaxSample is the longest window that -sample accepts.
const MaxSample = 10 * time.Minute

// windowMinBlocks is the least number of block requests in a window that a hit ratio needs.
// Fewer requests give a ratio that one query can move, so pgtuner reports low activity instead.
const windowMinBlocks int64 = 1000

// Window holds the counters at the start and at the end of a sample window. pgtuner reads the
// end right after the wait, before any check runs, so the queries of the checks do not count.
type Window struct {
	// Length is the time between the two reads.
	Length     time.Duration
	Start, End *Counters
}

// Counters are the cumulative counters at one moment.
type Counters struct {
	// DB holds the counters of each database, by name.
	DB map[string]DBCounters
	// IO holds the client-backend counters of pg_stat_io (PG16+), nil when unavailable.
	IO *IOCounters
	// Ckpt holds the checkpoint counters, nil when unavailable.
	Ckpt *CkptCounters
}

// DBCounters are the counters of one database. The statio sums are nil when the database has no
// user tables or indexes, or when pgtuner did not read them.
type DBCounters struct {
	BlksHit, BlksRead    int64
	TempFiles, TempBytes int64
	IdxHit, IdxRead      *int64
	HeapHit, HeapRead    *int64
	HasStatio            bool
	// HasCluster is true when pg_stat_database gave the counters of the database.
	HasCluster bool
}

// IOCounters are the sums of the client-backend rows of pg_stat_io in the normal context.
type IOCounters struct {
	Evictions, Fsyncs, Writes, Hits, Reads int64
}

// CkptCounters are the timed and requested checkpoint counts.
type CkptCounters struct {
	Timed, Requested int64
}

// span says which time range a set of counters covers, for the messages.
type span struct {
	Window time.Duration // > 0: the counters are the difference over this window
	Reset  *time.Time    // the last stats reset; nil when no reset is recorded
	Now    time.Time
}

// phrase is the time range in words, such as "in the last 60s" or
// "since the stats reset on 2026-08-01 (121 days ago)".
func (s span) phrase() string {
	if s.Window > 0 {
		return "in the last " + s.Window.Round(time.Second).String()
	}
	if s.Reset == nil {
		return "since the statistics began (no stats reset is recorded)"
	}
	now := s.Now
	if now.IsZero() {
		now = time.Now()
	}
	days := int(now.Sub(*s.Reset).Hours() / 24)
	return fmt.Sprintf("since the stats reset on %s (%d days ago)", s.Reset.UTC().Format("2006-01-02"), days)
}

// delta is now - start. A negative value means a stats reset in the window, so the value now
// is the best count of the window.
func delta(now, start int64) int64 {
	if d := now - start; d >= 0 {
		return d
	}
	return now
}

// deltaPtr is delta for the nullable statio sums.
func deltaPtr(now, start *int64) *int64 {
	if now == nil {
		return nil
	}
	if start == nil {
		v := *now
		return &v
	}
	v := delta(*now, *start)
	return &v
}

// dbDelta returns the counters of a database over the window. ok is false without a window or
// when a read of the database failed. HasStatio is false when a statio read failed.
func (w *Window) dbDelta(name string) (d DBCounters, ok bool) {
	if w == nil || w.Start == nil || w.End == nil || name == "" {
		return d, false
	}
	s, e := w.Start.DB[name], w.End.DB[name]
	if !s.HasCluster || !e.HasCluster {
		return d, false
	}
	d = DBCounters{BlksHit: delta(e.BlksHit, s.BlksHit), BlksRead: delta(e.BlksRead, s.BlksRead),
		TempFiles: delta(e.TempFiles, s.TempFiles), TempBytes: delta(e.TempBytes, s.TempBytes)}
	if s.HasStatio && e.HasStatio {
		d.HasStatio = true
		d.IdxHit, d.IdxRead = deltaPtr(e.IdxHit, s.IdxHit), deltaPtr(e.IdxRead, s.IdxRead)
		d.HeapHit, d.HeapRead = deltaPtr(e.HeapHit, s.HeapHit), deltaPtr(e.HeapRead, s.HeapRead)
	}
	return d, true
}

// ioDelta returns the client-backend I/O over the window, nil when it is unknown.
func (w *Window) ioDelta() *IOCounters {
	if w == nil || w.Start == nil || w.End == nil || w.Start.IO == nil || w.End.IO == nil {
		return nil
	}
	s, e := w.Start.IO, w.End.IO
	return &IOCounters{Evictions: delta(e.Evictions, s.Evictions), Fsyncs: delta(e.Fsyncs, s.Fsyncs), Writes: delta(e.Writes, s.Writes),
		Hits: delta(e.Hits, s.Hits), Reads: delta(e.Reads, s.Reads)}
}

// ckptDelta returns the checkpoints over the window, nil when they are unknown.
func (w *Window) ckptDelta() *CkptCounters {
	if w == nil || w.Start == nil || w.End == nil || w.Start.Ckpt == nil || w.End.Ckpt == nil {
		return nil
	}
	return &CkptCounters{Timed: delta(w.End.Ckpt.Timed, w.Start.Ckpt.Timed), Requested: delta(w.End.Ckpt.Requested, w.Start.Ckpt.Requested)}
}

// NewCounters returns empty counters.
func NewCounters() *Counters { return &Counters{DB: map[string]DBCounters{}} }

// ReadCluster reads the counters that one connection sees for the whole cluster:
// pg_stat_database for each database, pg_stat_io (PG16+) and the checkpoint counts. It keeps the
// statio sums that ReadStatio read. A view that fails to answer leaves its part empty, and the
// check then judges the cumulative counters.
func (c *Counters) ReadCluster(ctx context.Context, conn *pg.Conn) {
	flushStats(ctx, conn)
	rows, err := conn.Query(ctx, `SELECT datname, COALESCE(blks_hit, 0), COALESCE(blks_read, 0), COALESCE(temp_files, 0), COALESCE(temp_bytes, 0)
		FROM pg_stat_database WHERE datname IS NOT NULL`)
	if err == nil {
		for rows.Next() {
			var name string
			var hit, read, files, bytes int64
			if rows.Scan(&name, &hit, &read, &files, &bytes) == nil {
				d := c.DB[name]
				d.BlksHit, d.BlksRead, d.TempFiles, d.TempBytes, d.HasCluster = hit, read, files, bytes, true
				c.DB[name] = d
			}
		}
		rows.Close()
	}
	if conn.Version.AtLeast(16, 0) {
		var io IOCounters
		if readIOCounters(ctx, conn, &io) == nil {
			c.IO = &io
		}
	}
	var ck CkptCounters
	if conn.QueryRow(ctx, checkpointQuery(conn.Version)).Scan(&ck.Timed, &ck.Requested) == nil {
		c.Ckpt = &ck
	}
}

// ReadStatio adds the statio sums of the database of conn. pg_statio_user_* only show the
// database of the connection, so each database needs its own read.
func (c *Counters) ReadStatio(ctx context.Context, conn *pg.Conn, db string) {
	d := c.DB[db]
	if conn.QueryRow(ctx, "SELECT SUM(idx_blks_hit), SUM(idx_blks_read) FROM pg_statio_user_indexes").Scan(&d.IdxHit, &d.IdxRead) != nil {
		return
	}
	if conn.QueryRow(ctx, "SELECT SUM(heap_blks_hit), SUM(heap_blks_read) FROM pg_statio_user_tables").Scan(&d.HeapHit, &d.HeapRead) != nil {
		return
	}
	d.HasStatio = true
	c.DB[db] = d
	flushStats(ctx, conn)
}

// flushStats makes the backend of conn write its pending statistics now (PG15+). A backend
// writes them up to some seconds later. Without this, the catalog reads of pgtuner itself land
// inside the sample window.
// src: https://www.postgresql.org/docs/current/monitoring-stats.html#MONITORING-STATS-FUNCTIONS
func flushStats(ctx context.Context, conn *pg.Conn) {
	if conn.Version.AtLeast(15, 0) {
		var x any
		_ = conn.QueryRow(ctx, "SELECT pg_stat_force_next_flush()").Scan(&x)
	}
}

// readIOCounters sums the client-backend rows of pg_stat_io in the normal context.
func readIOCounters(ctx context.Context, conn *pg.Conn, io *IOCounters) error {
	return conn.QueryRow(ctx, `SELECT COALESCE(SUM(evictions), 0)::bigint, COALESCE(SUM(fsyncs), 0)::bigint, COALESCE(SUM(writes), 0)::bigint,
		COALESCE(SUM(hits), 0)::bigint, COALESCE(SUM(reads), 0)::bigint
		FROM pg_stat_io WHERE backend_type = 'client backend' AND context = 'normal'`).Scan(&io.Evictions, &io.Fsyncs, &io.Writes, &io.Hits, &io.Reads)
}

// Wait waits for d, or until ctx ends. The connection timeout does not apply: no query runs.
func Wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
