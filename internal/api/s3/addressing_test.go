package s3

import "testing"

func TestSplitVirtualHost(t *testing.T) {
	domains := []string{"s3.example.com"}
	b, ok := SplitVirtualHost("photos.s3.example.com:9000", domains)
	if !ok || b != "photos" {
		t.Fatalf("got %q %v", b, ok)
	}
	b, ok = SplitVirtualHost("my.bucket.s3.example.com", domains)
	if !ok || b != "my.bucket" {
		t.Fatalf("dotted bucket: %q %v", b, ok)
	}
	if _, ok := SplitVirtualHost("s3.example.com", domains); ok {
		t.Fatal("apex host must stay path-style")
	}
	b, ok = SplitVirtualHost("logs.localhost:9000", nil)
	if !ok || b != "logs" {
		t.Fatalf("localhost virtual host: %q %v", b, ok)
	}
}
