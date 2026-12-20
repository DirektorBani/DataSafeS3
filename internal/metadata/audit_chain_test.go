package metadata_test

import (
	"sync"
	"testing"

	"github.com/DirektorBani/datasafe/internal/audit"
	"github.com/DirektorBani/datasafe/internal/metadata"
)

func TestActivityHashChainAndConcurrency(t *testing.T) {
	s := openStore(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = s.AppendActivity(metadata.ActivityRecord{
				User: "alice", Action: metadata.ActionLogin,
				ResourceType: "session", ResourceName: "alice",
			})
		}(i)
	}
	wg.Wait()
	chain, err := s.ListActivityChain()
	if err != nil {
		t.Fatal(err)
	}
	if len(chain) != 20 {
		t.Fatalf("chain %d", len(chain))
	}
	recs := make([]audit.Record, len(chain))
	for i, rec := range chain {
		if rec.Seq == 0 || rec.Hash == "" {
			t.Fatalf("unsealed %+v", rec)
		}
		recs[i] = audit.Record{
			ID: rec.ID, Seq: rec.Seq, Timestamp: rec.Timestamp, User: rec.User, Action: rec.Action,
			ResourceType: rec.ResourceType, ResourceName: rec.ResourceName, IPAddress: rec.IPAddress,
			ClientCertCN: rec.ClientCertCN, ClientCertSAN: rec.ClientCertSAN,
			PrevHash: rec.PrevHash, Hash: rec.Hash,
		}
	}
	res := audit.VerifyChain(recs, nil, nil)
	if !res.OK {
		t.Fatalf("verify %+v", res.Findings)
	}

	chain[5].Action = "tampered"
	recs[5].Action = "tampered"
	res = audit.VerifyChain(recs, nil, nil)
	if res.OK {
		t.Fatal("tamper should fail")
	}
}

func TestPurgeRequiresCheckpoint(t *testing.T) {
	s := openStore(t)
	_ = s.AppendActivity(metadata.ActivityRecord{User: "a", Action: "login", ResourceType: "session", ResourceName: "a"})
	n, err := s.PurgeActivityBefore(chainFuture())
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("purge without checkpoint deleted %d", n)
	}
}
