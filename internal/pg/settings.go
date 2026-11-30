package pg

import (
	"context"
	"strconv"
	"strings"
)

// Settings is a cached snapshot of pg_settings (name -> setting value).
type Settings struct {
	raw map[string]string
	src map[string]settingSource
}

// settingSource is where the current value of a setting comes from.
type settingSource struct{ source, file string }

// LoadSettings reads pg_settings. sourcefile is NULL for a role without the
// pg_read_all_settings privilege, and then stays empty.
// src: https://www.postgresql.org/docs/current/view-pg-settings.html
func LoadSettings(ctx context.Context, c *Conn) (*Settings, error) {
	rows, err := c.Query(ctx, "SELECT name, setting, COALESCE(source, ''), COALESCE(sourcefile, '') FROM pg_settings")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[string]string, 350)
	src := make(map[string]settingSource, 350)
	for rows.Next() {
		var n, v, so, f string
		if err := rows.Scan(&n, &v, &so, &f); err != nil {
			return nil, err
		}
		m[n] = v
		src[n] = settingSource{so, f}
	}
	return &Settings{raw: m, src: src}, rows.Err()
}

// Source returns pg_settings.source of a setting, such as "default", "configuration file" or
// "command line", and pg_settings.sourcefile when the role may read it.
func (s *Settings) Source(name string) (source, file string) {
	x := s.src[name]
	return x.source, x.file
}

// Get returns the raw setting value and whether it was present.
func (s *Settings) Get(name string) (string, bool) { v, ok := s.raw[name]; return v, ok }

// Int parses the setting as an int64; ok is false if absent or non-numeric.
func (s *Settings) Int(name string) (int64, bool) {
	v, ok := s.raw[name]
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil
}

// Bool reports whether the setting equals "on". An absent key returns false.
// Use Get when absence matters.
func (s *Settings) Bool(name string) bool { return s.raw[name] == "on" }

// Float parses the setting as a float64; ok is false if absent or non-numeric.
func (s *Settings) Float(name string) (float64, bool) {
	v, ok := s.raw[name]
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil
}

// NewSettings builds a Settings snapshot from a name->value map.
func NewSettings(raw map[string]string) *Settings { return &Settings{raw: raw} }

// HasPrefix reports whether any setting name starts with prefix.
func (s *Settings) HasPrefix(prefix string) bool {
	for name := range s.raw {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
