package s3select

import (
	"bytes"
	"testing"
)

func TestEventStreamRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteEvent(&buf, "Records", "application/octet-stream", []byte("alice,30\n")); err != nil {
		t.Fatal(err)
	}
	if err := WriteEvent(&buf, "End", "application/xml", nil); err != nil {
		t.Fatal(err)
	}
	msgs, err := DecodeAll(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Headers[":event-type"] != "Records" || string(msgs[0].Payload) != "alice,30\n" {
		t.Fatalf("%+v", msgs)
	}
}

func TestSelectCSVWhereLimit(t *testing.T) {
	res, err := Run([]byte("name,age\nalice,30\nbob,20\n"), "data.csv", Request{
		SQL:   "SELECT name FROM s3object WHERE age >= 30 LIMIT 1",
		Input: Input{Format: "CSV", FileHeaderInfo: "USE"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(res.Payload, []byte("alice")) {
		t.Fatalf("%s", res.Payload)
	}
}
