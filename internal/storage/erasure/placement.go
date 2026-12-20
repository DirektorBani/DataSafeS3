package erasure

import (
	"fmt"
	"hash/fnv"
	"path/filepath"
	"sort"
	"strings"
)

const ringVNodes = 64

// Drive is one shard slot: a local path or a path on a peer node.
type Drive struct {
	ID       string `json:"id"`
	NodeID   string `json:"node_id"`
	Path     string `json:"path"`
	Endpoint string `json:"endpoint,omitempty"`
	Index    int    `json:"index"`
}

// Set is one erasure stripe of Data+Parity drives.
type Set struct {
	ID     string  `json:"id"`
	Drives []Drive `json:"drives"`
}

// Pool is the live erasure topology.
type Pool struct {
	ID     string `json:"id"`
	Layout Layout `json:"layout"`
	Codec  string `json:"codec"`
	Sets   []Set  `json:"sets"`
}

// ParseDriveSpec splits "node:/path", "node:C:\path", or a bare local path.
func ParseDriveSpec(spec, defaultNode string) (nodeID, path string) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return defaultNode, spec
	}
	if idx := strings.Index(spec, ":"); idx > 0 && !strings.Contains(spec, `\`) && !strings.Contains(spec[1:idx], `\`) {
		// Avoid treating Windows drive letters as node IDs (C:\data).
		if idx == 1 && isDriveLetter(spec[0]) {
			return defaultNode, spec
		}
		return strings.TrimSpace(spec[:idx]), strings.TrimSpace(spec[idx+1:])
	}
	return defaultNode, spec
}

func isDriveLetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// BuildPool groups drives into erasure sets of layout.Total() members.
func BuildPool(id string, layout Layout, codec string, drives []Drive) (*Pool, error) {
	need := layout.Total()
	if need < 2 {
		return nil, ErrInvalidShardCount
	}
	if len(drives) < need {
		return nil, fmt.Errorf("erasure: need at least %d drives, got %d", need, len(drives))
	}
	nSets := len(drives) / need
	if nSets < 1 {
		nSets = 1
	}
	p := &Pool{ID: id, Layout: layout, Codec: codec}
	for s := 0; s < nSets; s++ {
		set := Set{ID: fmt.Sprintf("set-%d", s)}
		for i := 0; i < need; i++ {
			d := drives[s*need+i]
			d.Index = i
			if d.ID == "" {
				d.ID = fmt.Sprintf("%s-d%d", set.ID, i)
			}
			if d.NodeID == "" {
				d.NodeID = "local"
			}
			set.Drives = append(set.Drives, d)
		}
		p.Sets = append(p.Sets, set)
	}
	return p, nil
}

// Place returns the set that owns this object on the placement ring.
func (p *Pool) Place(bucket, key, versionID string) *Set {
	if p == nil || len(p.Sets) == 0 {
		return nil
	}
	if len(p.Sets) == 1 {
		return &p.Sets[0]
	}
	h := hashKey(bucket, key, versionID)
	type vnode struct {
		hash uint64
		idx  int
	}
	ring := make([]vnode, 0, len(p.Sets)*ringVNodes)
	for i, set := range p.Sets {
		for v := 0; v < ringVNodes; v++ {
			ring = append(ring, vnode{hash: hashString(fmt.Sprintf("%s#%d", set.ID, v)), idx: i})
		}
	}
	sort.Slice(ring, func(i, j int) bool { return ring[i].hash < ring[j].hash })
	for _, vn := range ring {
		if vn.hash >= h {
			return &p.Sets[vn.idx]
		}
	}
	return &p.Sets[ring[0].idx]
}

// SetByID finds a set.
func (p *Pool) SetByID(id string) *Set {
	if p == nil {
		return nil
	}
	for i := range p.Sets {
		if p.Sets[i].ID == id {
			return &p.Sets[i]
		}
	}
	return nil
}

// AllDrives lists every drive in the pool.
func (p *Pool) AllDrives() []Drive {
	if p == nil {
		return nil
	}
	var out []Drive
	for _, s := range p.Sets {
		out = append(out, s.Drives...)
	}
	return out
}

func hashKey(bucket, key, versionID string) uint64 {
	return hashString(bucket + "/" + strings.TrimPrefix(key, "/") + "/" + versionID)
}

func hashString(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

func drivesFromPaths(paths []string, defaultNode string, endpoints map[string]string) []Drive {
	out := make([]Drive, 0, len(paths))
	for i, spec := range paths {
		node, path := ParseDriveSpec(spec, defaultNode)
		d := Drive{
			ID:     fmt.Sprintf("%s-%d", node, i),
			NodeID: node,
			Path:   filepath.Clean(path),
			Index:  i,
		}
		if endpoints != nil {
			d.Endpoint = endpoints[node]
		}
		out = append(out, d)
	}
	return out
}
