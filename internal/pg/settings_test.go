package pg

import "testing"

func TestSettingsTyped(t *testing.T) {
	s := &Settings{raw: map[string]string{
		"shared_buffers": "16384",
		"fsync":          "on",
		"work_mem":       "4096",
	}}
	if v, _ := s.Int("shared_buffers"); v != 16384 {
		t.Fatalf("int got %d", v)
	}
	if !s.Bool("fsync") {
		t.Fatal("bool got false")
	}
	if _, ok := s.Get("does_not_exist"); ok {
		t.Fatal("missing key reported present")
	}

	// Float: missing key → (0, false)
	if v, ok := s.Float("does_not_exist"); ok || v != 0 {
		t.Fatal("missing key should return (0, false) for Float")
	}

	s2 := &Settings{raw: map[string]string{"completion_target": "0.9", "bad": "notanumber"}}
	if f, ok := s2.Float("completion_target"); !ok || f != 0.9 {
		t.Fatalf("Float got (%v, %v)", f, ok)
	}
	if _, ok := s2.Float("bad"); ok {
		t.Fatal("non-numeric should return ok=false for Float")
	}
}

func TestSettingsSource(t *testing.T) {
	s := &Settings{raw: map[string]string{"shared_buffers": "16384"},
		src: map[string]settingSource{"shared_buffers": {source: "command line", display: "128MB", restart: true}, "max_wal_size": {source: "configuration file", file: "/etc/postgresql/postgresql.conf"}}}
	if so, f := s.Source("shared_buffers"); so != "command line" || f != "" {
		t.Fatalf("Source(shared_buffers) = %q, %q", so, f)
	}
	if so, f := s.Source("max_wal_size"); so != "configuration file" || f != "/etc/postgresql/postgresql.conf" {
		t.Fatalf("Source(max_wal_size) = %q, %q", so, f)
	}
	if so, f := NewSettings(nil).Source("x"); so != "" || f != "" {
		t.Fatal("an unknown setting has no source")
	}
}

func TestSettingsReadAndShow(t *testing.T) {
	s := &Settings{raw: map[string]string{"shared_buffers": "16384", "work_mem": "4096"},
		src: map[string]settingSource{"shared_buffers": {source: "configuration file", display: "128MB", restart: true}}}
	s.Int("shared_buffers")
	s.Get("not_a_setting")
	if got := s.Read(); len(got) != 1 || got[0] != "shared_buffers" {
		t.Fatalf("Read() = %v, want [shared_buffers]", got)
	}
	if v, r := s.Show("shared_buffers"); v != "128MB" || !r {
		t.Fatalf("Show(shared_buffers) = %q, %v", v, r)
	}
	if v, r := s.Show("work_mem"); v != "4096" || r {
		t.Fatalf("Show(work_mem) = %q, %v", v, r)
	}
}
