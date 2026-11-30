# Changelog

pgtuner follows [Semantic Versioning 2.0.0](https://semver.org). The GitHub releases have the notes of the earlier versions.

## 1.4.0

- A finding of the JSON report can have a `change`: a setting with its current and suggested value, or a maintenance task. See "Changes and causes" in the README.
- A finding of the JSON report can have a `cause`: the ID of another finding whose change also fixes it.
- The suggested `shared_buffers` and `effective_cache_size` depend on the size of the data of the cluster too. On a host with much memory and a small database, pgtuner no longer suggests a cache that is much larger than the data.
- `memory.shared-buffers-low` gives a concrete value in its detail, for example "Set shared_buffers to 3GB".
- New finding `memory.shared-buffers-holds-data` (ok): shared_buffers is 1.5 × the data or more.
- `checkpoints.requested-too-frequent` suggests a `max_wal_size` of twice the current value.
- `autovacuum.dead-tuples-overdue` gives a task for the table with the most dead rows.
