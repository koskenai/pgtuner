package checks

import (
	"strings"
	"testing"
	"time"

	"github.com/koskenai/pgtuner/pkg/pgtuner"
)

func TestDelta(t *testing.T) {
	if got := delta(150, 100); got != 50 {
		t.Fatalf("delta(150, 100) = %d, want 50", got)
	}
	// A stats reset in the window makes the value smaller than at the start.
	if got := delta(30, 100); got != 30 {
		t.Fatalf("delta(30, 100) = %d, want 30", got)
	}
	a, b := int64(500), int64(200)
	if got := deltaPtr(&a, &b); got == nil || *got != 300 {
		t.Fatalf("deltaPtr = %v, want 300", got)
	}
	if got := deltaPtr(nil, &b); got != nil {
		t.Fatalf("deltaPtr(nil) = %v, want nil", *got)
	}
	if got := deltaPtr(&a, nil); got == nil || *got != 500 {
		t.Fatalf("deltaPtr(no start) = %v, want 500", got)
	}
}

func TestSpanPhrase(t *testing.T) {
	if got := (span{Window: 60 * time.Second}).phrase(); got != "in the last 1m0s" {
		t.Fatalf("window phrase = %q", got)
	}
	reset := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	got := (span{Reset: &reset, Now: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}).phrase()
	if got != "since the stats reset on 2026-08-01 (121 days ago)" {
		t.Fatalf("reset phrase = %q", got)
	}
	if got := (span{}).phrase(); !strings.Contains(got, "no stats reset") {
		t.Fatalf("no-reset phrase = %q", got)
	}
}

// The history says 68% but the window says 99.6%: the window wins and no warning remains.
func TestCacheWindowJudgesTheDelta(t *testing.T) {
	a, b := int64(100), int64(5)
	w := &Window{Length: time.Minute,
		Start: &Counters{DB: map[string]DBCounters{"app": {HasCluster: true, BlksHit: 2_676_000_000, BlksRead: 1_245_000_000, TempBytes: 5 << 30, HasStatio: true, IdxHit: &a, IdxRead: &b}}},
		End:   &Counters{DB: map[string]DBCounters{"app": {HasCluster: true, BlksHit: 2_676_049_800, BlksRead: 1_245_000_200, TempBytes: 5 << 30, HasStatio: true, IdxHit: &a, IdxRead: &b}}}}
	d, ok := w.dbDelta("app")
	if !ok || d.BlksHit != 49_800 || d.BlksRead != 200 || d.TempBytes != 0 || d.IdxHit == nil || *d.IdxHit != 0 {
		t.Fatalf("dbDelta = %+v, %v", d, ok)
	}
	if _, ok := w.dbDelta("other"); ok {
		t.Fatal("a database without counters must not have a delta")
	}
	// The history says 68% but the window says 99.6%: the window wins and no warning remains.
	if got := evalCacheHitRatio(d.BlksHit, d.BlksRead, span{Window: time.Minute}); len(got) != 0 {
		t.Fatalf("want no advice for 99.6%% in the window, got %+v", got)
	}
	if got := evalCacheHitRatio(2_676_049_800, 1_245_000_200, span{}); len(got) != 1 || got[0].ID != "cache.hit-ratio-low" {
		t.Fatalf("the cumulative counters must still warn, got %+v", got)
	}
	var none *Window
	if _, ok := none.dbDelta("app"); ok || none.ioDelta() != nil || none.ckptDelta() != nil {
		t.Fatal("no window must give no delta")
	}
}

func TestCacheWindowLowActivity(t *testing.T) {
	got := evalCacheHitRatio(400, 300, span{Window: time.Minute})
	if len(got) != 1 || got[0].ID != "cache.no-activity" || got[0].Level != pgtuner.Info {
		t.Fatalf("want one cache.no-activity Info, got %+v", got)
	}
	if !strings.Contains(got[0].Message, "in the last 1m0s") {
		t.Fatalf("message must name the window: %q", got[0].Message)
	}
	// Without a window the same counters are a ratio of 57%: a warning.
	if got := evalCacheHitRatio(400, 300, span{}); len(got) != 1 || got[0].Level != pgtuner.Warn {
		t.Fatalf("want a Warn without a window, got %+v", got)
	}
	hit, read := int64(10), int64(500)
	if got := evalTableHitRatio(&hit, &read, span{Window: time.Minute}); len(got) != 0 {
		t.Fatalf("a table ratio from 510 blocks in a window must give no advice, got %+v", got)
	}
}

func TestIOWindow(t *testing.T) {
	w := &Window{Length: time.Minute,
		Start: &Counters{IO: &IOCounters{Evictions: 6_562_000, Writes: 101_000, Hits: 9_000_000, Reads: 3_000_000}, Ckpt: &CkptCounters{Timed: 100, Requested: 50}},
		End:   &Counters{IO: &IOCounters{Evictions: 6_562_010, Writes: 101_002, Hits: 9_050_000, Reads: 3_000_100}, Ckpt: &CkptCounters{Timed: 101, Requested: 50}}}
	d := w.ioDelta()
	if d == nil || d.Evictions != 10 || d.Writes != 2 || d.Hits != 50_000 || d.Reads != 100 {
		t.Fatalf("ioDelta = %+v", d)
	}
	rows := []IORow{{BackendType: "client backend", Context: "normal", Evictions: d.Evictions, Writes: d.Writes, Hits: d.Hits, Reads: d.Reads}}
	if got := evalIO(rows, span{Window: time.Minute}); len(got) != 0 {
		t.Fatalf("10 evictions in the window must give no advice, got %+v", got)
	}
	cum := []IORow{{BackendType: "client backend", Context: "normal", Evictions: 6_562_010}}
	if got := evalIO(cum, span{}); !hasID(got, "io.backend-evictions") {
		t.Fatalf("the cumulative counters must still warn, got %+v", got)
	}
	if c := w.ckptDelta(); c == nil || c.Timed != 1 || c.Requested != 0 {
		t.Fatalf("ckptDelta = %+v", c)
	}
}

func TestIOWindowLowActivity(t *testing.T) {
	rows := []IORow{{BackendType: "client backend", Context: "normal", Hits: 300, Reads: 20}}
	got := evalIO(rows, span{Window: time.Minute})
	if len(got) != 1 || got[0].ID != "io.no-activity" || got[0].Level != pgtuner.Info {
		t.Fatalf("want one io.no-activity Info, got %+v", got)
	}
}

func TestCheckpointsWindowNoCheckpoint(t *testing.T) {
	got := evalCheckpoints(0, 0, 0.9, span{Window: time.Minute})
	if !hasID(got, "checkpoints.no-activity") || !strings.Contains(got[0].Message, "too short") {
		t.Fatalf("want checkpoints.no-activity for the window, got %+v", got)
	}
}

func hasID(a []pgtuner.Advice, id string) bool {
	for _, x := range a {
		if x.ID == id {
			return true
		}
	}
	return false
}
