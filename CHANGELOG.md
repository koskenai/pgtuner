# Changelog

pgtuner follows [Semantic Versioning 2.0.0](https://semver.org). The GitHub releases have the notes of the earlier versions.

## 1.6.1

- On Linux, when pgtuner runs as root and a different user owns the Unix socket of the server, pgtuner connects with the user and group of that owner, as `sudo -u postgres psql` does. Only the connect call changes user. Before, a server with peer authentication for local connections refused root: `Peer authentication failed for user "postgres"`. This occurred with `-container` for an image that does not trust the local socket.

## 1.6.0

- The JSON report has `settings`: each server setting that the checks read, by name, with its `value` as SHOW prints it, its `source` from `pg_settings.source`, and `restart` (true for context postmaster). A program can read the current value of a setting there when no finding has a change for it.

## 1.5.1

- `memory.effective-cache-size-low` uses the same target as its change: the smaller of 75% of the memory budget and 3 × the data, rounded up to a whole GiB, and at least shared_buffers. A value at 90% of the target or more gives no finding. Before, the check used 50% of the memory budget, so it fired again after the suggested value was set.
- `memory.shared-buffers-low` gives its target and its rule in the message. A value at 90% of the target or more gives `memory.shared-buffers-holds-data` at level ok.

## 1.5.0

- New flag `-sample <duration>`. pgtuner reads the cumulative counters, waits, reads them again, and judges the difference over the window. This covers the buffer cache and statio hit ratios, `pg_stat_io`, the checkpoints and the temp files. The longest window is 10 minutes. See "Sample window" in the README.
- Without `-sample`, the messages of these findings say since when the counters count, for example "since the stats reset on 2026-08-01 (121 days ago)".
- The JSON report has `window_seconds`: the length of the window, 0 without `-sample`.
- New finding `io.no-activity` (info): too few client-backend block requests in the window to judge.
- With `-sample`, `cache.no-activity` and `checkpoints.no-activity` also say that the window had too little activity to judge.
- A `change` of kind `setting` has `source`: the `pg_settings.source` of the current value, such as `default`, `configuration file` or `command line`. It has `sourcefile` when `pg_settings.sourcefile` is set. ALTER SYSTEM cannot change a setting that the command line sets.

## 1.4.0

- A finding of the JSON report can have a `change`: a setting with its current and suggested value, or a maintenance task. See "Changes and causes" in the README.
- A finding of the JSON report can have a `cause`: the ID of another finding whose change also fixes it.
- The suggested `shared_buffers` and `effective_cache_size` depend on the size of the data of the cluster too. On a host with much memory and a small database, pgtuner no longer suggests a cache that is much larger than the data.
- `memory.shared-buffers-low` gives a concrete value in its detail, for example "Set shared_buffers to 3GB".
- New finding `memory.shared-buffers-holds-data` (ok): shared_buffers is 1.5 × the data or more.
- `checkpoints.requested-too-frequent` suggests a `max_wal_size` of twice the current value.
- `autovacuum.dead-tuples-overdue` gives a task for the table with the most dead rows.
