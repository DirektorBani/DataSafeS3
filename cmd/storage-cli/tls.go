package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/DirektorBani/datasafe/internal/tlsconfig"
)

func runTLS(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(`storage-cli tls — certificate helpers

Usage:
  storage-cli tls init [flags]

Flags:
  --mode self-signed|internal-ca|pem   Default self-signed
  --hosts host1,host2                  SAN list (default localhost,127.0.0.1)
  --out-dir DIR                        Output directory (default ./tls)
  --cert FILE --key FILE               Required for --mode pem
  --ca-dir DIR                         Internal CA directory
  --env-file FILE                      Write STORAGE_TLS_* variables
  --client-auth                        Issue a client certificate (internal-ca)
  --client-cn NAME                     Client certificate CN
  --days N                             Lifetime in days (default 825)
  --owner UID[:GID]                    chown written PEM files (container UID 65532)
`)
		return nil
	}
	if args[0] != "init" {
		return fmt.Errorf("unknown tls command %q", args[0])
	}
	return runTLSInit(args[1:])
}

func runTLSInit(args []string) error {
	opts := tlsconfig.InitOptions{Mode: tlsconfig.ModeSelfSigned, Days: 825}
	interactive := isInteractive() && len(args) == 0
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--mode":
			i++
			if i >= len(args) {
				return fmt.Errorf("--mode requires a value")
			}
			opts.Mode = args[i]
		case "--hosts":
			i++
			if i >= len(args) {
				return fmt.Errorf("--hosts requires a value")
			}
			opts.Hosts = splitComma(args[i])
		case "--out-dir":
			i++
			if i >= len(args) {
				return fmt.Errorf("--out-dir requires a value")
			}
			opts.OutDir = args[i]
		case "--cert":
			i++
			if i >= len(args) {
				return fmt.Errorf("--cert requires a value")
			}
			opts.CertFile = args[i]
		case "--key":
			i++
			if i >= len(args) {
				return fmt.Errorf("--key requires a value")
			}
			opts.KeyFile = args[i]
		case "--ca-dir":
			i++
			if i >= len(args) {
				return fmt.Errorf("--ca-dir requires a value")
			}
			opts.CADir = args[i]
		case "--env-file":
			i++
			if i >= len(args) {
				return fmt.Errorf("--env-file requires a value")
			}
			opts.EnvFile = args[i]
		case "--client-auth":
			opts.ClientAuth = true
		case "--client-cn":
			i++
			if i >= len(args) {
				return fmt.Errorf("--client-cn requires a value")
			}
			opts.ClientCN = args[i]
		case "--days":
			i++
			if i >= len(args) {
				return fmt.Errorf("--days requires a value")
			}
			var n int
			if _, err := fmt.Sscanf(args[i], "%d", &n); err != nil {
				return fmt.Errorf("--days: %w", err)
			}
			opts.Days = n
		case "--owner":
			i++
			if i >= len(args) {
				return fmt.Errorf("--owner requires a value")
			}
			opts.Owner = args[i]
		default:
			return fmt.Errorf("unknown flag %s", args[i])
		}
	}
	if interactive {
		in := bufio.NewReader(os.Stdin)
		opts.Mode = prompt(in, "Mode (self-signed/internal-ca/pem)", opts.Mode)
		opts.Hosts = splitComma(prompt(in, "Hosts (comma-separated)", "localhost,127.0.0.1"))
		opts.OutDir = prompt(in, "Output directory", "./tls")
		if opts.Mode == tlsconfig.ModePEM {
			opts.CertFile = prompt(in, "Certificate PEM path", "")
			opts.KeyFile = prompt(in, "Private key PEM path", "")
		}
		opts.EnvFile = prompt(in, "Env file to update (empty skip)", "")
	}
	res, err := tlsconfig.Init(opts)
	if err != nil {
		return err
	}
	fmt.Print(tlsconfig.FormatChecklist(res))
	return nil
}

func splitComma(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func prompt(in *bufio.Reader, label, def string) string {
	if def != "" {
		fmt.Fprintf(os.Stderr, "%s [%s]: ", label, def)
	} else {
		fmt.Fprintf(os.Stderr, "%s: ", label)
	}
	line, _ := in.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func isInteractive() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
