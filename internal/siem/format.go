// Package siem formats and delivers audit events to native SIEM collectors.
package siem

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
)

const (
	FormatRFC5424 = "rfc5424"
	FormatCEF     = "cef"
	FormatLEEF    = "leef"

	ProtocolTCP = "tcp"
	ProtocolTLS = "tls"
)

// Event is the SIEM view of one activity or outbox notification.
type Event struct {
	ID           string
	Timestamp    time.Time
	User         string
	Action       string
	ResourceType string
	ResourceName string
	IPAddress    string
	Seq          int64
	Hash         string
	Severity     int
}

// Config is the delivery target.
type Config struct {
	Enabled     bool
	Address     string
	Protocol    string
	Format      string
	TLSCAFile   string
	TLSCertFile string
	TLSKeyFile  string
	Hostname    string
	AppName     string
	Facility    int
}

// Normalize fills defaults.
func (c Config) Normalize() Config {
	c.Address = strings.TrimSpace(c.Address)
	c.Protocol = strings.ToLower(strings.TrimSpace(c.Protocol))
	c.Format = strings.ToLower(strings.TrimSpace(c.Format))
	if c.Protocol == "" {
		c.Protocol = ProtocolTCP
	}
	if c.Format == "" {
		c.Format = FormatCEF
	}
	if c.Hostname == "" {
		h, _ := os.Hostname()
		if h == "" {
			h = "datasafe"
		}
		c.Hostname = h
	}
	if c.AppName == "" {
		c.AppName = "datasafe"
	}
	if c.Facility <= 0 {
		c.Facility = 16 // local0
	}
	return c
}

// EnabledTarget is true when delivery should dial.
func (c Config) EnabledTarget() bool {
	c = c.Normalize()
	return c.Enabled && c.Address != ""
}

// FormatMessage builds the syslog payload for cfg.Format.
func FormatMessage(cfg Config, ev Event) string {
	cfg = cfg.Normalize()
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	if ev.Severity <= 0 {
		ev.Severity = 6
	}
	var msg string
	switch cfg.Format {
	case FormatLEEF:
		msg = FormatLEEFMessage(ev)
	case FormatRFC5424:
		msg = FormatRFC5424Body(ev)
	default:
		msg = FormatCEFMessage(ev)
	}
	return FormatRFC5424Frame(cfg, ev, msg)
}

// FormatRFC5424Frame wraps msg in an RFC 5424 header.
func FormatRFC5424Frame(cfg Config, ev Event, msg string) string {
	cfg = cfg.Normalize()
	pri := cfg.Facility*8 + ev.Severity
	if ev.Severity <= 0 {
		pri = cfg.Facility*8 + 6
	}
	ts := ev.Timestamp.UTC().Format("2006-01-02T15:04:05.000Z07:00")
	msgid := ev.Action
	if msgid == "" {
		msgid = "-"
	}
	sd := fmt.Sprintf(`[datasafe@32473 seq="%d" hash="%s" user="%s" action="%s"]`,
		ev.Seq, sdEscape(ev.Hash), sdEscape(ev.User), sdEscape(ev.Action))
	return fmt.Sprintf("<%d>1 %s %s %s - %s %s %s",
		pri, ts, nilDash(cfg.Hostname), nilDash(cfg.AppName), msgid, sd, msg)
}

// FormatRFC5424Body is a compact key=value body used when format is rfc5424.
func FormatRFC5424Body(ev Event) string {
	return fmt.Sprintf("id=%s user=%s action=%s resource_type=%s resource=%s ip=%s seq=%d hash=%s",
		ev.ID, ev.User, ev.Action, ev.ResourceType, ev.ResourceName, ev.IPAddress, ev.Seq, ev.Hash)
}

// FormatCEFMessage builds ArcSight CEF suitable for MaxPatrol, KUMA, ELK, and Splunk.
func FormatCEFMessage(ev Event) string {
	name := ev.Action
	if name == "" {
		name = "activity"
	}
	sev := ev.Severity
	if sev <= 0 {
		sev = 3
	}
	ext := []string{
		"rt=" + cefEscape(ev.Timestamp.UTC().Format(time.RFC3339)),
		"suser=" + cefEscape(ev.User),
		"act=" + cefEscape(ev.Action),
		"cs1Label=resourceType",
		"cs1=" + cefEscape(ev.ResourceType),
		"cs2Label=resourceName",
		"cs2=" + cefEscape(ev.ResourceName),
		"src=" + cefEscape(ev.IPAddress),
		"externalId=" + cefEscape(ev.ID),
		"cn1Label=seq",
		fmt.Sprintf("cn1=%d", ev.Seq),
		"cs3Label=hash",
		"cs3=" + cefEscape(ev.Hash),
	}
	return fmt.Sprintf("CEF:0|DataSafeS3|DataSafeS3|1.0|%s|%s|%d|%s",
		cefEscape(ev.Action), cefEscape(name), sev, strings.Join(ext, " "))
}

// FormatLEEFMessage builds IBM LEEF 2.0 suitable for QRadar-style collectors
// and the same MaxPatrol / KUMA / ELK / Splunk pipelines.
func FormatLEEFMessage(ev Event) string {
	attrs := []string{
		"devTime=" + leefEscape(ev.Timestamp.UTC().Format(time.RFC3339)),
		"usrName=" + leefEscape(ev.User),
		"action=" + leefEscape(ev.Action),
		"resourceType=" + leefEscape(ev.ResourceType),
		"resource=" + leefEscape(ev.ResourceName),
		"src=" + leefEscape(ev.IPAddress),
		"identSrc=" + leefEscape(ev.ID),
		fmt.Sprintf("seq=%d", ev.Seq),
		"hash=" + leefEscape(ev.Hash),
	}
	return fmt.Sprintf("LEEF:2.0|DataSafeS3|DataSafeS3|1.0|%s|%s",
		leefEscape(ev.Action), strings.Join(attrs, "\t"))
}

func cefEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `|`, `\|`)
	s = strings.ReplaceAll(s, `=`, `\=`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}

func leefEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\t", `\t`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}

func sdEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, `]`, `\]`)
	return s
}

func nilDash(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	for _, r := range s {
		if unicode.IsSpace(r) {
			return strings.ReplaceAll(s, " ", "_")
		}
	}
	return s
}
