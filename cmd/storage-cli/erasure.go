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

func runErasure(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(`storage-cli erasure — production erasure pool operations

Usage:
  storage-cli erasure status
  storage-cli erasure heal
  storage-cli erasure rebalance
  storage-cli erasure expand --drives node:/path,node:/path,... [--set-id set-N]

Environment:
  DATASAFE_ENDPOINT         Default http://127.0.0.1:9000
  DATASAFE_ADMIN_USER       Default admin (alias: STORAGE_ADMIN_USER)
  DATASAFE_ADMIN_PASSWORD   Default admin (alias: STORAGE_ADMIN_PASSWORD)
  DATASAFE_ADMIN_TOKEN      Optional JWT; skips login when set
`)
		return nil
	}
	token, err := adminToken()
	if err != nil {
		return err
	}
	switch args[0] {
	case "status":
		return erasureJSON(token, http.MethodGet, "/api/v1/erasure/status", nil)
	case "heal":
		return erasureJSON(token, http.MethodPost, "/api/v1/erasure/heal", nil)
	case "rebalance":
		return erasureJSON(token, http.MethodPost, "/api/v1/erasure/rebalance", nil)
	case "expand":
		drives, setID, err := parseExpandArgs(args[1:])
		if err != nil {
			return err
		}
		body, _ := json.Marshal(map[string]any{"set_id": setID, "drives": drives})
		return erasureJSON(token, http.MethodPost, "/api/v1/erasure/expand", body)
	default:
		return fmt.Errorf("unknown erasure command %q", args[0])
	}
}

func parseExpandArgs(args []string) ([]string, string, error) {
	var drives []string
	setID := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--drives":
			if i+1 >= len(args) {
				return nil, "", fmt.Errorf("--drives requires a comma-separated list")
			}
			i++
			for _, p := range strings.Split(args[i], ",") {
				p = strings.TrimSpace(p)
				if p != "" {
					drives = append(drives, p)
				}
			}
		case "--set-id":
			if i+1 >= len(args) {
				return nil, "", fmt.Errorf("--set-id requires a value")
			}
			i++
			setID = args[i]
		default:
			return nil, "", fmt.Errorf("unknown flag %s", args[i])
		}
	}
	if len(drives) == 0 {
		return nil, "", fmt.Errorf("usage: storage-cli erasure expand --drives node:/path,...")
	}
	return drives, setID, nil
}

func adminToken() (string, error) {
	if tok := strings.TrimSpace(os.Getenv("DATASAFE_ADMIN_TOKEN")); tok != "" {
		return tok, nil
	}
	user := envOr("DATASAFE_ADMIN_USER", "STORAGE_ADMIN_USER", "admin")
	pass := envOr("DATASAFE_ADMIN_PASSWORD", "STORAGE_ADMIN_PASSWORD", "admin")
	endpoint := strings.TrimRight(envOr("DATASAFE_ENDPOINT", "S3FORK_ENDPOINT", "http://127.0.0.1:9000"), "/")
	payload, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	req, err := http.NewRequest(http.MethodPost, endpoint+"/api/v1/admin/login", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("admin login: HTTP %d %s", resp.StatusCode, bytes.TrimSpace(raw))
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", fmt.Errorf("admin login: empty token")
	}
	return out.Token, nil
}

func erasureJSON(token, method, path string, body []byte) error {
	endpoint := strings.TrimRight(envOr("DATASAFE_ENDPOINT", "S3FORK_ENDPOINT", "http://127.0.0.1:9000"), "/")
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
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: HTTP %d %s", method, path, resp.StatusCode, bytes.TrimSpace(raw))
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") == nil {
		fmt.Println(pretty.String())
		return nil
	}
	fmt.Println(string(raw))
	return nil
}
