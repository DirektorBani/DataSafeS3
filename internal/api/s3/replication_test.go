package s3_test

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBucketReplicationXMLRoundTrip(t *testing.T) {
	srv, creds := testServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	setupBucket(t, ts, creds, "repl-src")
	setupBucket(t, ts, creds, "repl-dst")

	ver := `<VersioningConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Status>Enabled</Status></VersioningConfiguration>`
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/repl-src?versioning", strings.NewReader(ver))
	signRequest(t, req, creds, "us-east-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("versioning %d", resp.StatusCode)
	}

	body := `<?xml version="1.0" encoding="UTF-8"?>
<ReplicationConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Role>arn:aws:iam::123456789012:role/replication</Role>
  <Rule>
    <ID>rule-1</ID>
    <Priority>1</Priority>
    <Filter>
      <And>
        <Prefix>logs/</Prefix>
        <Tag><Key>env</Key><Value>prod</Value></Tag>
      </And>
    </Filter>
    <Status>Enabled</Status>
    <Destination>
      <Bucket>arn:aws:s3:::repl-dst</Bucket>
      <StorageClass>STANDARD</StorageClass>
    </Destination>
    <DeleteMarkerReplication><Status>Enabled</Status></DeleteMarkerReplication>
    <ExistingObjectReplication><Status>Disabled</Status></ExistingObjectReplication>
  </Rule>
</ReplicationConfiguration>`
	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/repl-src?replication", strings.NewReader(body))
	signRequest(t, req, creds, "us-east-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put replication %d: %s", resp.StatusCode, got)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/repl-src?replication", nil)
	signRequest(t, req, creds, "us-east-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get replication %d: %s", resp.StatusCode, got)
	}
	var cfg struct {
		Role string `xml:"Role"`
		Rule []struct {
			ID       string `xml:"ID"`
			Priority int    `xml:"Priority"`
			Status   string `xml:"Status"`
			Filter   struct {
				And struct {
					Prefix string `xml:"Prefix"`
					Tag    struct {
						Key   string `xml:"Key"`
						Value string `xml:"Value"`
					} `xml:"Tag"`
				} `xml:"And"`
			} `xml:"Filter"`
			Destination struct {
				Bucket       string `xml:"Bucket"`
				StorageClass string `xml:"StorageClass"`
			} `xml:"Destination"`
			DeleteMarkerReplication struct {
				Status string `xml:"Status"`
			} `xml:"DeleteMarkerReplication"`
			ExistingObjectReplication struct {
				Status string `xml:"Status"`
			} `xml:"ExistingObjectReplication"`
		} `xml:"Rule"`
	}
	if err := xml.Unmarshal(got, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Role == "" || len(cfg.Rule) != 1 {
		t.Fatalf("unexpected config: %s", got)
	}
	rule := cfg.Rule[0]
	if rule.ID != "rule-1" || rule.Priority != 1 || rule.Status != "Enabled" {
		t.Fatalf("rule fields: %+v", rule)
	}
	if rule.Filter.And.Prefix != "logs/" || rule.Filter.And.Tag.Key != "env" || rule.Filter.And.Tag.Value != "prod" {
		t.Fatalf("filter: %+v", rule.Filter)
	}
	if !strings.Contains(rule.Destination.Bucket, "repl-dst") || rule.Destination.StorageClass != "STANDARD" {
		t.Fatalf("destination: %+v", rule.Destination)
	}
	if rule.DeleteMarkerReplication.Status != "Enabled" || rule.ExistingObjectReplication.Status != "Disabled" {
		t.Fatalf("status flags: %+v", rule)
	}

	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/repl-src?replication", nil)
	signRequest(t, req, creds, "us-east-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete replication %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/repl-src?replication", nil)
	signRequest(t, req, creds, "us-east-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("get after delete %d: %s", resp.StatusCode, got)
	}
}

func TestBucketReplicationRequiresVersioning(t *testing.T) {
	srv, creds := testServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	setupBucket(t, ts, creds, "nover")
	setupBucket(t, ts, creds, "nover-dst")
	body := `<ReplicationConfiguration><Role>r</Role><Rule><Status>Enabled</Status><Destination><Bucket>nover-dst</Bucket></Destination></Rule></ReplicationConfiguration>`
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/nover?replication", strings.NewReader(body))
	signRequest(t, req, creds, "us-east-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 without versioning, got %d", resp.StatusCode)
	}
}

func TestReplicationStatusPendingThenCompleted(t *testing.T) {
	srv, creds := testServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	setupBucket(t, ts, creds, "st-src")
	setupBucket(t, ts, creds, "st-dst")
	ver := `<VersioningConfiguration><Status>Enabled</Status></VersioningConfiguration>`
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/st-src?versioning", strings.NewReader(ver))
	signRequest(t, req, creds, "us-east-1")
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/st-dst?versioning", strings.NewReader(ver))
	signRequest(t, req, creds, "us-east-1")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()

	cfg := `<ReplicationConfiguration><Role>local</Role><Rule><ID>r1</ID><Status>Enabled</Status><Filter></Filter><Destination><Bucket>st-dst</Bucket></Destination><DeleteMarkerReplication><Status>Enabled</Status></DeleteMarkerReplication></Rule></ReplicationConfiguration>`
	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/st-src?replication", strings.NewReader(cfg))
	signRequest(t, req, creds, "us-east-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put repl %d %s", resp.StatusCode, b)
	}

	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/st-src/obj.txt", bytes.NewReader([]byte("hello")))
	signRequest(t, req, creds, "us-east-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	req, _ = http.NewRequest(http.MethodHead, ts.URL+"/st-src/obj.txt", nil)
	signRequest(t, req, creds, "us-east-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("x-amz-replication-status"); got != "PENDING" {
		t.Fatalf("expected PENDING, got %q", got)
	}

	srv.ProcessSiteReplicationOnce(req.Context())

	req, _ = http.NewRequest(http.MethodHead, ts.URL+"/st-src/obj.txt", nil)
	signRequest(t, req, creds, "us-east-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("x-amz-replication-status"); got != "COMPLETED" {
		t.Fatalf("expected COMPLETED, got %q", got)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/st-dst/obj.txt", nil)
	signRequest(t, req, creds, "us-east-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(payload) != "hello" {
		t.Fatalf("replica get %d %q", resp.StatusCode, payload)
	}
	if got := resp.Header.Get("x-amz-replication-status"); got != "REPLICA" {
		t.Fatalf("expected REPLICA on dest, got %q", got)
	}
}
