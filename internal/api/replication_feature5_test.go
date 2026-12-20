package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DirektorBani/datasafe/internal/metadata"
)

func TestReplicationRPOAndDiffRepair(t *testing.T) {
	srv := testServer(t)
	ctx := context.Background()
	if err := srv.Svc().CreateBucket(ctx, "diff-src", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := srv.Svc().CreateBucket(ctx, "diff-dst", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := srv.Svc().SetBucketVersioning("diff-src", "Enabled"); err != nil {
		t.Fatal(err)
	}
	if err := srv.Svc().SetBucketVersioning("diff-dst", "Enabled"); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Svc().PutObject(ctx, "diff-src", "keep.txt", bytes.NewReader([]byte("one")), 3, "text/plain", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Svc().PutObject(ctx, "diff-src", "missing.txt", bytes.NewReader([]byte("two")), 3, "text/plain", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Svc().PutObject(ctx, "diff-dst", "keep.txt", bytes.NewReader([]byte("one")), 3, "text/plain", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Svc().PutObject(ctx, "diff-dst", "extra.txt", bytes.NewReader([]byte("x")), 1, "text/plain", nil); err != nil {
		t.Fatal(err)
	}

	tok := loginToken(t, srv, "admin", "admin")
	body, _ := json.Marshal(map[string]string{"source_bucket": "diff-src", "target_bucket": "diff-dst"})
	req := authReq(http.MethodPost, "/api/v1/replication/diff", tok, body)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("diff %d %s", rec.Code, rec.Body.String())
	}
	var report metadata.ReplicationDiffReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Missing < 1 || report.Extra < 1 {
		t.Fatalf("expected missing and extra, got %+v", report)
	}

	repairBody, _ := json.Marshal(map[string]any{
		"source_bucket": "diff-src", "target_bucket": "diff-dst", "dry_run": false, "delete_extra": true,
	})
	req = authReq(http.MethodPost, "/api/v1/replication/repair", tok, repairBody)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("repair %d %s", rec.Code, rec.Body.String())
	}
	var repair metadata.ReplicationRepairResult
	if err := json.Unmarshal(rec.Body.Bytes(), &repair); err != nil {
		t.Fatal(err)
	}
	if repair.Copied < 1 {
		t.Fatalf("expected copies, got %+v", repair)
	}

	req = authReq(http.MethodPost, "/api/v1/replication/diff", tok, body)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Missing != 0 || report.Extra != 0 || report.Mismatched != 0 {
		t.Fatalf("expected clean diff after repair, got %+v", report)
	}

	req = authReq(http.MethodGet, "/api/v1/replication/rpo", tok, nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rpo %d %s", rec.Code, rec.Body.String())
	}
	var rpo metadata.ReplicationRPOStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &rpo); err != nil {
		t.Fatal(err)
	}
	if rpo.RPOSeconds <= 0 {
		t.Fatalf("rpo target missing: %+v", rpo)
	}
}

func TestReplicationFailbackHelper(t *testing.T) {
	srv := testServer(t)
	ctx := context.Background()
	_ = srv.Svc().CreateBucket(ctx, "fb-src", "admin")
	_ = srv.Svc().CreateBucket(ctx, "fb-dst", "admin")
	_, _ = srv.Svc().PutObject(ctx, "fb-dst", "from-dr.txt", bytes.NewReader([]byte("dr")), 2, "text/plain", nil)

	tok := loginToken(t, srv, "admin", "admin")
	body, _ := json.Marshal(map[string]any{
		"source_bucket": "fb-src", "target_bucket": "fb-dst", "dry_run": false, "reverse_rules": false,
	})
	req := authReq(http.MethodPost, "/api/v1/replication/failback", tok, body)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("failback %d %s", rec.Code, rec.Body.String())
	}
	if _, err := srv.Meta().GetObject("fb-src", "from-dr.txt"); err != nil {
		t.Fatalf("failback did not copy object: %v", err)
	}
}

func TestReplicationStatusFailed(t *testing.T) {
	srv := testServer(t)
	ctx := context.Background()
	_ = srv.Svc().CreateBucket(ctx, "fail-src", "admin")
	_ = srv.Svc().SetBucketVersioning("fail-src", "Enabled")
	rule := metadata.SiteReplicationRule{
		ID: "local-missing", SourceBucket: "fail-src", DestBucket: "does-not-exist",
		Enabled: true, Local: true, S3Managed: true, Direction: "one-way",
	}
	if err := srv.Meta().PutSiteReplicationRule(rule); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Svc().PutObject(ctx, "fail-src", "a.txt", bytes.NewReader([]byte("z")), 1, "text/plain", nil); err != nil {
		t.Fatal(err)
	}
	srv.EnqueueSiteReplicationForTest("put", "fail-src", "a.txt")
	tasks, err := srv.Meta().ListSiteReplicationTasks()
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) == 0 {
		t.Fatal("expected a replication task")
	}
	for _, task := range tasks {
		task.Attempts = 4
		task.NextAttempt = task.CreatedAt
		task.Status = metadata.SiteReplTaskPending
		if err := srv.Meta().PutSiteReplicationTask(task); err != nil {
			t.Fatal(err)
		}
	}
	srv.ProcessSiteReplicationOnce(ctx)
	rec, err := srv.Meta().GetObject("fail-src", "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if rec.ReplicationStatus != metadata.ReplicationStatusFailed {
		t.Fatalf("expected FAILED, got %q", rec.ReplicationStatus)
	}
}
