package s3_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLifecycleFullXMLRoundTrip(t *testing.T) {
	srv, creds := testServer(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	setupBucket(t, ts, creds, "lcfull")

	body := `<LifecycleConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Rule>
    <ID>full</ID>
    <Filter>
      <And>
        <Prefix>logs/</Prefix>
        <Tag><Key>env</Key><Value>prod</Value></Tag>
        <ObjectSizeGreaterThan>10</ObjectSizeGreaterThan>
        <ObjectSizeLessThan>1000</ObjectSizeLessThan>
      </And>
    </Filter>
    <Status>Enabled</Status>
    <Expiration><Days>30</Days></Expiration>
    <NoncurrentVersionExpiration>
      <NoncurrentDays>7</NoncurrentDays>
      <NewerNoncurrentVersions>2</NewerNoncurrentVersions>
    </NoncurrentVersionExpiration>
    <Transition><Days>14</Days><StorageClass>STANDARD_IA</StorageClass></Transition>
    <NoncurrentVersionTransition>
      <NoncurrentDays>3</NoncurrentDays>
      <StorageClass>GLACIER</StorageClass>
    </NoncurrentVersionTransition>
  </Rule>
  <Rule>
    <ID>abort</ID>
    <Filter><Prefix>tmp/</Prefix></Filter>
    <Status>Enabled</Status>
    <AbortIncompleteMultipartUpload><DaysAfterInitiation>5</DaysAfterInitiation></AbortIncompleteMultipartUpload>
  </Rule>
  <Rule>
    <ID>marker</ID>
    <Filter><Prefix></Prefix></Filter>
    <Status>Enabled</Status>
    <Expiration><ExpiredObjectDeleteMarker>true</ExpiredObjectDeleteMarker></Expiration>
  </Rule>
</LifecycleConfiguration>`
	put(t, ts.URL, creds, "/lcfull?lifecycle", body)
	got := getRaw(t, ts.URL, creds, "/lcfull?lifecycle")
	for _, want := range []string{
		"NoncurrentVersionExpiration", "NewerNoncurrentVersions", "STANDARD_IA", "GLACIER",
		"AbortIncompleteMultipartUpload", "ExpiredObjectDeleteMarker", "ObjectSizeGreaterThan",
		"<Key>env</Key>", "logs/",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s in %s", want, got)
		}
	}
}

func TestLifecycleNoncurrentAndTransitionAndAbort(t *testing.T) {
	srv, creds := testServer(t)
	ctx := context.Background()
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	setupBucket(t, ts, creds, "lcwork")

	put(t, ts.URL, creds, "/lcwork?versioning", `<VersioningConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Status>Enabled</Status></VersioningConfiguration>`)
	put(t, ts.URL, creds, "/lcwork/doc.txt", "v1")
	put(t, ts.URL, creds, "/lcwork/doc.txt", "v2")

	token, err := srv.AdminToken()
	if err != nil {
		t.Fatal(err)
	}
	lifecycleBody := `{"rules":[
      {"id":"nc","enabled":true,"prefix":"","noncurrent_version_expiration":{"noncurrent_days":1}},
      {"id":"tr","enabled":true,"prefix":"","transition":{"days":1,"storage_class":"STANDARD_IA"}},
      {"id":"ab","enabled":true,"prefix":"","abort_incomplete_multipart_upload":{"days_after_initiation":1}}
    ]}`
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/buckets/lcwork/lifecycle", bytes.NewReader([]byte(lifecycleBody)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set lifecycle %d", resp.StatusCode)
	}

	versions, err := srv.Meta().ListObjectVersions("lcwork", "doc.txt", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) < 2 {
		t.Fatalf("expected 2 versions, got %d", len(versions))
	}
	old := versions[len(versions)-1]
	old.LastModified = time.Now().UTC().Add(-48 * time.Hour)
	if err := srv.Meta().PutObjectVersioned(old); err != nil {
		t.Fatal(err)
	}
	cur, err := srv.Meta().GetObject("lcwork", "doc.txt")
	if err != nil {
		t.Fatal(err)
	}
	cur.LastModified = time.Now().UTC().Add(-48 * time.Hour)
	if err := srv.Meta().PutObjectVersioned(cur); err != nil {
		t.Fatal(err)
	}

	initReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/lcwork/big.bin?uploads", nil)
	signRequest(t, initReq, creds, "us-east-1")
	initResp, err := http.DefaultClient.Do(initReq)
	if err != nil {
		t.Fatal(err)
	}
	initBody := new(bytes.Buffer)
	_, _ = initBody.ReadFrom(initResp.Body)
	initResp.Body.Close()
	if initResp.StatusCode != http.StatusOK {
		t.Fatalf("initiate %d %s", initResp.StatusCode, initBody.String())
	}
	uploadID := xmlTag(initBody.String(), "UploadId")
	if uploadID == "" {
		t.Fatalf("upload id missing: %s", initBody.String())
	}
	mp, err := srv.Meta().GetMultipart(uploadID)
	if err != nil {
		t.Fatal(err)
	}
	mp.Initiated = time.Now().UTC().Add(-48 * time.Hour)
	if err := srv.Meta().PutMultipart(mp); err != nil {
		t.Fatal(err)
	}

	srv.PruneLifecycleOnce(ctx)

	left, err := srv.Meta().ListObjectVersions("lcwork", "doc.txt", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 {
		t.Fatalf("noncurrent versions left: %d", len(left))
	}
	got, err := srv.Meta().GetObject("lcwork", "doc.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got.StorageClass != "warm" && got.StorageClass != "STANDARD_IA" {
		t.Fatalf("storage class %q", got.StorageClass)
	}
	if _, err := srv.Meta().GetMultipart(uploadID); err == nil {
		t.Fatal("incomplete multipart should have been aborted")
	}
}

func TestLifecycleSkipsLockedVersion(t *testing.T) {
	srv, creds := testServer(t)
	ctx := context.Background()
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	setupBucket(t, ts, creds, "lclock")
	put(t, ts.URL, creds, "/lclock?object-lock", `<ObjectLockConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule><DefaultRetention><Mode>COMPLIANCE</Mode><Days>30</Days></DefaultRetention></Rule></ObjectLockConfiguration>`)
	put(t, ts.URL, creds, "/lclock/keep.txt", "locked")
	rec, err := srv.Meta().GetObject("lclock", "keep.txt")
	if err != nil {
		t.Fatal(err)
	}
	rec.LastModified = time.Now().UTC().Add(-48 * time.Hour)
	rec.CreatedAt = rec.LastModified
	if rec.VersionID != "" {
		if err := srv.Meta().PutObjectVersioned(rec); err != nil {
			t.Fatal(err)
		}
	} else if err := srv.Meta().PutObject(rec); err != nil {
		t.Fatal(err)
	}
	token, err := srv.AdminToken()
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/buckets/lclock/lifecycle", bytes.NewReader([]byte(`{"rules":[{"id":"e","expiration_days":1,"enabled":true}]}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	srv.PruneLifecycleOnce(ctx)
	getReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/lclock/keep.txt", nil)
	signRequest(t, getReq, creds, "us-east-1")
	resp, err = http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("locked object expired, status %d", resp.StatusCode)
	}
}

func xmlTag(body, tag string) string {
	start := "<" + tag + ">"
	end := "</" + tag + ">"
	i := strings.Index(body, start)
	j := strings.Index(body, end)
	if i < 0 || j < 0 || j <= i {
		return ""
	}
	return body[i+len(start) : j]
}
