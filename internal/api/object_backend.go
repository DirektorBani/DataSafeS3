package api

import (
	"path/filepath"

	"github.com/DirektorBani/datasafe/internal/storage"
	"github.com/DirektorBani/datasafe/internal/storage/erasure"
)

func openObjectBackend(cfg storage.ObjectBackendConfig) (storage.ObjectBackend, error) {
	objectDir := filepath.Join(cfg.DataDir, "objects")
	switch cfg.Backend {
	case "erasure":
		tlsCfg, err := erasure.LoadTLSConfig(cfg.TLSCert, cfg.TLSKey, cfg.TLSCA)
		if err != nil {
			return nil, err
		}
		poolFile := cfg.PoolFile
		if poolFile == "" {
			poolFile = filepath.Join(cfg.DataDir, "erasure-pool.json")
		}
		return erasure.OpenBackend(erasure.Config{
			Paths:     cfg.Paths,
			Layout:    cfg.Layout,
			ReadOnly:  cfg.ReadOnly,
			Staging:   objectDir,
			HealEvery: cfg.HealEvery,
			NodeID:    cfg.NodeID,
			Peers:     cfg.Peers,
			PeerToken: cfg.PeerToken,
			PoolID:    cfg.PoolID,
			PoolFile:  poolFile,
			TLS:       tlsCfg,
		})
	default:
		if cfg.ReadOnly {
			return storage.OpenFSBackend(objectDir)
		}
		return storage.NewFSBackend(objectDir)
	}
}
