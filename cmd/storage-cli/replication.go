package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

func runReplication(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(`storage-cli replication — DR diff, repair, and fail-back

Usage:
  storage-cli replication diff --source BUCKET --target BUCKET [--prefix P] [--rule ID]
  storage-cli replication repair --source BUCKET --target BUCKET [--dry-run] [--delete-extra] [--apply-deletes]
  storage-cli replication failback --source BUCKET --target BUCKET [--dry-run] [--reverse-rules]

Admin API:
  DATASAFE_ADMIN_ENDPOINT  Default DATASAFE_ENDPOINT
  DATASAFE_ADMIN_TOKEN     Bearer token (or login with DATASAFE_ADMIN_USER / DATASAFE_ADMIN_PASSWORD)
`)
		return nil
	}
	switch args[0] {
	case "diff":
		return runReplicationDiff(args[1:])
	case "repair":
		return runReplicationRepair(args[1:])
	case "failback":
		return runReplicationFailback(args[1:])
	default:
		return fmt.Errorf("unknown replication subcommand %q", args[0])
	}
}

func runReplicationDiff(args []string) error {
	src, dst, prefix, rule, _, _, _, err := parseReplicationFlags(args)
	if err != nil {
		return err
	}
	return postAdminJSON("/api/v1/replication/diff", map[string]any{
		"source_bucket": src, "target_bucket": dst, "prefix": prefix, "rule_id": rule,
	})
}

func runReplicationRepair(args []string) error {
	src, dst, prefix, rule, dry, extra, deletes, err := parseReplicationFlags(args)
	if err != nil {
		return err
	}
	return postAdminJSON("/api/v1/replication/repair", map[string]any{
		"source_bucket": src, "target_bucket": dst, "prefix": prefix, "rule_id": rule,
		"dry_run": dry, "delete_extra": extra, "apply_deletes": deletes,
	})
}

func runReplicationFailback(args []string) error {
	src, dst, _, rule, dry, _, _, err := parseReplicationFlags(args)
	if err != nil {
		return err
	}
	reverse := hasFlag(args, "--reverse-rules")
	return postAdminJSON("/api/v1/replication/failback", map[string]any{
		"source_bucket": src, "target_bucket": dst, "rule_id": rule,
		"dry_run": dry, "reverse_rules": reverse,
	})
}

func parseReplicationFlags(args []string) (src, dst, prefix, rule string, dry, extra, deletes bool, err error) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--source":
			i++
			if i < len(args) {
				src = args[i]
			}
		case "--target":
			i++
			if i < len(args) {
				dst = args[i]
			}
		case "--prefix":
			i++
			if i < len(args) {
				prefix = args[i]
			}
		case "--rule":
			i++
			if i < len(args) {
				rule = args[i]
			}
		case "--dry-run":
			dry = true
		case "--delete-extra":
			extra = true
		case "--apply-deletes":
			deletes = true
		}
	}
	if src == "" || dst == "" {
		return "", "", "", "", false, false, false, fmt.Errorf("--source and --target are required")
	}
	return src, dst, prefix, rule, dry, extra, deletes, nil
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func postAdminJSON(path string, payload map[string]any) error {
	token, err := adminToken()
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(envOr("DATASAFE_ADMIN_ENDPOINT", "DATASAFE_ENDPOINT", "http://127.0.0.1:9000"), "/")
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, endpoint+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("admin api %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, body, "", "  ") == nil {
		fmt.Println(pretty.String())
		return nil
	}
	fmt.Println(string(body))
	return nil
}

func adminToken() (string, error) {
	if tok := strings.TrimSpace(os.Getenv("DATASAFE_ADMIN_TOKEN")); tok != "" {
		return tok, nil
	}
	user := envOr("DATASAFE_ADMIN_USER", "", "admin")
	pass := envOr("DATASAFE_ADMIN_PASSWORD", "", "admin")
	endpoint := strings.TrimRight(envOr("DATASAFE_ADMIN_ENDPOINT", "DATASAFE_ENDPOINT", "http://127.0.0.1:9000"), "/")
	raw, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	resp, err := http.Post(endpoint+"/api/v1/admin/login", "application/json", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("admin login failed: %s", strings.TrimSpace(string(body)))
	}
	var out map[string]string
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	if out["token"] == "" {
		return "", fmt.Errorf("admin login returned no token")
	}
	return out["token"], nil
}
