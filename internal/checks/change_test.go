package checks

import (
	"context"
	"fmt"
	"testing"

	"github.com/koskenai/pgtuner/internal/pg"
	"github.com/koskenai/pgtuner/pkg/pgtuner"
)

func TestSuggestSharedBuffers(t *testing.T) {
	const budget = uint64(864) * gib / 10 // 86.4 GiB
	cases := []struct {
		name         string
		budget, data uint64
		want         string
	}{
		{"real review: 1.6 GiB of data", budget, 16 * gib / 10, "3GB"},
		{"no data size: 25% of the budget", 16 * gib, 0, "4GB"},
		{"data larger than 25% of the budget", 16 * gib, 10 * gib, "4GB"},
		{"tiny data: one whole GiB", 64 * gib, 10 * mib, "1GB"},
		{"small budget: 25% wins", 2 * gib, 10 * mib, "512MB"},
	}
	for _, c := range cases {
		if got := PGSize(SuggestSharedBuffers(c.budget, c.data)); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestSuggestEffectiveCache(t *testing.T) {
	if got := PGSize(SuggestEffectiveCache(16*gib, 0, 4*gib)); got != "12GB" {
		t.Errorf("no data: got %s, want 12GB", got)
	}
	if got := PGSize(SuggestEffectiveCache(864*gib/10, 16*gib/10, 3*gib)); got != "5GB" {
		t.Errorf("real review: got %s, want 5GB", got)
	}
	if got := PGSize(SuggestEffectiveCache(64*gib, 10*mib, 2*gib)); got != "2GB" {
		t.Errorf("minimum shared_buffers: got %s, want 2GB", got)
	}
}

func TestPGSize(t *testing.T) {
	for b, want := range map[uint64]string{128 * mib: "128MB", 3 * gib: "3GB", 1536 * mib: "1536MB", 64 * 1024: "64kB"} {
		if got := PGSize(b); got != want {
			t.Errorf("PGSize(%d) = %s, want %s", b, got, want)
		}
	}
}

// The first real review: shared_buffers 128MB, budget 86.4 GiB, 1.6 GiB of data.
func TestSharedBuffersChangeRealReview(t *testing.T) {
	p := &Probe{
		Settings: pg.NewSettings(map[string]string{"shared_buffers": fmt.Sprint(128 * 1024 / 8)}),
		OS:       fakeOSWithRAM(864 * gib / 10),
		Version:  pg.ServerVersion{Major: 17},
		DataSize: 16 * gib / 10,
	}
	var low *pgtuner.Advice
	for _, a := range (MemoryCheck{}).Run(context.Background(), p) {
		if a.ID == "memory.shared-buffers-low" {
			low = &a
		}
	}
	if low == nil || low.Change == nil {
		t.Fatalf("no change on memory.shared-buffers-low")
	}
	c := low.Change
	if c.Kind != pgtuner.FixSetting || c.Setting != "shared_buffers" || c.Current != "128MB" || c.Suggested != "3GB" || !c.Restart {
		t.Errorf("change = %+v", *c)
	}
}

// A cache that holds 1.5 × the data is not low, even when it is a small part of the budget.
func TestSharedBuffersHoldsData(t *testing.T) {
	p := &Probe{
		Settings: pg.NewSettings(map[string]string{"shared_buffers": fmt.Sprint(128 * 1024 / 8)}),
		OS:       fakeOSWithRAM(64 * gib),
		Version:  pg.ServerVersion{Major: 17},
		DataSize: 50 * mib,
	}
	for _, a := range (MemoryCheck{}).Run(context.Background(), p) {
		if a.ID == "memory.shared-buffers-low" {
			t.Fatalf("got memory.shared-buffers-low for a cache that holds the data")
		}
	}
}

func TestDeadTuplesTask(t *testing.T) {
	got := evalDeadTuples([]DeadTupleRow{
		{SchemaName: "public", RelName: "a", DeadTuples: 500, LiveTuples: 100},
		{SchemaName: "platform", RelName: "events", DeadTuples: 7957, LiveTuples: 1000},
	}, 50, 0.2)
	if len(got) != 1 || got[0].Change == nil {
		t.Fatalf("no task: %+v", got)
	}
	c := got[0].Change
	if c.Kind != pgtuner.FixTask || c.Recipe != "postgres.vacuum_analyze" || c.Params["table"] != "platform.events" {
		t.Errorf("task = %+v", *c)
	}
}

// parsePGSize reads a size that PGSize wrote.
func parsePGSize(t *testing.T, v string) uint64 {
	t.Helper()
	var n uint64
	var unit string
	if _, err := fmt.Sscanf(v, "%d%s", &n, &unit); err != nil {
		t.Fatalf("parse %q: %v", v, err)
	}
	switch unit {
	case "GB":
		return n * gib
	case "MB":
		return n * mib
	case "kB":
		return n * 1024
	}
	t.Fatalf("unit of %q", v)
	return 0
}

// TestApplyingTheChangeClearsTheFinding applies the suggested value of each setting change and
// runs the check again. The finding of the change must go away.
func TestApplyingTheChangeClearsTheFinding(t *testing.T) {
	cases := []struct {
		name         string
		budget, data uint64
		sb, ec       uint64
	}{
		{"prod review: 86.4 GiB budget, 1.6 GiB data", 864 * gib / 10, 16 * gib / 10, 128 * mib, 4 * gib},
		{"data larger than the budget", 16 * gib, 100 * gib, 128 * mib, 4 * gib},
		{"unknown data size", 32 * gib, 0, 128 * mib, 4 * gib},
		{"small data", 64 * gib, 50 * mib, 128 * mib, 128 * mib},
		{"small host", 2 * gib, 10 * gib, 128 * mib, 512 * mib},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := map[string]string{
				"shared_buffers":       fmt.Sprint(tc.sb / 8192),
				"effective_cache_size": fmt.Sprint(tc.ec / 8192),
				"maintenance_work_mem": fmt.Sprint(kbPerGiB),
			}
			run := func() []pgtuner.Advice {
				p := &Probe{Settings: pg.NewSettings(settings), OS: fakeOSWithRAM(tc.budget), Version: pg.ServerVersion{Major: 17}, DataSize: tc.data}
				return MemoryCheck{}.Run(context.Background(), p)
			}
			fixed := map[string]bool{}
			for _, a := range run() {
				if c := a.Change; c != nil && c.Kind == pgtuner.FixSetting {
					settings[c.Setting] = fmt.Sprint(parsePGSize(t, c.Suggested) / 8192)
					fixed[a.ID] = true
				}
			}
			for _, a := range run() {
				if fixed[a.ID] {
					t.Errorf("%s fires again after its change: %s", a.ID, a.Message)
				}
				if a.Change != nil {
					t.Errorf("%s suggests %s=%s after the changes", a.ID, a.Change.Setting, a.Change.Suggested)
				}
			}
		})
	}
}

// TestEffectiveCacheAtTargetIsQuiet is the prod case: effective_cache_size=5GB and
// shared_buffers=3GB for 1.6 GiB of data give no memory finding at level info or above.
func TestEffectiveCacheAtTargetIsQuiet(t *testing.T) {
	p := &Probe{
		Settings: pg.NewSettings(map[string]string{"shared_buffers": fmt.Sprint(3 * gib / 8192), "effective_cache_size": fmt.Sprint(5 * gib / 8192), "maintenance_work_mem": fmt.Sprint(kbPerGiB)}),
		OS:       fakeOSWithRAM(864 * gib / 10), Version: pg.ServerVersion{Major: 17}, DataSize: 16 * gib / 10,
	}
	for _, a := range (MemoryCheck{}).Run(context.Background(), p) {
		if a.ID == "memory.effective-cache-size-low" || a.ID == "memory.shared-buffers-low" {
			t.Fatalf("%s: %s", a.ID, a.Message)
		}
	}
}
