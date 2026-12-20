package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func runScrub(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(`storage-cli scrub — bit-rot scrubber and bucket verification

Usage:
  storage-cli scrub status
  storage-cli scrub run [--bucket NAME]
  storage-cli scrub verify BUCKET [--out FILE]
  storage-cli scrub report BUCKET [--out FILE]

Admin credentials:
  DATASAFE_ADMIN_TOKEN     JWT or API token (preferred)
  DATASAFE_ADMIN_USER      default admin
  DATASAFE_ADMIN_PASSWORD  default admin
`)
		return nil
	}
	endpoint := strings.TrimRight(envOr("DATASAFE_ENDPOINT", "S3FORK_ENDPOINT", "http://127.0.0.1:9000"), "/")
	token, err := adminToken(endpoint)
	if err != nil {
		return err
	}
	switch args[0] {
	case "status":
		return scrubGET(endpoint, token, "/api/v1/scrub/status", "")
	case "run":
		bucket := flagValue(args[1:], "--bucket")
		body, _ := json.Marshal(map[string]string{"bucket": bucket})
		return scrubPOST(endpoint, token, "/api/v1/scrub/run", body, "")
	case "verify":
		if len(args) < 2 {
			return fmt.Errorf("usage: storage-cli scrub verify BUCKET [--out FILE]")
		}
		out := flagValue(args[2:], "--out")
		return scrubPOST(endpoint, token, "/api/v1/buckets/"+args[1]+"/verify", []byte("{}"), out)
	case "report":
		if len(args) < 2 {
			return fmt.Errorf("usage: storage-cli scrub report BUCKET [--out FILE]")
		}
		out := flagValue(args[2:], "--out")
		return scrubGET(endpoint, token, "/api/v1/buckets/"+args[1]+"/verify/report?download=1", out)
	default:
		return fmt.Errorf("unknown scrub command: %s", args[0])
	}
}

func flagValue(args []string, name string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(args[i], name+"=") {
			return strings.TrimPrefix(args[i], name+"=")
		}
	}
	return ""
}

func adminToken(endpoint string) (string, error) {
	if tok := strings.TrimSpace(os.Getenv("DATASAFE_ADMIN_TOKEN")); tok != "" {
		return tok, nil
	}
	user := envOr("DATASAFE_ADMIN_USER", "", "admin")
	pass := envOr("DATASAFE_ADMIN_PASSWORD", "", "admin")
	body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	req, err := http.NewRequest(http.MethodPost, endpoint+"/api/v1/admin/login", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("admin login HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", fmt.Errorf("admin login returned no token")
	}
	return out.Token, nil
}

func scrubGET(endpoint, token, path, out string) error {
	return scrubDo(http.MethodGet, endpoint, token, path, nil, out)
}

func scrubPOST(endpoint, token, path string, body []byte, out string) error {
	return scrubDo(http.MethodPost, endpoint, token, path, body, out)
}

func scrubDo(method, endpoint, token, path string, body []byte, out string) error {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, endpoint+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != "" {
		return os.WriteFile(out, raw, 0o644)
	}
	_, err = os.Stdout.Write(raw)
	if len(raw) == 0 || raw[len(raw)-1] != '\n' {
		fmt.Println()
	}
	return err
}
