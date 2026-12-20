package erasure

import "time"

// DriveStatus is one drive's health snapshot.
type DriveStatus struct {
	ID       string `json:"id"`
	NodeID   string `json:"node_id"`
	Path     string `json:"path"`
	Endpoint string `json:"endpoint,omitempty"`
	Online   bool   `json:"online"`
	Error    string `json:"error,omitempty"`
}

// NodeStatus aggregates drives that belong to one storage node.
type NodeStatus struct {
	ID           string `json:"id"`
	Online       bool   `json:"online"`
	DrivesOnline int    `json:"drives_online"`
	DrivesTotal  int    `json:"drives_total"`
}

// PoolStatus is the operator view of an erasure pool.
type PoolStatus struct {
	PoolID            string        `json:"pool_id"`
	Layout            string        `json:"layout"`
	Codec             string        `json:"codec"`
	WriteQuorum       int           `json:"write_quorum"`
	ReadQuorum        int           `json:"read_quorum"`
	Sets              int           `json:"sets"`
	Healthy           bool          `json:"healthy"`
	Degraded          bool          `json:"degraded"`
	DegradedObjects   int           `json:"degraded_objects"`
	DrivesOnline      int           `json:"drives_online"`
	DrivesOffline     int           `json:"drives_offline"`
	NodesOnline       int           `json:"nodes_online"`
	NodesOffline      int           `json:"nodes_offline"`
	HealInProgress    bool          `json:"heal_in_progress"`
	RebalanceProgress float64       `json:"rebalance_progress"`
	RebalanceRunning  bool          `json:"rebalance_running"`
	Drives            []DriveStatus `json:"drives"`
	Nodes             []NodeStatus  `json:"nodes"`
	UpdatedAt         time.Time     `json:"updated_at"`
}
