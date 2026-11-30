package checks

import (
	"context"
	"time"

	"github.com/koskenai/pgtuner/internal/osinspect"
	"github.com/koskenai/pgtuner/internal/pg"
	"github.com/koskenai/pgtuner/pkg/pgtuner"
)

// Probe is the input a Check needs. OS is never nil (a NoopInspector stands in
// when no OS facts exist). Role.Role is RoleUnknown when detection failed.
type Probe struct {
	Conn     *pg.Conn
	Settings *pg.Settings
	Version  pg.ServerVersion
	OS       osinspect.Inspector
	// Host is the server process and its memory budget, nil when pgtuner did not find it.
	Host     *pgtuner.Host
	Now      time.Time // when zero, checks use time.Now()
	Role     pg.Role   // replication role; best-effort, never nil
	Topology pgtuner.Topology
	Flavor   pgtuner.Flavor
	// PatroniError is set when -patroni-url was given and the API did not answer as Patroni.
	PatroniError string
	// DataSize is the total size of the databases of the cluster in bytes, 0 when unknown.
	// The memory check limits its suggested cache sizes by it.
	DataSize uint64
	// Database is the database of Conn. The counter checks find their start values by it.
	Database string
	// Window holds the counters at the start of a -sample window, nil without -sample. The
	// counter checks then judge the difference over the window.
	Window *Window
}

// now returns the fixed Now for deterministic tests, or the wall clock when zero.
func (p *Probe) now() time.Time {
	if p.Now.IsZero() {
		return time.Now()
	}
	return p.Now
}

// Scope says whether a check reads cluster-wide state or per-database state.
// Under -all-databases, ClusterScope checks run once and DatabaseScope checks
// run once per user database.
type Scope int

const (
	ClusterScope Scope = iota
	DatabaseScope
)

type clusterScoped struct{}

func (clusterScoped) Scope() Scope { return ClusterScope }

type databaseScoped struct{}

func (databaseScoped) Scope() Scope { return DatabaseScope }

// Check is a single tuning check. Run must not panic. On failure it returns an
// Unknown-level Advice instead of an error.
type Check interface {
	Name() string
	Scope() Scope
	Run(ctx context.Context, p *Probe) []pgtuner.Advice
}

type Registry []Check

func (r Registry) RunAll(ctx context.Context, p *Probe) []pgtuner.Advice {
	var out []pgtuner.Advice
	for _, c := range r {
		out = append(out, c.Run(ctx, p)...)
	}
	return out
}
