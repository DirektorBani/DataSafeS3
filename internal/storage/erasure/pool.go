package erasure

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

func loadPoolFile(path string) (*Pool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p Pool
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	if len(p.Sets) == 0 {
		return nil, fmt.Errorf("erasure: pool file has no sets")
	}
	return &p, nil
}

func savePoolFile(path string, p *Pool) error {
	if path == "" || p == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func attachEndpoints(p *Pool, endpoints map[string]string) {
	if p == nil {
		return
	}
	for si := range p.Sets {
		for di := range p.Sets[si].Drives {
			d := &p.Sets[si].Drives[di]
			if endpoints != nil {
				if ep := endpoints[d.NodeID]; ep != "" {
					d.Endpoint = ep
				}
			}
		}
	}
}
