<p align="center">
  <a href="https://kosken.ai"><picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/banner-dark.svg">
    <img alt="pgtuner: tuning advice for PostgreSQL 14 to 18. By Kosken, kosken.ai" src=".github/assets/banner-light.svg" width="100%">
  </picture></a>
</p>

<p align="center">
  <a href="https://github.com/koskenai/pgtuner/releases"><img alt="Release" src="https://img.shields.io/github/v/release/koskenai/pgtuner?sort=semver&color=b04a22"></a>
  <a href="https://github.com/koskenai/pgtuner/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/koskenai/pgtuner/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-2a231c"></a>
  <a href="https://kosken.ai"><img alt="Made by Kosken" src="https://img.shields.io/badge/made%20by-Kosken-e7a07a"></a>
</p>

pgtuner is a command-line advisor for PostgreSQL 14 to 18. You point it at a running server. It reads the settings and the runtime statistics and runs 23 groups of checks. Then it tells you what to change and why.

- **Findings with a reason.** Each finding has a severity (`ok`, `info`, `todo`, `warn`, `bad`). The message names the setting and its current value and says what to change. A link goes to the PostgreSQL documentation page for it.
- **A grade.** The report ends with a grade from A to F. You can see at a glance if a server got better or worse.
- **Where the server sits.** pgtuner shows if the server is a primary, a standby or a cascading standby, which nodes replicate from it, and how far they lag. It shows if Patroni, repmgr, pg_auto_failover or Citus manages the cluster. It shows if the server is a hosted service such as RDS, Cloud SQL, Azure, Neon or AlloyDB. Then it does not tell you to edit a setting you cannot reach.
- **Made for pipelines.** Every finding has a stable ID. You can ignore one finding or a group, set the level that fails a build, and compare two reports. The output is terminal text, JSON, CSV or Markdown.
- **Safe on production.** pgtuner only reads. The session is read-only and every query has a time limit. pgtuner never changes a setting.

## Install

Download a binary, a `.deb` or a `.rpm` from the [releases page](https://github.com/koskenai/pgtuner/releases). Each release has a `SHA256SUMS` file.

You can also build it. You need Go 1.25 or later:

```bash
go install github.com/koskenai/pgtuner/cmd/pgtuner@latest
```

The database user needs `pg_monitor` membership or equivalent read access. Some findings need more. Reading `pg_control_system()` for the system identifier needs a grant outside superuser, and `pg_stat_activity` shows other users' sessions only to `pg_read_all_stats`. Without those, the matching field is empty and the rest of the report still works.

## Quick start

```bash
pgtuner -dsn 'postgres://analyst@db.example.com:5432/mydb'
```

The password comes from `PGPASSWORD` or `~/.pgpass`, like any libpq client.

```
PostgreSQL Tuning Report, server 17.11

=== Warn (1) ===
  (Connection)
  [warn]  SSL disabled: ssl=off. The server transmits all client traffic (including passwords) in plaintext.
          Detail: Enable SSL to encrypt client-server traffic.
          Ref:    https://www.postgresql.org/docs/current/runtime-config-connection.html

Summary:  9 ok  24 info  0 todo  1 warn  0 bad  0 unknown   Grade: B
```

That output comes from `pgtuner -min-level warn`. On a terminal the report opens with a colored banner and lists the worst findings first. Findings go in groups by level: Bad, Warn, Todo, Info, OK.

A server in a Docker container, from the Docker host, as root. pgtuner finds the socket of the server inside the container and connects as `POSTGRES_USER`, or `postgres`. The official image trusts the local socket, so no password is necessary. When a different user owns the socket, for example `postgres`, pgtuner connects with the user and group of that owner. A server with peer authentication for local connections then accepts the `postgres` user:

```bash
pgtuner -container shop-db -os-inspect -all-databases
```

## Options

| Flag | Default | Meaning |
|------|---------|---------|
| `-dsn` | | libpq connection string, such as `postgres://user@host:5432/db` |
| `-host`, `-port`, `-user`, `-dbname` | port `5432` | Build a connection from parts when `-dsn` is empty. A `-host` that starts with `/` is a Unix socket directory, such as `/var/run/postgresql` |
| `-format` | `terminal` | `terminal` (alias `text`), `json`, `csv` or `markdown` (alias `md`). Case-insensitive |
| `-sort` | `auto` | `auto` sorts by severity on a terminal and by section in the other formats. `section` and `severity` force one |
| `-ids` | off | Print each finding's ID in terminal output, so you can copy it into `-ignore` |
| `-min-level` | `ok` | Show advice at this level or worse: `ok`, `info`, `todo`, `warn`, `bad`, `unknown`. The summary and grade still count everything |
| `-color` | `auto` | `auto` colors only on a terminal. `always` forces color, for `less -R`. `never` turns it off. `NO_COLOR` also turns it off |
| `-no-color` | off | Same as `-color never` |
| `-only`, `-skip` | | Run only these checks, or leave these out. Comma-separated names from `-list-checks`. A wrong name is an error |
| `-ignore` | | Drop findings by ID. Comma-separated, `*` allowed, such as `connection.*`. See [Finding IDs](#finding-ids-and-ignoring-findings) |
| `-fail-on` | `bad` | Exit with code 1 when a finding is at this level or worse: `none`, `info`, `todo`, `warn` or `bad` |
| `-timeout` | `30s` | Time limit for each query. `0` turns the limit off |
| `-sample` | `0` | Judge the cumulative counters over a window of this length, such as `60s`, instead of since the last stats reset. See [Sample window](#sample-window). The longest window is `10m` |
| `-all-databases` | off | Run per-database checks on every connectable, non-template database. Cluster-wide checks run once |
| `-container` | | Name or ID of a Docker container that runs the server. pgtuner reads the container from the Docker API and connects to the socket of the server inside it. Run it as root on the Docker host |
| `-container-auth` | off | With `-container`: connect with `POSTGRES_PASSWORD` of the container, or the file of `POSTGRES_PASSWORD_FILE`. The password stays in memory and is not in the report |
| `-docker-socket` | `/var/run/docker.sock` | Unix socket of the Docker API |
| `-os-inspect` | off | Read host memory and sysctl values. Linux only. Run it on the database host |
| `-patroni-url` | | Patroni REST API, such as `http://pg1:8008`. Lists the members and makes the Patroni match certain |
| `-diff` | | Compare two JSON reports: `pgtuner -diff old.json new.json` |
| `-list-checks` | | Print the check names and exit |
| `-list-rules` | | Print the finding IDs that `-ignore` accepts and exit |
| `-version` | | Print the version, commit, Go version and platform, and exit |

When `-dsn` is empty, pgtuner builds one from `-host`, `-port`, `-user` and `-dbname`. The password, SSL mode and other parameters come from the `PG*` environment variables and `~/.pgpass`. Flags can come before or after file names.

### Exit codes

| Code | Meaning |
|------|---------|
| 0 | Analysis finished. No finding at the `-fail-on` level or worse |
| 1 | Analysis finished. At least one finding at the `-fail-on` level or worse |
| 2 | pgtuner failed: bad flag, no connection, and so on |

The default `-fail-on bad` keeps the old behavior. Findings that are `unknown` never set code 1. The exit code uses every finding that `-ignore` keeps, even when `-min-level` hides some of them.

```bash
pgtuner -dsn "$DB_DSN" -fail-on warn -format json > report.json || echo "warn or worse found"
```

## Safe on production

pgtuner only reads. To make that true by construction, each session it opens:

- sets `default_transaction_read_only = on`, so a write fails
- sets `statement_timeout` to 30 seconds (change it with `-timeout`) and `lock_timeout` to 5 seconds, so a heavy catalog query cannot hold the server
- names itself `pgtuner` in `pg_stat_activity`, unless your DSN sets `application_name`

pgtuner sends these as `SET` commands after it connects, not as startup parameters, because a connection pooler such as PgBouncer can reject startup parameters. If a hosted service refuses a `SET`, that session runs without the limit and the report still works. When a query hits the timeout, the check reports an `unknown` finding and the other checks go on.

## Where is this server in the cluster?

Every report includes a Topology section, and the JSON report has `topology` and `flavor` objects. pgtuner reads them from the server it connects to. It does not connect to other nodes.

| Question | How pgtuner answers it |
|----------|------------------------|
| Primary or standby? | `pg_is_in_recovery()` and `pg_stat_replication` |
| Who feeds this standby? | `pg_stat_wal_receiver`, then `primary_conninfo`. pgtuner reads only the host, port and node name from `primary_conninfo`. It never stores the password |
| Who replicates from this server? | `pg_stat_replication`: name, address, state and sync state |
| Is this a cascading standby? | A standby that has its own downstream nodes |
| Are two nodes in the same cluster? | They share `system_identifier` |
| Did a failover happen? | The `timeline` number goes up on each promotion |
| Which tool manages it? | See below |
| Which distribution is it? | `version()`, `server_version`, provider settings and roles, and `aurora_version()` |

**Cluster managers.** Three of them have a catalog that pgtuner can read, so a match is `certain` and the report lists the members from that catalog:

- repmgr: the table `repmgr.nodes`
- pg_auto_failover: the table `pgautofailover.node`, on the monitor database
- Citus: the table `pg_dist_node`

Patroni keeps its state in etcd, Consul or ZooKeeper, not in PostgreSQL. Without help, pgtuner looks for its marks: sessions named `Patroni heartbeat`, and a replication slot named like the standby that uses it. A match is then `probable` or `possible`, and the report says it is a guess.

Give it the REST API with `-patroni-url http://pg1:8008` and the match becomes `certain`. pgtuner then lists every member with its role, state and timeline, and it warns when:

- no member is the leader
- a member is not running or streaming
- Patroni is in pause mode, so it does not fail over by itself

pgtuner sends one `GET /cluster`, with a 5 second limit. It does not follow redirects and does not send credentials.

Sometimes Patroni or a hosted service controls the settings. Then pgtuner adds one sentence to each advice that tells you to change a setting. The sentence says to use `patronictl edit-config`, or the provider's parameter settings, instead of `ALTER SYSTEM`.

**Distributions.** pgtuner names Aurora, RDS, Cloud SQL, AlloyDB, Azure, Supabase, Neon, YugabyteDB, CockroachDB, Greenplum and EDB. It also lists the `timescaledb` and `citus` extensions and the packager text in `server_version`, for example `Ubuntu 17.11-1.pgdg22.04+2`. On a hosted service the report warns that `ALTER SYSTEM` and kernel advice may not apply.

What the tests cover:

| Part | Tested against |
|------|----------------|
| Roles, cascade, upstream, downstream, system identifier, timeline | A live Patroni 4.1.5 cluster of three nodes with etcd 3.5, one node cascading from another, before and after a switchover |
| Patroni marks and the REST API | The same cluster |
| Unix socket connection | A PostgreSQL 17 container with its socket directory shared with the host |
| repmgr, pg_auto_failover, Citus | Unit tests only. The catalog queries have not run against a real installation |
| Hosted-service names | Unit tests only. The setting prefixes and role names come from each provider's conventions, which they can change |

Example, on a cascading standby managed by Patroni (`-format json`, trimmed):

```json
{
  "topology": {
    "role": "cascading_standby",
    "system_identifier": "7698463095641292832",
    "timeline": 1,
    "cluster_name": "demo",
    "node_name": "pg1",
    "upstream": { "host": "pg2", "port": 5432, "state": "streaming", "slot": "pg1" },
    "downstream": [
      { "name": "pg3", "host": "172.23.0.4", "state": "streaming", "sync_state": "async" }
    ],
    "manager": {
      "name": "patroni",
      "confidence": "probable",
      "evidence": [
        "1 session(s) with application_name starting with 'Patroni'",
        "cluster_name=\"demo\" and a replication slot is named like its standby (pg3, pg1)"
      ]
    }
  },
  "flavor": { "name": "postgresql", "managed": false, "packaging": "Ubuntu 17.11-1.pgdg22.04+2" }
}
```

To see a whole group, run pgtuner on each node and compare `system_identifier`.

## Finding IDs and ignoring findings

Every finding has an `id`, such as `connection.ssl-disabled` or `wal.fsync-off`. It names the condition. It does not change when the wording or the numbers change, so scripts can rely on it.

```bash
pgtuner -list-rules                       # every ID pgtuner can emit
pgtuner -dsn "$DB_DSN" -ids               # show the ID of each finding
pgtuner -dsn "$DB_DSN" -ignore 'connection.ssl-disabled,cache.*'
```

An ignored finding does not count in the summary or the grade, and it cannot set exit code 1. The footer says how many findings pgtuner ignored. The JSON report has an `ignored` count. Use `-skip` to leave a whole check out, and `-only` to run just some checks.

## Compare two reports

Save a JSON report now and another one later, then compare them:

```bash
pgtuner -dsn "$DB_DSN" -format json > before.json
# change something
pgtuner -dsn "$DB_DSN" -format json > after.json
pgtuner -diff before.json after.json
```

```
Grade: B -> A

Resolved (2)
  [info]  connection.ram-headroom-unverifiable  Cannot verify RAM headroom (no OS facts)
  [warn]  connection.ssl-disabled  SSL disabled
```

The diff matches findings by database and ID. It lists what is new, worse, better or resolved. `-format json` prints the same as data. It exits with code 1 when a finding is new or worse at the `-fail-on` level or above. A pipeline can use this to block a change that adds a warning.

## What it checks

pgtuner runs 23 checks. A cluster-wide check reads instance state and runs once. A per-database check reads one database. With `-all-databases` it runs once for each database, and every finding carries the database name.

| # | Check | Scope | What it looks at |
|---|-------|-------|------------------|
| 1 | Connection | cluster | `max_connections`, `work_mem` against RAM, listen and SSL exposure |
| 2 | Version | cluster | Community support window and end-of-life |
| 3 | Topology | cluster | Role, neighbours, cluster manager, distribution |
| 4 | Environment | cluster | Bare metal, VM, Docker, Kubernetes or LXC. cgroup memory and CPU limits |
| 5 | Memory | cluster | `shared_buffers`, `effective_cache_size`, `maintenance_work_mem` against RAM. cgroup-aware |
| 6 | Huge Pages | cluster | `huge_pages` and `vm.nr_hugepages` |
| 7 | OS / Kernel | cluster | Transparent huge pages, `vm.overcommit_memory`, `vm.swappiness` |
| 8 | Cache | per-db | Buffer, index and table hit ratios |
| 9 | WAL | cluster | `wal_compression`, `wal_level`, `min_wal_size`, `max_wal_size` |
| 10 | Checkpoints | cluster | Requested against timed checkpoints, `checkpoint_completion_target` |
| 11 | Planner | cluster | `random_page_cost`, `default_statistics_target`, storage class |
| 12 | Storage Settings | cluster | Data checksums, TOAST compression, `log_temp_files` |
| 13 | Storage | per-db | Temp-file spills |
| 14 | I/O | cluster | `pg_stat_io` eviction and fsync pressure (PG16+), background writer |
| 15 | Autovacuum Settings | cluster | Enabled, worker count and slots, failsafe age, workers against CPUs |
| 16 | Autovacuum | per-db | Dead tuples, transaction ID wraparound age |
| 17 | Security | cluster | Superuser count, `password_encryption`, `public` schema privileges |
| 18 | Statistics | cluster | `track_io_timing`, `pg_stat_statements` |
| 19 | Replication | cluster | Slots, lag, standby settings, logical replication, WAL spill |
| 20 | Schema | per-db | Bloat, unused, duplicate and invalid indexes, tables without a primary key, foreign keys without an index, never-analyzed tables |
| 21 | Workload | per-db | Connection use, idle-in-transaction sessions, long queries, lock waits, prepared transactions |
| 22 | Query Performance | per-db | Top queries by time, low cache hit, heavy temp use |
| 23 | Configuration | cluster | Pending restart, parallelism, logging, timeouts, archiving, outdated extensions |

### PostgreSQL versions

pgtuner supports PostgreSQL 14 to 18 and adjusts its queries to each version.

| Major | End of life | What changes |
|-------|-------------|--------------|
| 14 | 2026-11-12 | Baseline |
| 15 | 2027-11-11 | `stats_temp_directory` no longer exists, so pgtuner skips it |
| 16 | 2028-11-09 | `pg_stat_io` exists, and the I/O check uses it |
| 17 | 2029-11-08 | `pg_stat_checkpointer` has new column names, and pgtuner uses them |
| 18 | 2030-11-14 | Data checksums on by default. `io_method` is available |

CI runs the integration tests against 14, 15, 16, 17 and 18.

## Levels and grade

| Level | Meaning |
|-------|---------|
| `ok` | The setting is fine |
| `info` | Low priority |
| `todo` | Worth scheduling |
| `warn` | Not a good setting |
| `bad` | Dangerous. Sets exit code 1 |
| `unknown` | pgtuner could not decide |

The grade depends only on the count of findings at each level:

```
infoPenalty    = min(2 * info, 10)
unknownPenalty = min(3 * unknown, 9)
score = 100 - 25 * bad - 8 * warn - infoPenalty - unknownPenalty   (0 to 100)
grade = A if score >= 90, B if >= 80, C if >= 70, D if >= 60, else F
```

`ok` and `todo` cost nothing. One `bad` finding caps the grade at C, and two give an F. The `info` and `unknown` penalties have caps, so many low-priority findings cannot fail a server alone.

## Output formats

`-format json` has `server_version`, `advice`, `summary`, `grade`, `topology` and `flavor`, and `ignored` when `-ignore` dropped something. With `-all-databases` it adds `databases`, and each per-database advice has a `database` field.

### Sample window

Some findings come from cumulative counters: the buffer cache hit ratio and the temp files of `pg_stat_database`, the client-backend evictions, writes and fsyncs of `pg_stat_io`, the statio hit ratios, and the timed and requested checkpoints. These counters count from the last stats reset. After a change, such as a larger `shared_buffers`, they still show the history before the change.

Without `-sample`, the message of each of these findings says since when the counters count, for example "since the stats reset on 2026-08-01 (121 days ago)".

With `-sample 60s`, pgtuner reads the counters, waits 60 seconds, reads them again, and judges the difference. The message then says "in the last 1m0s". `-timeout` does not cut the wait, because no query runs during it. Run the sample while the server has its usual load:

- A hit ratio needs at least 1000 block requests in the window. With fewer, pgtuner reports `cache.no-activity` (info).
- `pg_stat_io` needs at least 1000 client-backend block requests in the window. With fewer, pgtuner reports `io.no-activity` (info).
- When no checkpoint runs in the window, pgtuner reports `checkpoints.no-activity` (info). Use a window longer than `checkpoint_timeout` to judge the checkpoint rate.

The JSON report gives the window in `window_seconds`. It is `0` without `-sample`.

### Changes and causes

In the JSON report, a finding can have two more fields. A program can use them to fix the server.

`change` is the fix of the finding as data. A change of kind `setting` gives the `setting`, its `current` value, the `suggested` value and `restart`. The values use the unit syntax of PostgreSQL, for example `128MB` or `3GB`. They are never a percent. `restart` is true when only a restart of the server applies the new value. Otherwise a reload applies it. A change of kind `task` gives a `recipe` and its `params`, for example `postgres.vacuum_analyze` with the `database` and the `table`. `reason` says why pgtuner suggests the value. `source` is the `pg_settings.source` of the current value, such as `default`, `configuration file` or `command line`, and `sourcefile` is the file when `pg_settings.sourcefile` is set. ALTER SYSTEM cannot change a setting that the command line sets: change the command of the server or of its container.

```json
{
  "id": "memory.shared-buffers-low",
  "level": "warn",
  "change": {"kind": "setting", "setting": "shared_buffers", "current": "128MB", "suggested": "3GB", "restart": true,
    "source": "configuration file", "sourcefile": "/var/lib/postgresql/data/postgresql.conf",
    "reason": "The data of the cluster is 1.6 GiB. 3GB holds it with room to grow, and stays under 25% of the memory budget of the server (86.4 GiB)."}
}
```

The JSON report also has `settings`: each server setting that the checks read, by name. `value` is the value as SHOW prints it, `source` is `pg_settings.source`, and `restart` is true when only a restart applies a new value (context postmaster). A program can read the current value of a setting there when no finding has a change for it.

```json
"settings": {
  "shared_buffers": {"value": "3GB", "source": "configuration file", "restart": true},
  "work_mem": {"value": "4MB", "source": "default", "restart": false}
}
```

`cause` is the ID of another finding of the same report whose change also fixes this finding. A finding with a `cause` has no `change`. For example, `io.backend-evictions`, `io.backend-writes-high` and `cache.hit-ratio-low` get the cause `memory.shared-buffers-low` when that finding is in the report.

The suggested size of a cache has two limits:

| Setting | Suggested value |
|---|---|
| `shared_buffers` | The smaller of 25% of the memory budget and 1.5 × the size of the data of the cluster, rounded up to a whole GiB. The minimum is 256MB. |
| `effective_cache_size` | The smaller of 75% of the memory budget and 3 × the size of the data, rounded up to a whole GiB. The minimum is `shared_buffers`. |
| `max_wal_size` | Twice the current value, when too many checkpoints are requested. |

When `shared_buffers` is already 1.5 × the size of the data or more, pgtuner gives `memory.shared-buffers-holds-data` at level ok, and not `memory.shared-buffers-low`.

`-format csv` writes one row per advice, with the header `database,section,level,id,title,message,detail,doc_ref`. It has no grade or summary.

`-format markdown` groups advice by section into tables, ready to paste into an issue or pull request.

## Use it as a Go library

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/koskenai/pgtuner/pkg/pgtuner"
	"github.com/koskenai/pgtuner/pkg/tuner"
)

func main() {
	rep, err := tuner.Analyze(context.Background(), pgtuner.Options{
		DSN: "postgres://analyst@localhost:5432/mydb",
	})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("server", rep.ServerVersion, "grade", rep.Grade())
	if rep.Topology != nil {
		fmt.Println("role", rep.Topology.Role)
	}
	for _, a := range rep.Advice {
		if a.Level >= pgtuner.Warn {
			fmt.Printf("[%s] %s: %s\n", a.Level, a.Section, a.Title)
		}
	}
	// rep.ExitCode() is 1 when any advice is bad, else 0.
}
```

Set `Options.AllDatabases` to run per-database checks everywhere. Use `pgtuner.FilterByMinLevel` and `pgtuner.SortBySeverity` to shape the advice list. `Report.Topology` and `Report.Flavor` are nil only in reports you build yourself.

## OS inspection

With `-os-inspect`, pgtuner reads `/proc/meminfo` and a few `sysctl` values on Linux. Use it only when pgtuner runs on the database host. The memory, huge page and kernel checks then compare PostgreSQL settings against real host values.

With `-os-inspect`, pgtuner also finds the server process: the peer of the Unix socket, or the process of the container. It then reads:

- The memory and CPU limits of the cgroup of the server and of its parent cgroups. A container limit is the limit of the server, not the RAM of the host.
- The resident memory of the processes outside the server, by cgroup. Other database instances on the host count here.

The host is dedicated when the other processes use at most 15% of the RAM. The memory advice then uses the cgroup limit, or the RAM when there is no limit. On a shared host it uses the RAM less the other processes, when that is lower. The JSON report gives these values in `host`: `mem_total`, `mem_limit`, `cpu_limit`, `other_rss`, `budget`, `dedicated` and the 5 largest `others`. With `-container` it also gives `container`, `image` and the published `ports`.

For a server in a container, the published ports set the exposure. When the container publishes no port, or only on 127.0.0.1, `connection.listen-all-without-ssl` and `connection.ssl-disabled` become Info: only the Docker networks of the container or the host reach the server. Keep `listen_addresses='*'` in a container. When it publishes the port on a network address, the findings keep their level and give the bindings.

The JSON report gives the size of the databases in `sizes`, in bytes. `total` is the size of all the databases that the user can connect to. `databases` gives the `total` of each database from pg_database_size, the largest first, and the number of user `tables` of each analyzed database. `largest` gives the 10 largest tables of the analyzed databases: the heap in `data`, the indexes in `index`, all with TOAST in `total`, and the estimate of the planner in `rows`.

Without it, or on another operating system, those checks still run and report `info` advice that OS facts are missing. Remote analysis works. The memory advice is less precise.

## Develop

```bash
go build ./...
go vet ./...
go test ./...
```

Integration tests need a database and the `integration` build tag:

```bash
docker run -d --rm --name pgtuner-test -p 55432:5432 \
  -e POSTGRES_USER=pgtuner -e POSTGRES_PASSWORD=pgtuner -e POSTGRES_DB=pgtuner \
  postgres:17-alpine
PGTUNER_TEST_DSN='postgres://pgtuner:pgtuner@localhost:55432/pgtuner' \
  go test -tags integration ./...
```

`scripts/version-matrix.sh` starts a disposable container for each of PostgreSQL 14 to 18 on ports 5514 to 5518. It runs `pgtuner -format json` against each one. It checks that the JSON is valid and that no advice is `unknown`. It needs Docker and Python 3.

## Versions

pgtuner follows [Semantic Versioning 2.0.0](https://semver.org). The first release is 1.0.0. The public surface is the command-line flags, the exit codes, the JSON and CSV fields, the finding IDs and the Go API in `pkg/`.

- A patch release (1.0.1) fixes bugs. It does not change the public surface.
- A minor release (1.1.0) adds checks, findings or flags. Existing ones keep their meaning.
- A major release (2.0.0) removes or changes a part of the public surface.

`pgtuner -version` prints the version, the commit, the Go version and the platform:

```
pgtuner 1.0.0 (commit aefcbc9, go1.27.4, linux/amd64)
by Kosken, https://kosken.ai
```

A build from a checkout, or from a commit without a tag, prints `dev`. `go install github.com/koskenai/pgtuner/cmd/pgtuner@v1.0.0` prints the module version.

### Releases

A release starts only by hand. A push or a merge does not start it. Start it from the main branch in Actions, Release, Run workflow, or with the GitHub CLI:

```bash
gh workflow run release.yml -R koskenai/pgtuner -f version=1.0.0
```

The workflow does these steps:

1. It checks that the version is a semantic version, that the tag does not exist, and that the version is above the last release.
2. It runs gofmt, go vet and the tests.
3. It builds binaries for Linux, macOS and Windows, plus `.deb` and `.rpm` packages.
4. It writes a `SHA256SUMS` file and publishes the GitHub release with the tag `v<version>`.

A version with a hyphen, such as `1.2.0-rc.1`, becomes a prerelease.

## License

Apache License 2.0. See [LICENSE](LICENSE).

## Kosken

pgtuner is one of the open source tools of [Kosken](https://kosken.ai), autonomous on-call for Linux fleets.

- Questions and ideas: [Kosken Community](https://github.com/koskenai/community/discussions).
- Bugs in pgtuner: the [issues](https://github.com/koskenai/pgtuner/issues) of this repository.
- Security problems: see [SECURITY.md](https://github.com/koskenai/.github/blob/main/SECURITY.md). Do not open a public issue.
