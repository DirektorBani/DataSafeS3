package s3_test

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DirektorBani/datasafe/internal/auth"
)

// TestBackupWorkflowCompatibility exercises the S3 patterns used by Veeam v12,
// pgBackRest, restic, Kopia, and ClickHouse S3 disks. Real binaries run when
// they are on PATH.
func TestBackupWorkflowCompatibility(t *testing.T) {
	srv, creds := testServer(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	t.Run("veeam-v12-immutable", func(t *testing.T) {
		runVeeamImmutablePattern(t, ts.URL, creds)
	})
	t.Run("pgbackrest", func(t *testing.T) {
		runPgBackRestPattern(t, ts.URL, creds)
	})
	t.Run("restic-kopia-layout", func(t *testing.T) {
		runResticKopiaPattern(t, ts.URL, creds)
	})
	t.Run("clickhouse-s3-disk", func(t *testing.T) {
		runClickHousePattern(t, ts.URL, creds)
	})

	if tool(t, "restic") != "" {
		setupBucket(t, ts, creds, "compat")
		runResticCompat(t, ts.URL, creds)
	}
	if path, err := exec.LookPath("kopia"); err == nil && path != "" {
		setupBucket(t, ts, creds, "compat")
		runKopiaCompat(t, ts.URL, creds)
	} else {
		t.Log("skip kopia: not on PATH")
	}
	if path, err := exec.LookPath("pgbackrest"); err == nil && path != "" {
		t.Logf("pgbackrest present at %s; protocol pattern already covered", path)
	}
}

func runVeeamImmutablePattern(t *testing.T, endpoint string, creds auth.Credentials) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, endpoint+"/veeam-imm", nil)
	req.Header.Set("X-Amz-Bucket-Object-Lock-Enabled", "true")
	signRequest(t, req, creds, "us-east-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create lock bucket %d", resp.StatusCode)
	}
	put(t, endpoint, creds, "/veeam-imm?object-lock", `<ObjectLockConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule><DefaultRetention><Mode>COMPLIANCE</Mode><Days>7</Days></DefaultRetention></Rule></ObjectLockConfiguration>`)
	put(t, endpoint, creds, "/veeam-imm?lifecycle", `<LifecycleConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Rule><ID>veeam-mpu</ID><Filter><Prefix></Prefix></Filter><Status>Enabled</Status><AbortIncompleteMultipartUpload><DaysAfterInitiation>7</DaysAfterInitiation></AbortIncompleteMultipartUpload></Rule><Rule><ID>veeam-nc</ID><Filter><Prefix></Prefix></Filter><Status>Enabled</Status><NoncurrentVersionExpiration><NoncurrentDays>30</NoncurrentDays><NewerNoncurrentVersions>3</NewerNoncurrentVersions></NoncurrentVersionExpiration></Rule></LifecycleConfiguration>`)

	until := time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339)
	body := "veeam-block"
	putReq, _ := http.NewRequest(http.MethodPut, endpoint+"/veeam-imm/Veeam/Backup/vm/block.vbk", strings.NewReader(body))
	putReq.Header.Set("X-Amz-Object-Lock-Mode", "COMPLIANCE")
	putReq.Header.Set("X-Amz-Object-Lock-Retain-Until-Date", until)
	signRequest(t, putReq, creds, "us-east-1")
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("veeam put %d", putResp.StatusCode)
	}

	lock := getRaw(t, endpoint, creds, "/veeam-imm?object-lock")
	if !strings.Contains(lock, "COMPLIANCE") {
		t.Fatalf("object lock config: %s", lock)
	}
	versions := getRaw(t, endpoint, creds, "/veeam-imm?versions")
	if !strings.Contains(versions, "block.vbk") {
		t.Fatalf("versions: %s", versions)
	}
	del, _ := http.NewRequest(http.MethodDelete, endpoint+"/veeam-imm/Veeam/Backup/vm/block.vbk", nil)
	signRequest(t, del, creds, "us-east-1")
	delResp, err := http.DefaultClient.Do(del)
	if err != nil {
		t.Fatal(err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusForbidden && delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status %d", delResp.StatusCode)
	}
	// Versioning keeps the locked version even if a delete marker is written.
	got := getRaw(t, endpoint, creds, "/veeam-imm?versions")
	if !strings.Contains(got, "block.vbk") {
		t.Fatalf("locked version disappeared: %s", got)
	}
}

func runPgBackRestPattern(t *testing.T, endpoint string, creds auth.Credentials) {
	t.Helper()
	setupNamedBucket(t, endpoint, creds, "pgbackrest")
	put(t, endpoint, creds, "/pgbackrest/repo/archive/db/0001.history", "history")
	put(t, endpoint, creds, "/pgbackrest/repo/backup/db/20261220/backup.manifest", "manifest")
	listed := getRaw(t, endpoint, creds, "/pgbackrest?list-type=2&prefix=repo/")
	if !strings.Contains(listed, "backup.manifest") || !strings.Contains(listed, "0001.history") {
		t.Fatalf("pgbackrest list: %s", listed)
	}
	got := getRaw(t, endpoint, creds, "/pgbackrest/repo/backup/db/20261220/backup.manifest")
	if got != "manifest" {
		t.Fatalf("pgbackrest get %q", got)
	}
	multipartPut(t, endpoint, creds, "pgbackrest", "repo/backup/db/20261220/pg_data/base.tar", bytes.Repeat([]byte("p"), 64*1024))
}

func runResticKopiaPattern(t *testing.T, endpoint string, creds auth.Credentials) {
	t.Helper()
	setupNamedBucket(t, endpoint, creds, "restic-kopia")
	for _, key := range []string{"config", "data/01/abcdef", "index/idx1", "keys/key1", "snapshots/snap1", "kopia/blob-1"} {
		put(t, endpoint, creds, "/restic-kopia/"+key, "blob-"+key)
	}
	listed := getRaw(t, endpoint, creds, "/restic-kopia?list-type=2&prefix=data/")
	if !strings.Contains(listed, "abcdef") {
		t.Fatalf("restic list: %s", listed)
	}
	delBody := `<Delete><Object><Key>data/01/abcdef</Key></Object><Object><Key>index/idx1</Key></Object></Delete>`
	sum := md5.Sum([]byte(delBody))
	req, _ := http.NewRequest(http.MethodPost, endpoint+"/restic-kopia?delete", strings.NewReader(delBody))
	req.Header.Set("Content-Type", "application/xml")
	req.Header.Set("Content-MD5", base64.StdEncoding.EncodeToString(sum[:]))
	signRequest(t, req, creds, "us-east-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete objects %d %s", resp.StatusCode, out)
	}
}

func runClickHousePattern(t *testing.T, endpoint string, creds auth.Credentials) {
	t.Helper()
	setupNamedBucket(t, endpoint, creds, "clickhouse")
	payload := bytes.Repeat([]byte("0123456789"), 200)
	put(t, endpoint, creds, "/clickhouse/disk/store/abc/data.bin", string(payload))
	req, _ := http.NewRequest(http.MethodGet, endpoint+"/clickhouse/disk/store/abc/data.bin", nil)
	req.Header.Set("Range", "bytes=10-19")
	signRequest(t, req, creds, "us-east-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(got) != "0123456789" {
		t.Fatalf("range %d %q", resp.StatusCode, got)
	}
	head, _ := http.NewRequest(http.MethodHead, endpoint+"/clickhouse/disk/store/abc/data.bin", nil)
	signRequest(t, head, creds, "us-east-1")
	headResp, err := http.DefaultClient.Do(head)
	if err != nil {
		t.Fatal(err)
	}
	headResp.Body.Close()
	if headResp.StatusCode != http.StatusOK {
		t.Fatalf("head %d", headResp.StatusCode)
	}
	multipartPut(t, endpoint, creds, "clickhouse", "disk/store/abc/big.bin", bytes.Repeat([]byte("c"), 128*1024))
	listed := getRaw(t, endpoint, creds, "/clickhouse?list-type=2&prefix=disk/store/")
	if !strings.Contains(listed, "data.bin") || !strings.Contains(listed, "big.bin") {
		t.Fatalf("clickhouse list: %s", listed)
	}
}

func runKopiaCompat(t *testing.T, endpoint string, creds auth.Credentials) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "note.txt"), []byte("kopia-body"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"AWS_ACCESS_KEY_ID=" + creds.AccessKey,
		"AWS_SECRET_ACCESS_KEY=" + creds.SecretKey,
		"AWS_DEFAULT_REGION=us-east-1",
		"KOPIA_PASSWORD=compat-kopia-password",
	}
	host := strings.TrimPrefix(strings.TrimPrefix(endpoint, "http://"), "https://")
	runToolEnv(t, env, "kopia", "repository", "create", "s3", "--bucket=compat", "--prefix=kopia/", "--endpoint="+host, "--disable-tls", "--access-key="+creds.AccessKey, "--secret-access-key="+creds.SecretKey)
	runToolEnv(t, env, "kopia", "snapshot", "create", src)
}

func setupNamedBucket(t *testing.T, endpoint string, creds auth.Credentials, bucket string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, endpoint+"/"+bucket, nil)
	signRequest(t, req, creds, "us-east-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create %s %d", bucket, resp.StatusCode)
	}
}

func multipartPut(t *testing.T, endpoint string, creds auth.Credentials, bucket, key string, body []byte) {
	t.Helper()
	initReq, _ := http.NewRequest(http.MethodPost, endpoint+"/"+bucket+"/"+key+"?uploads", nil)
	signRequest(t, initReq, creds, "us-east-1")
	initResp, err := http.DefaultClient.Do(initReq)
	if err != nil {
		t.Fatal(err)
	}
	initBody, _ := io.ReadAll(initResp.Body)
	initResp.Body.Close()
	if initResp.StatusCode != http.StatusOK {
		t.Fatalf("initiate %d %s", initResp.StatusCode, initBody)
	}
	uploadID := xmlTag(string(initBody), "UploadId")
	partReq, _ := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/%s/%s?partNumber=1&uploadId=%s", endpoint, bucket, key, uploadID), bytes.NewReader(body))
	signRequest(t, partReq, creds, "us-east-1")
	partResp, err := http.DefaultClient.Do(partReq)
	if err != nil {
		t.Fatal(err)
	}
	etag := strings.Trim(partResp.Header.Get("ETag"), `"`)
	partResp.Body.Close()
	if partResp.StatusCode != http.StatusOK {
		t.Fatalf("part %d", partResp.StatusCode)
	}
	complete := fmt.Sprintf(`<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>%s</ETag></Part></CompleteMultipartUpload>`, etag)
	compReq, _ := http.NewRequest(http.MethodPost, endpoint+"/"+bucket+"/"+key+"?uploadId="+uploadID, strings.NewReader(complete))
	signRequest(t, compReq, creds, "us-east-1")
	compResp, err := http.DefaultClient.Do(compReq)
	if err != nil {
		t.Fatal(err)
	}
	compResp.Body.Close()
	if compResp.StatusCode != http.StatusOK {
		t.Fatalf("complete %d", compResp.StatusCode)
	}
}
