package s3_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DirektorBani/datasafe/internal/auth"
	"github.com/DirektorBani/datasafe/internal/inventory"
	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/s3select"
	"github.com/parquet-go/parquet-go"
)

func TestVirtualHostedSigV4AndPresign(t *testing.T) {
	srv, creds := testServer(t)
	srvS3 := srv.Handler()

	putBucket := func(host, path string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "http://"+host+path, nil)
		req.Host = host
		signRequest(t, req, creds, "us-east-1")
		rec := httptest.NewRecorder()
		srvS3.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("create %s %s: %d %s", host, path, rec.Code, rec.Body.String())
		}
	}
	putBucket("127.0.0.1:9000", "/photos")
	putBucket("127.0.0.1:9000", "/my.bucket")

	body := []byte("hello-vhost")
	req := httptest.NewRequest(http.MethodPut, "http://photos.localhost:9000/pic.txt", bytes.NewReader(body))
	req.Host = "photos.localhost:9000"
	signRequest(t, req, creds, "us-east-1")
	rec := httptest.NewRecorder()
	srvS3.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("virtual put %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "http://photos.localhost:9000/pic.txt", nil)
	req.Host = "photos.localhost:9000"
	signRequest(t, req, creds, "us-east-1")
	rec = httptest.NewRecorder()
	srvS3.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "hello-vhost" {
		t.Fatalf("virtual get %d %s", rec.Code, rec.Body.String())
	}

	// Path-style still works.
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9000/photos/pic.txt", nil)
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec = httptest.NewRecorder()
	srvS3.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("path get %d", rec.Code)
	}

	// Bucket names with dots.
	req = httptest.NewRequest(http.MethodPut, "http://my.bucket.localhost:9000/a.txt", bytes.NewReader([]byte("dot")))
	req.Host = "my.bucket.localhost:9000"
	signRequest(t, req, creds, "us-east-1")
	rec = httptest.NewRecorder()
	srvS3.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dotted put %d %s", rec.Code, rec.Body.String())
	}

	userCreds := auth.Credentials{AccessKey: "AKIAvhostpresign", SecretKey: "usersecretusersecretuser"}
	if err := srv.Meta().PutUser(metadata.UserRecord{
		ID: "vhost-presign", Username: "vhost", Role: metadata.RoleAdministrator,
		Status: metadata.StatusActive, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := srv.Meta().PutAccessKey(metadata.AccessKeyRecord{
		AccessKey: userCreds.AccessKey, SecretKey: userCreds.SecretKey,
		OwnerID: "vhost-presign", Owner: "vhost", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSigner("us-east-1", func(ak string) (auth.Credentials, bool) {
		if ak == userCreds.AccessKey {
			return userCreds, true
		}
		if ak == creds.AccessKey {
			return creds, true
		}
		return auth.Credentials{}, false
	})
	raw, err := signer.PresignURLAddressed(http.MethodGet, "http://localhost:9000", "photos", "pic.txt", userCreds, time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, "photos.localhost:9000/pic.txt") {
		t.Fatalf("presign url %s", raw)
	}
	preq, _ := http.NewRequest(http.MethodGet, raw, nil)
	preq.Host = preq.URL.Host
	rec = httptest.NewRecorder()
	srvS3.ServeHTTP(rec, preq)
	if rec.Code != http.StatusOK || rec.Body.String() != "hello-vhost" {
		t.Fatalf("presign get %d %s", rec.Code, rec.Body.String())
	}

	// Wrong Host must fail signature verification.
	req = httptest.NewRequest(http.MethodGet, "http://photos.localhost:9000/pic.txt", nil)
	req.Host = "photos.localhost:9000"
	signRequest(t, req, creds, "us-east-1")
	req.Host = "other.localhost:9000"
	rec = httptest.NewRecorder()
	srvS3.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatal("tampered Host must not succeed")
	}
}

func TestPostObjectPolicy(t *testing.T) {
	srv, creds := testServer(t)
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:9000/uploads", nil)
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bucket %d", rec.Code)
	}

	now := time.Now().UTC()
	dateStamp := now.Format("20060102")
	amzDate := now.Format("20060102T150405Z")
	cred := creds.AccessKey + "/" + dateStamp + "/us-east-1/s3/aws4_request"
	exp := now.Add(time.Hour).Format("2006-01-02T15:04:05.000Z")
	policyDoc := map[string]any{
		"expiration": exp,
		"conditions": []any{
			map[string]string{"bucket": "uploads"},
			[]any{"starts-with", "$key", "user/"},
			[]any{"content-length-range", 1, 1024},
			map[string]string{"x-amz-algorithm": "AWS4-HMAC-SHA256"},
			map[string]string{"x-amz-credential": cred},
			map[string]string{"x-amz-date": amzDate},
			map[string]string{"success_action_status": "201"},
		},
	}
	raw, _ := json.Marshal(policyDoc)
	b64 := base64.StdEncoding.EncodeToString(raw)
	sig := auth.SignPOSTPolicy(creds.SecretKey, dateStamp, "us-east-1", b64)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("key", "user/hello.txt")
	_ = mw.WriteField("bucket", "uploads")
	_ = mw.WriteField("policy", b64)
	_ = mw.WriteField("x-amz-algorithm", "AWS4-HMAC-SHA256")
	_ = mw.WriteField("x-amz-credential", cred)
	_ = mw.WriteField("x-amz-date", amzDate)
	_ = mw.WriteField("x-amz-signature", sig)
	_ = mw.WriteField("success_action_status", "201")
	fw, _ := mw.CreateFormFile("file", "hello.txt")
	_, _ = fw.Write([]byte("posted"))
	_ = mw.Close()

	preq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9000/uploads", &body)
	preq.Host = "127.0.0.1:9000"
	preq.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, preq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("post %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "<Key>user/hello.txt</Key>") {
		t.Fatalf("xml %s", rec.Body.String())
	}

	greq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9000/uploads/user/hello.txt", nil)
	greq.Host = "127.0.0.1:9000"
	signRequest(t, greq, creds, "us-east-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, greq)
	if rec.Body.String() != "posted" {
		t.Fatalf("get %s", rec.Body.String())
	}

	// Bad signature
	body.Reset()
	mw = multipart.NewWriter(&body)
	_ = mw.WriteField("key", "user/hello.txt")
	_ = mw.WriteField("bucket", "uploads")
	_ = mw.WriteField("policy", b64)
	_ = mw.WriteField("x-amz-algorithm", "AWS4-HMAC-SHA256")
	_ = mw.WriteField("x-amz-credential", cred)
	_ = mw.WriteField("x-amz-date", amzDate)
	_ = mw.WriteField("x-amz-signature", "00")
	_ = mw.WriteField("success_action_status", "201")
	fw, _ = mw.CreateFormFile("file", "hello.txt")
	_, _ = fw.Write([]byte("posted"))
	_ = mw.Close()
	preq = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9000/uploads", &body)
	preq.Host = "127.0.0.1:9000"
	preq.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, preq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bad sig %d", rec.Code)
	}
}

func TestScheduledParquetInventory(t *testing.T) {
	srv, creds := testServer(t)
	h := srv.Handler()
	for _, b := range []string{"srcinv", "dstinv"} {
		req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:9000/"+b, nil)
		req.Host = "127.0.0.1:9000"
		signRequest(t, req, creds, "us-east-1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("bucket %s %d", b, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:9000/srcinv/a.txt", bytes.NewReader([]byte("xyz")))
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put %d", rec.Code)
	}

	cfg := `<InventoryConfiguration>
  <Id>daily-parquet</Id>
  <IsEnabled>true</IsEnabled>
  <Destination><S3BucketDestination>
    <Format>Parquet</Format>
    <Bucket>arn:aws:s3:::dstinv</Bucket>
    <Prefix>reports</Prefix>
  </S3BucketDestination></Destination>
  <Schedule><Frequency>Daily</Frequency></Schedule>
  <IncludedObjectVersions>Current</IncludedObjectVersions>
</InventoryConfiguration>`
	req = httptest.NewRequest(http.MethodPut, "http://127.0.0.1:9000/srcinv?inventory&id=daily-parquet", strings.NewReader(cfg))
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put inventory %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9000/srcinv?inventory&id=daily-parquet", nil)
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "daily-parquet") {
		t.Fatalf("get inventory %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9000/srcinv?inventory", nil)
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ListInventoryConfigurationsResult") {
		t.Fatalf("list inventory %d %s", rec.Code, rec.Body.String())
	}

	srv.RunInventoryOnce(req.Context())

	// Find the parquet object.
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9000/dstinv?list-type=2", nil)
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list dest %d %s", rec.Code, rec.Body.String())
	}
	listBody := rec.Body.String()
	if !strings.Contains(listBody, "inventory.parquet") || !strings.Contains(listBody, "manifest.json") {
		t.Fatalf("dest listing %s", listBody)
	}
	key := extractKey(listBody, "inventory.parquet")
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9000/dstinv/"+key, nil)
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get parquet %d", rec.Code)
	}
	rows, err := inventory.ReadParquetRows(rec.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Key != "a.txt" {
		t.Fatalf("parquet rows %+v", rows)
	}

	req = httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:9000/srcinv?inventory&id=daily-parquet", nil)
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete inventory %d %s", rec.Code, rec.Body.String())
	}
}

func extractKey(listXML, suffix string) string {
	type contents struct {
		Key string `xml:"Key"`
	}
	type result struct {
		Contents []contents `xml:"Contents"`
	}
	var r result
	_ = xml.Unmarshal([]byte(listXML), &r)
	for _, c := range r.Contents {
		if strings.HasSuffix(c.Key, suffix) {
			return c.Key
		}
	}
	return ""
}

func TestS3SelectCSVJSONParquet(t *testing.T) {
	srv, creds := testServer(t)
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:9000/lake", nil)
	req.Host = "127.0.0.1:9000"
	signRequest(t, req, creds, "us-east-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	put := func(key string, body []byte) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:9000/lake/"+key, bytes.NewReader(body))
		req.Host = "127.0.0.1:9000"
		signRequest(t, req, creds, "us-east-1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("put %s %d", key, rec.Code)
		}
	}
	put("data.csv", []byte("name,age\nalice,30\nbob,20\n"))
	var gzbuf bytes.Buffer
	zw := gzip.NewWriter(&gzbuf)
	_, _ = zw.Write([]byte("name,age\nalice,30\nbob,20\n"))
	_ = zw.Close()
	put("data.csv.gz", gzbuf.Bytes())
	put("data.json", []byte(`[{"name":"alice","age":30},{"name":"bob","age":20}]`))
	put("data.jsonl", []byte("{\"name\":\"alice\",\"age\":30}\n{\"name\":\"bob\",\"age\":20}\n"))

	type prow struct {
		Name string `parquet:"name"`
		Age  int64  `parquet:"age"`
	}
	var pbuf bytes.Buffer
	pw := parquet.NewGenericWriter[prow](&pbuf)
	_, _ = pw.Write([]prow{{Name: "alice", Age: 30}, {Name: "bob", Age: 20}})
	_ = pw.Close()
	put("data.parquet", pbuf.Bytes())

	selectSQL := func(key, sql, input string) string {
		t.Helper()
		body := `<SelectObjectContentRequest>
  <Expression>` + sql + `</Expression>
  <ExpressionType>SQL</ExpressionType>
  <InputSerialization>` + input + `</InputSerialization>
  <OutputSerialization><CSV/></OutputSerialization>
</SelectObjectContentRequest>`
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9000/lake/"+key+"?select&select-type=2", strings.NewReader(body))
		req.Host = "127.0.0.1:9000"
		signRequest(t, req, creds, "us-east-1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("select %s %d %s", key, rec.Code, rec.Body.String())
		}
		msgs, err := s3select.DecodeAll(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		var records string
		var sawEnd bool
		for _, m := range msgs {
			if m.Headers[":message-type"] == "error" {
				t.Fatalf("select error %v %s", m.Headers, m.Payload)
			}
			switch m.Headers[":event-type"] {
			case "Records":
				records += string(m.Payload)
			case "End":
				sawEnd = true
			}
		}
		if !sawEnd {
			t.Fatal("missing End event")
		}
		return records
	}

	got := selectSQL("data.csv", "SELECT name FROM s3object WHERE age >= 30", "<CSV><FileHeaderInfo>USE</FileHeaderInfo></CSV>")
	if !strings.Contains(got, "alice") || strings.Contains(got, "bob") {
		t.Fatalf("csv select %q", got)
	}
	got = selectSQL("data.json", "SELECT name FROM s3object WHERE age = 20 LIMIT 1", "<JSON><Type>DOCUMENT</Type></JSON>")
	if !strings.Contains(got, "bob") {
		t.Fatalf("json doc %q", got)
	}
	got = selectSQL("data.jsonl", "SELECT COUNT(*) FROM s3object", "<JSON><Type>LINES</Type></JSON>")
	if !strings.Contains(got, "2") {
		t.Fatalf("json lines %q", got)
	}
	got = selectSQL("data.parquet", "SELECT name FROM s3object WHERE age > 25", "<Parquet/>")
	if !strings.Contains(got, "alice") {
		t.Fatalf("parquet %q", got)
	}
	got = selectSQL("data.csv.gz", "SELECT name FROM s3object WHERE age >= 30", "<CompressionType>GZIP</CompressionType><CSV><FileHeaderInfo>USE</FileHeaderInfo></CSV>")
	if !strings.Contains(got, "alice") || strings.Contains(got, "bob") {
		t.Fatalf("gzip csv %q", got)
	}
}

var _ = io.Discard
