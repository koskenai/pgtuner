// Package tuner runs a full tuning analysis and returns a Report.
package tuner

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"time"

	"github.com/koskenai/pgtuner/internal/checks"
	"github.com/koskenai/pgtuner/internal/osinspect"
	"github.com/koskenai/pgtuner/internal/patroni"
	"github.com/koskenai/pgtuner/internal/pg"
	"github.com/koskenai/pgtuner/internal/target"
	"github.com/koskenai/pgtuner/pkg/pgtuner"
)

// pgOptions maps the public options to connection options.
func pgOptions(o pgtuner.Options) pg.Options {
	return pg.Options{DSN: o.DSN, StatementTimeout: o.StatementTimeout}
}

// Analyze connects to PostgreSQL, runs the checks, and returns a Report.
func Analyze(ctx context.Context, o pgtuner.Options) (*pgtuner.Report, error) {
	for _, p := range o.Ignore {
		if err := pgtuner.ValidateIDPattern(p); err != nil {
			return nil, err
		}
	}
	// Validate the check names before any connection, so a typo fails fast.
	all, err := checks.Default().Select(o.Only, o.Skip)
	if err != nil {
		return nil, err
	}

	opts := pgOptions(o)
	var ctr *target.Container
	if o.Container != "" {
		c, err := openContainer(ctx, o, &opts)
		if err != nil {
			return nil, err
		}
		ctr = &c
	}
	conn, err := pg.Connect(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	settings, err := pg.LoadSettings(ctx, conn)
	if err != nil {
		return nil, fmt.Errorf("load settings: %w", err)
	}

	var inspector osinspect.Inspector = osinspect.NoopInspector{}
	var host *pgtuner.Host
	if o.OSInspect && runtime.GOOS == "linux" {
		inspector = osinspect.LocalInspector{}
		pid := conn.PID
		if pid == 0 && ctr != nil {
			pid = ctr.PID
		}
		if pid > 0 {
			if host = describeHost(pid, ctr, inspector); host != nil {
				inspector = hostInspector{Inspector: inspector, h: host}
			}
		}
	}

	// Best effort: on error the role stays RoleUnknown.
	// src: https://www.postgresql.org/docs/current/functions-admin.html (pg_is_in_recovery)
	// src: https://www.postgresql.org/docs/current/monitoring-stats.html (pg_stat_replication)
	role, _ := pg.DetectRole(ctx, conn)
	topology := pg.DetectTopology(ctx, conn, role, settings)
	flavor := pg.DetectFlavor(ctx, conn, settings)
	patroniErr := ""
	if o.PatroniURL != "" {
		patroniErr = applyPatroni(ctx, &topology, o.PatroniURL)
	}

	baseProbe := &checks.Probe{
		Conn:         conn,
		Settings:     settings,
		Version:      conn.Version,
		OS:           inspector,
		Host:         host,
		Now:          o.Now,
		Role:         role,
		Topology:     topology,
		Flavor:       flavor,
		PatroniError: patroniErr,
	}

	if o.Sample < 0 || o.Sample > checks.MaxSample {
		return nil, fmt.Errorf("the sample window is 0 to %s", checks.MaxSample)
	}
	var advice []pgtuner.Advice
	var dbNames []string
	sizes := readDBSizes(ctx, conn)
	if sizes != nil {
		baseProbe.DataSize = sizes.Total
	}
	var db string
	_ = conn.QueryRow(ctx, "SELECT current_database()").Scan(&db)
	baseProbe.Database = db
	if o.AllDatabases {
		dbNames, err = pg.ListUserDatabases(ctx, conn)
		if err != nil {
			return nil, fmt.Errorf("list databases: %w", err)
		}
	}
	if o.Sample > 0 {
		start := readCounters(ctx, conn, opts, db, dbNames, true)
		if err := checks.Wait(ctx, o.Sample); err != nil {
			return nil, fmt.Errorf("sample window: %w", err)
		}
		end := readCounters(ctx, conn, opts, db, dbNames, false)
		baseProbe.Window = &checks.Window{Length: o.Sample, Start: start, End: end}
	}
	if !o.AllDatabases {
		advice = all.RunAll(ctx, baseProbe)
		n, tables := readTables(ctx, conn, db)
		addTables(sizes, db, n, tables)
	} else {
		// Cluster-wide checks run once. Per-database checks run on each user database over its own connection.
		cluster := checks.ClusterWide().Filter(o.Only, o.Skip)
		perDB := checks.PerDatabase().Filter(o.Only, o.Skip)
		advice = cluster.RunAll(ctx, baseProbe)

		for _, db := range dbNames {
			dbAdvice, err := analyzeDatabase(ctx, opts, db, inspector, host, o.Now, role, perDB, sizes, baseProbe.Window, settings)
			if err != nil {
				// Report an Unknown so the other databases still get analyzed.
				advice = append(advice, dbFailureAdvice(db, err))
				continue
			}
			advice = append(advice, dbAdvice...)
		}
	}

	advice = checks.AdaptToEnvironment(advice, settings, topology, flavor)
	port, ok := settings.Int("port")
	if !ok || port == 0 {
		port = 5432
	}
	advice = adaptContainerExposure(advice, host, int(port), pgExposureIDs, "In a container, keep listen_addresses='*': the other containers connect over the network of the container. Do not set it to localhost.")
	advice, ignored := pgtuner.FilterIgnored(advice, o.Ignore)
	// A setting change says where the current value comes from.
	for i := range advice {
		if c := advice[i].Change; c != nil && c.Kind == pgtuner.FixSetting {
			c.Source, c.SourceFile = settings.Source(c.Setting)
		}
	}
	// A task names the database of its finding.
	for i := range advice {
		if c := advice[i].Change; c != nil && c.Kind == pgtuner.FixTask && c.Params != nil && c.Params["database"] == "" {
			if advice[i].Database != "" {
				c.Params["database"] = advice[i].Database
			} else {
				c.Params["database"] = db
			}
		}
	}

	rep := pgtuner.NewReport(conn.Version.String(), advice)
	rep.Topology = &topology
	rep.Flavor = &flavor
	rep.Ignored = ignored
	rep.Databases = dbNames
	rep.Host = host
	rep.Sizes = sizes
	rep.WindowSeconds = int(o.Sample.Round(time.Second) / time.Second)
	rep.Settings = map[string]pgtuner.Setting{}
	for _, name := range settings.Read() {
		v, restart := settings.Show(name)
		so, _ := settings.Source(name)
		rep.Settings[name] = pgtuner.Setting{Value: v, Source: so, Restart: restart}
	}
	return rep, nil
}

// readCounters reads the cumulative counters for a sample window: the cluster views once, and
// the statio views of each analyzed database over its own connection. A new connection reads
// the catalog, and that I/O must stay out of the window. So at the start (statioFirst) the cluster
// views come last, and at the end they come first, right after the wait.
func readCounters(ctx context.Context, conn *pg.Conn, opts pg.Options, db string, dbNames []string, statioFirst bool) *checks.Counters {
	c := checks.NewCounters()
	if !statioFirst {
		c.ReadCluster(ctx, conn)
	}
	c.ReadStatio(ctx, conn, db)
	for _, name := range dbNames {
		if name == db {
			continue
		}
		dc, err := pg.ConnectDB(ctx, opts, name)
		if err != nil {
			// The database then gets the cumulative counters. analyzeDatabase reports the failure.
			continue
		}
		c.ReadStatio(ctx, dc, name)
		dc.Close(ctx)
	}
	if statioFirst {
		c.ReadCluster(ctx, conn)
	}
	return c
}

// applyPatroni asks the Patroni REST API for the member list. On success it
// makes the Patroni match certain and returns "". On failure it returns the
// reason and leaves the topology as the SQL probes found it.
func applyPatroni(ctx context.Context, t *pgtuner.Topology, rawURL string) string {
	base, err := patroni.BaseURL(rawURL)
	if err != nil {
		return err.Error()
	}
	cl, err := patroni.Fetch(ctx, base)
	if err != nil {
		return err.Error()
	}
	evidence := []string{fmt.Sprintf("the REST API at %s lists cluster %q", base, cl.Scope)}
	if t.Manager != nil {
		evidence = append(evidence, t.Manager.Evidence...)
	}
	t.Manager = &pgtuner.Manager{Name: "patroni", Confidence: "certain", Evidence: evidence, Paused: cl.Paused}
	t.Members = nil
	for _, m := range cl.Members {
		mem := pgtuner.Member{
			Name: m.Name, Host: m.Host, Port: m.Port, Role: m.Role,
			State: m.State, Timeline: m.Timeline,
			Active: m.State == "running" || m.State == "streaming",
		}
		if m.LagBytes >= 0 {
			lag := m.LagBytes
			mem.LagBytes = &lag
		}
		t.Members = append(t.Members, mem)
	}
	return ""
}

// dbFailureAdvice builds the Unknown advice for a database that failed to connect or load settings.
func dbFailureAdvice(db string, err error) pgtuner.Advice {
	return pgtuner.Advice{
		ID:       "analysis.database-failed",
		Level:    pgtuner.Unknown,
		Section:  "Per-Database",
		Title:    "Database analysis failed",
		Message:  fmt.Sprintf("Cannot analyze database %q: %v", db, err),
		Database: db,
	}
}

// analyzeDatabase runs the per-database registry on one database and tags the advice with its name.
func analyzeDatabase(ctx context.Context, opts pg.Options, db string, inspector osinspect.Inspector, host *pgtuner.Host, now time.Time, role pg.Role, perDB checks.Registry, sizes *pgtuner.Sizes, win *checks.Window, seen *pg.Settings) ([]pgtuner.Advice, error) {
	dbConn, err := pg.ConnectDB(ctx, opts, db)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer dbConn.Close(ctx)

	dbSettings, err := pg.LoadSettings(ctx, dbConn)
	if err != nil {
		return nil, fmt.Errorf("load settings: %w", err)
	}

	probe := &checks.Probe{
		Conn:     dbConn,
		Settings: dbSettings,
		Version:  dbConn.Version,
		OS:       inspector,
		Host:     host,
		Now:      now,
		Role:     role,
		Database: db,
		Window:   win,
	}
	advice := perDB.RunAll(ctx, probe)
	// The report gives the cluster value of each setting that a per-database check read.
	if seen != nil {
		for _, name := range dbSettings.Read() {
			seen.Get(name)
		}
	}
	n, tables := readTables(ctx, dbConn, db)
	addTables(sizes, db, n, tables)
	for i := range advice {
		advice[i].Database = db
	}
	return advice, nil
}

// rePGSocket matches the socket file of the postmaster and gives its port.
var rePGSocket = regexp.MustCompile(`/\.s\.PGSQL\.([0-9]+)$`)

// openContainer reads the container of o.Container and points the connection to the socket of
// the server inside it, as POSTGRES_USER (or o.User) on POSTGRES_DB or postgres.
func openContainer(ctx context.Context, o pgtuner.Options, opts *pg.Options) (target.Container, error) {
	if runtime.GOOS != "linux" {
		return target.Container{}, fmt.Errorf("-container works only on Linux")
	}
	sock := o.DockerSocket
	if sock == "" {
		sock = "/var/run/docker.sock"
	}
	c, err := target.Docker(ctx, sock, o.Container)
	if err != nil {
		return c, err
	}
	s := target.Sockets(c.PID, rePGSocket)
	if len(s) == 0 {
		return c, fmt.Errorf("container %s has no PostgreSQL socket file. Set unix_socket_directories in the container, or connect to its port with -host", c.Name)
	}
	port, _ := strconv.Atoi(rePGSocket.FindStringSubmatch(s[0])[1])
	opts.Host, opts.Port = filepath.Dir(s[0]), uint16(port)
	opts.User = o.User
	if opts.User == "" {
		opts.User = c.Env["POSTGRES_USER"]
	}
	if opts.User == "" {
		opts.User = "postgres"
	}
	opts.Database = c.Env["POSTGRES_DB"]
	if opts.Database == "" {
		opts.Database = "postgres"
	}
	if o.ContainerAuth {
		pw, ok := c.PostgresPassword()
		if !ok {
			return c, fmt.Errorf("container %s has no POSTGRES_PASSWORD or POSTGRES_PASSWORD_FILE: connect without -container-auth", c.Name)
		}
		opts.Password = pw
	}
	return c, nil
}

// describeHost reads the cgroup of the server process, the other processes and the memory budget.
func describeHost(pid int, c *target.Container, insp osinspect.Inspector) *pgtuner.Host {
	m, err := insp.Memory()
	if err != nil || m.TotalBytes == 0 {
		return nil
	}
	cg, ver := target.Cgroup(pid)
	h := &pgtuner.Host{PID: pid, Cgroup: cg, MemTotal: m.TotalBytes, MemLimit: target.MemLimit(cg, ver), CPULimit: target.CPULimit(cg, ver)}
	if c != nil {
		h.Container, h.Image, h.Ports = c.Name, c.Image, c.Ports
		if c.MemLimit > 0 && (h.MemLimit == 0 || c.MemLimit < h.MemLimit) {
			h.MemLimit = c.MemLimit
		}
	}
	u := target.Others(cg, pid)
	h.OtherRSS = u.Total
	for _, g := range u.Top(5) {
		h.Others = append(h.Others, pgtuner.Consumer{Name: g.Name, RSS: g.RSS})
	}
	h.Budget, h.Dedicated = target.Budget(h.MemTotal, h.MemLimit, h.OtherRSS)
	return h
}

// hostInspector gives the checks the limits of the server process in place of the limits of
// the cgroup of pgtuner.
type hostInspector struct {
	osinspect.Inspector
	h *pgtuner.Host
}

func (i hostInspector) EffectiveMemoryBytes() (uint64, bool, error) {
	return i.h.Budget, i.h.Budget < i.h.MemTotal, nil
}

func (i hostInspector) EffectiveCPUs() (float64, bool, error) {
	n := float64(runtime.NumCPU())
	if i.h.CPULimit > 0 && i.h.CPULimit < n {
		return i.h.CPULimit, true, nil
	}
	return n, false, nil
}

func (i hostInspector) Environment() (osinspect.Environment, error) {
	e, err := i.Inspector.Environment()
	if i.h.Container != "" {
		e.Kind = osinspect.EnvDocker
	}
	return e, err
}
