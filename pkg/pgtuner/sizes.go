package pgtuner

// Sizes gives the size of the databases of the cluster, in bytes.
type Sizes struct {
	// Total is the size of all the databases that the user can connect to.
	Total     uint64      `json:"total"`
	Databases []DBSize    `json:"databases"`
	Largest   []TableSize `json:"largest,omitempty"`
}

// DBSize is the size of one database, from pg_database_size. Tables is set only for a database
// that pgtuner analyzed.
type DBSize struct {
	Name   string `json:"name"`
	Total  uint64 `json:"total"`
	Tables int    `json:"tables,omitempty"`
}

// TableSize is the size of one table: Data is the heap, Index the indexes, Total also has TOAST.
// Rows is the estimate of the planner (reltuples).
type TableSize struct {
	Database string `json:"database"`
	Schema   string `json:"schema"`
	Name     string `json:"name"`
	Data     uint64 `json:"data"`
	Index    uint64 `json:"index"`
	Total    uint64 `json:"total"`
	Rows     uint64 `json:"rows"`
}
