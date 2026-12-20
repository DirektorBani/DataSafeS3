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

	"github.com/DirektorBani/datasafe/internal/audit"
)

func runAudit(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(`storage-cli audit — tamper-evident activity log

Usage:
  storage-cli audit verify [--file activity.json] [--checkpoints checkpoints.json] [--pubkey HEX]
  storage-cli audit checkpoint

verify without --file calls GET /api/v1/audit/verify on the running server.
With --file it checks a local export. checkpoint asks the server to emit a signed manifest.

Admin auth:
  DATASAFE_ADMIN_TOKEN
  or DATASAFE_ADMIN_USER / DATASAFE_ADMIN_PASSWORD (defaults admin / admin)
`)
		return nil
	}
	switch args[0] {
	case "verify":
		return runAuditVerify(args[1:])
	case "checkpoint":
		return runAuditCheckpoint()
	default:
		return fmt.Errorf("unknown audit subcommand %q (try: audit verify)", args[0])
	}
}

func runAuditVerify(args []string) error {
	file, cpsFile, pubHex := "", "", ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--file":
			i++
			if i >= len(args) {
				return fmt.Errorf("--file requires a path")
			}
			file = args[i]
		case "--checkpoints":
			i++
			if i >= len(args) {
				return fmt.Errorf("--checkpoints requires a path")
			}
			cpsFile = args[i]
		case "--pubkey":
			i++
			if i >= len(args) {
				return fmt.Errorf("--pubkey requires a hex key")
			}
			pubHex = args[i]
		default:
			return fmt.Errorf("unknown flag %s", args[i])
		}
	}
	if file != "" {
		return verifyLocalAudit(file, cpsFile, pubHex)
	}
	tok, err := adminToken()
	if err != nil {
		return err
	}
	body, status, err := adminJSON(http.MethodGet, "/api/v1/audit/verify", tok, nil)
	if err != nil {
		return err
	}
	fmt.Println(string(body))
	if status != http.StatusOK {
		return fmt.Errorf("audit verify failed with HTTP %d", status)
	}
	var res audit.VerifyResult
	if err := json.Unmarshal(body, &res); err != nil {
		return err
	}
	if !res.OK {
		return fmt.Errorf("audit chain verification failed")
	}
	return nil
}

func verifyLocalAudit(file, cpsFile, pubHex string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var wrap struct {
		Events []audit.Record `json:"events"`
	}
	recs := []audit.Record{}
	if err := json.Unmarshal(raw, &wrap); err == nil && wrap.Events != nil {
		recs = wrap.Events
	} else if err := json.Unmarshal(raw, &recs); err != nil {
		return fmt.Errorf("activity file: %w", err)
	}
	var cps []audit.Checkpoint
	if cpsFile != "" {
		craw, err := os.ReadFile(cpsFile)
		if err != nil {
			return err
		}
		var cwrap struct {
			Checkpoints []audit.Checkpoint `json:"checkpoints"`
			PublicKey   string             `json:"public_key"`
		}
		if err := json.Unmarshal(craw, &cwrap); err == nil && (cwrap.Checkpoints != nil || cwrap.PublicKey != "") {
			cps = cwrap.Checkpoints
			if pubHex == "" {
				pubHex = cwrap.PublicKey
			}
		} else if err := json.Unmarshal(craw, &cps); err != nil {
			return fmt.Errorf("checkpoints file: %w", err)
		}
	}
	var pub []byte
	if pubHex != "" {
		parsed, err := audit.ParsePublicKeyHex(pubHex)
		if err != nil {
			return err
		}
		pub = parsed
	}
	res := audit.VerifyChain(recs, cps, pub)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(res)
	if !res.OK {
		return fmt.Errorf("audit chain verification failed")
	}
	return nil
}

func runAuditCheckpoint() error {
	tok, err := adminToken()
	if err != nil {
		return err
	}
	body, status, err := adminJSON(http.MethodPost, "/api/v1/audit/checkpoint", tok, nil)
	if err != nil {
		return err
	}
	fmt.Println(string(body))
	if status >= 300 {
		return fmt.Errorf("checkpoint failed with HTTP %d", status)
	}
	return nil
}

func runEvidencePack(args []string) error {
	out := ""
	bucket := ""
	prefix := ""
	period := "all"
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-o", "--output":
			i++
			if i >= len(args) {
				return fmt.Errorf("%s requires a path", args[i-1])
			}
			out = args[i]
		case "--bucket":
			i++
			if i >= len(args) {
				return fmt.Errorf("--bucket requires a name")
			}
			bucket = args[i]
		case "--prefix":
			i++
			if i >= len(args) {
				return fmt.Errorf("--prefix requires a value")
			}
			prefix = args[i]
		case "--period":
			i++
			if i >= len(args) {
				return fmt.Errorf("--period requires a value")
			}
			period = args[i]
		case "help", "--help", "-h":
			fmt.Print(`storage-cli evidence-pack — download a signed evidence zip

Usage:
  storage-cli evidence-pack [-o pack.zip] [--bucket NAME] [--prefix P] [--period all|30d]
`)
			return nil
		default:
			return fmt.Errorf("unknown flag %s", args[i])
		}
	}
	if out == "" {
		out = fmt.Sprintf("evidence-pack-%s.zip", time.Now().UTC().Format("20060102T150405Z"))
	}
	tok, err := adminToken()
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"bucket": bucket, "prefix": prefix, "period": period})
	req, err := http.NewRequest(http.MethodPost, adminBase()+"/api/v1/evidence-pack", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("evidence pack HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if _, err := audit.VerifyEvidencePack(body, nil); err != nil {
		return fmt.Errorf("downloaded pack failed signature verification: %w", err)
	}
	if err := os.WriteFile(out, body, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d bytes), manifest signature verified\n", out, len(body))
	return nil
}

func adminBase() string {
	return strings.TrimRight(envOr("DATASAFE_ADMIN_ENDPOINT", "DATASAFE_ENDPOINT", "S3FORK_ENDPOINT", "http://127.0.0.1:9000"), "/")
}

func adminToken() (string, error) {
	if tok := strings.TrimSpace(os.Getenv("DATASAFE_ADMIN_TOKEN")); tok != "" {
		return tok, nil
	}
	user := envOr("DATASAFE_ADMIN_USER", "STORAGE_ADMIN_USER", "admin")
	pass := envOr("DATASAFE_ADMIN_PASSWORD", "STORAGE_ADMIN_PASSWORD", "admin")
	payload, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	resp, err := http.Post(adminBase()+"/api/v1/admin/login", "application/json", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("admin login HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", fmt.Errorf("admin login returned no token")
	}
	return out.Token, nil
}

func adminJSON(method, path, token string, payload []byte) ([]byte, int, error) {
	var rdr io.Reader
	if payload != nil {
		rdr = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, adminBase()+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return body, resp.StatusCode, err
}
