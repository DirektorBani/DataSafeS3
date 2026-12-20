package siem

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"sync"
	"time"
)

// Client writes RFC 5424 frames over TCP or TLS (optional mTLS).
type Client struct {
	cfg  Config
	mu   sync.Mutex
	conn net.Conn
}

// NewClient returns a disconnected client. The first Send dials.
func NewClient(cfg Config) *Client {
	return &Client{cfg: cfg.Normalize()}
}

// Config returns the normalized config.
func (c *Client) Config() Config {
	if c == nil {
		return Config{}
	}
	return c.cfg
}

// Send writes one newline-terminated syslog frame.
func (c *Client) Send(ctx context.Context, frame string) error {
	if c == nil {
		return fmt.Errorf("siem client is nil")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureLocked(ctx); err != nil {
		return err
	}
	deadline := time.Now().Add(8 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.conn.SetDeadline(deadline)
	_, err := c.conn.Write([]byte(frame + "\n"))
	if err != nil {
		_ = c.conn.Close()
		c.conn = nil
		return err
	}
	return nil
}

// Close drops the connection.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}

func (c *Client) ensureLocked(ctx context.Context) error {
	if c.conn != nil {
		return nil
	}
	d := net.Dialer{Timeout: 8 * time.Second}
	switch c.cfg.Protocol {
	case ProtocolTLS:
		tlsCfg, err := tlsConfig(c.cfg)
		if err != nil {
			return err
		}
		conn, err := tls.DialWithDialer(&d, "tcp", c.cfg.Address, tlsCfg)
		if err != nil {
			return err
		}
		c.conn = conn
		return nil
	default:
		conn, err := d.DialContext(ctx, "tcp", c.cfg.Address)
		if err != nil {
			return err
		}
		c.conn = conn
		return nil
	}
}

func tlsConfig(cfg Config) (*tls.Config, error) {
	out := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.TLSCAFile != "" {
		pem, err := os.ReadFile(cfg.TLSCAFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("siem tls ca file has no certificates")
		}
		out.RootCAs = pool
	}
	if cfg.TLSCertFile != "" || cfg.TLSKeyFile != "" {
		if cfg.TLSCertFile == "" || cfg.TLSKeyFile == "" {
			return nil, fmt.Errorf("siem mTLS requires both cert and key files")
		}
		cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			return nil, err
		}
		out.Certificates = []tls.Certificate{cert}
	}
	return out, nil
}
