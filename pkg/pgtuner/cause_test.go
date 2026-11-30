package pgtuner

import "testing"

func TestLinkCauses(t *testing.T) {
	fix := &Fix{Kind: FixSetting, Setting: "x"}
	in := []Advice{
		{ID: "memory.shared-buffers-low", Level: Warn, Change: &Fix{Kind: FixSetting, Setting: "shared_buffers"}},
		{ID: "io.backend-evictions", Level: Warn, Change: fix},
		{ID: "io.backend-writes-high", Level: Warn},
		{ID: "cache.hit-ratio-low", Level: Warn, Database: "app"},
		{ID: "cache.hit-ratio-low", Level: OK},
		{ID: "environment.shared-host", Level: Warn},
	}
	out := NewReport("17", in).Advice
	for i, want := range []string{"", "memory.shared-buffers-low", "memory.shared-buffers-low", "memory.shared-buffers-low", "", ""} {
		if out[i].Cause != want {
			t.Errorf("%s: cause %q, want %q", out[i].ID, out[i].Cause, want)
		}
	}
	if out[1].Change != nil {
		t.Errorf("a finding with a cause keeps its change")
	}
	if out[0].Change == nil {
		t.Errorf("the cause lost its change")
	}
}

func TestNoCauseWithoutRoot(t *testing.T) {
	out := LinkCauses([]Advice{{ID: "io.backend-evictions", Level: Warn}, {ID: "memory.shared-buffers-low", Level: OK}})
	if out[0].Cause != "" {
		t.Errorf("cause set although the root finding is not a problem")
	}
}
