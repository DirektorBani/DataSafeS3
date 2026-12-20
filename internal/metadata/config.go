package metadata

import (
	"encoding/json"
	"time"

	"github.com/DirektorBani/datasafe/internal/events"
	bolt "go.etcd.io/bbolt"
)

const (
	TrashBucketName         = ".datasafe-trash"
	EventObjectCreated      = "ObjectCreated"
	EventObjectDeleted      = "ObjectDeleted"
	EventBucketCreated      = "BucketCreated"
	EventBucketDeleted      = "BucketDeleted"
	EventUserCreated        = "UserCreated"
	EventMultipartCompleted = "MultipartCompleted"
)

type LogSinkEndpoint struct {
	Enabled  bool              `json:"enabled"`
	Address  string            `json:"address,omitempty"`
	Username string            `json:"username,omitempty"`
	Password string            `json:"password,omitempty"`
	Token    string            `json:"token,omitempty"`
	TLS      bool              `json:"tls,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Index    string            `json:"index,omitempty"`
}

type LoggingConfig struct {
	Syslog        LogSinkEndpoint `json:"syslog,omitempty"`
	Loki          LogSinkEndpoint `json:"loki,omitempty"`
	Elasticsearch LogSinkEndpoint `json:"elasticsearch,omitempty"`
	Webhook       LogSinkEndpoint `json:"webhook,omitempty"`
}

// ExternalS3Config stores credentials for an external S3-compatible endpoint
// (backups, gateway replication). Primary object storage remains local FSBackend.
type ExternalS3Config struct {
	Endpoint        string `json:"endpoint"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	Bucket          string `json:"bucket"`
	Region          string `json:"region"`
	UseSSL          bool   `json:"use_ssl"`
}

type SystemConfig struct {
	InitialSetupCompleted    bool             `json:"initial_setup_completed"`
	AdminFirstLoginCompleted bool             `json:"admin_first_login_completed"`
	AdminPasswordChanged     bool             `json:"admin_password_changed"`
	SoftDeleteEnabled        bool             `json:"soft_delete_enabled"`
	TrashRetentionDays       int              `json:"trash_retention_days"` // 1–3650 days
	ExternalS3               ExternalS3Config `json:"external_s3,omitempty"`
	LDAP                     LDAPConfig       `json:"ldap,omitempty"`
	OIDC                     OIDCConfig       `json:"oidc,omitempty"`
	MFA                      MFASettings      `json:"mfa,omitempty"`
	Cluster                  ClusterConfig    `json:"cluster,omitempty"`
	Logging                  LoggingConfig    `json:"logging,omitempty"`
	// KafkaBrokers is the last STORAGE_KAFKA_BROKERS value this process recorded.
	// It is compared at startup so a broker-list change is written to Activity.
	KafkaBrokers string `json:"kafka_brokers,omitempty"`
	// KMS is the console-saved Vault Transit config. SecretID and Token are sealed
	// at rest even when field encryption is off.
	// Per-node environment variables override these values and are not written here.
	KMS VaultKMSConfig `json:"kms,omitempty"`
	// SIEM is the native syslog / CEF / LEEF delivery target.
	SIEM SIEMConfig `json:"siem,omitempty"`
	// Audit holds checkpoint and WORM settings saved from the console.
	Audit AuditSettings `json:"audit,omitempty"`
}

// SIEMConfig is the native SIEM sink. TLS key material is a filesystem path.
type SIEMConfig struct {
	Enabled     bool   `json:"enabled"`
	Address     string `json:"address,omitempty"`
	Protocol    string `json:"protocol,omitempty"` // tcp | tls
	Format      string `json:"format,omitempty"`   // rfc5424 | cef | leef
	TLSCAFile   string `json:"tls_ca_file,omitempty"`
	TLSCertFile string `json:"tls_cert_file,omitempty"`
	TLSKeyFile  string `json:"tls_key_file,omitempty"`
	Hostname    string `json:"hostname,omitempty"`
	AppName     string `json:"app_name,omitempty"`
}

// AuditSettings controls checkpoint cadence and the optional WORM bucket.
type AuditSettings struct {
	WORMBucket         string `json:"worm_bucket,omitempty"`
	CheckpointInterval string `json:"checkpoint_interval,omitempty"`
	CheckpointEvery    int    `json:"checkpoint_every,omitempty"`
}

// VaultKMSConfig is the shared Vault Transit connection. SecretID and Token are secrets.
type VaultKMSConfig struct {
	Provider     string `json:"provider,omitempty"`
	Addr         string `json:"addr,omitempty"`
	Namespace    string `json:"namespace,omitempty"`
	TransitMount string `json:"transit_mount,omitempty"`
	CACert       string `json:"ca_cert,omitempty"`
	Auth         string `json:"auth,omitempty"`
	RoleID       string `json:"role_id,omitempty"`
	SecretID     string `json:"secret_id,omitempty"`
	Token        string `json:"token,omitempty"`
}

type TrashRecord struct {
	ID             string    `json:"id"`
	OriginalBucket string    `json:"original_bucket"`
	OriginalKey    string    `json:"original_key"`
	TrashKey       string    `json:"trash_key"`
	Size           int64     `json:"size"`
	VersionID      string    `json:"version_id,omitempty"`
	DeletedBy      string    `json:"deleted_by,omitempty"`
	DeletedAt      time.Time `json:"deleted_at"`
}

type ConsoleTokenRecord struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TokenHash string    `json:"token_hash"`
	UserID    string    `json:"user_id"`
	Username  string    `json:"username"`
	Scopes    []string  `json:"scopes"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

type WebhookRecord struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	URL       string            `json:"url"`
	Events    []string          `json:"events"`
	Headers   map[string]string `json:"headers,omitempty"`
	Enabled   bool              `json:"enabled"`
	CreatedAt time.Time         `json:"created_at"`
}

func (s *Store) GetSystemConfig() (SystemConfig, error) {
	var cfg SystemConfig
	cfg.TrashRetentionDays = 30
	err := s.db.View(func(tx *bolt.Tx) error {
		data := tx.Bucket([]byte("config")).Get([]byte("system"))
		if data == nil {
			return nil
		}
		return json.Unmarshal(data, &cfg)
	})
	if err != nil {
		return cfg, err
	}
	return DecryptSystemConfigWithKey(s.fieldenc, s.kmsKey(), cfg)
}

func (s *Store) PutSystemConfig(cfg SystemConfig) error {
	var err error
	cfg, err = EncryptSystemConfigWithKey(s.fieldenc, s.kmsKey(), cfg)
	if err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		data, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		return tx.Bucket([]byte("config")).Put([]byte("system"), data)
	})
}

func (s *Store) PutTrash(rec TrashRecord) error {
	_, err := s.putTrash(rec, nil)
	return err
}

// PutTrashWithOutbox writes the trash row and notification rows in one bolt transaction.
func (s *Store) PutTrashWithOutbox(rec TrashRecord, evs []events.OutboxRecord) (int, error) {
	return s.putTrash(rec, evs)
}

func (s *Store) putTrash(rec TrashRecord, evs []events.OutboxRecord) (int, error) {
	var dropped int
	err := s.db.Update(func(tx *bolt.Tx) error {
		data, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		if err := tx.Bucket([]byte("trash")).Put([]byte(rec.ID), data); err != nil {
			return err
		}
		n, err := insertOutboxBolt(tx, evs, s.maxPending())
		dropped = n
		return err
	})
	return dropped, err
}

func (s *Store) GetTrash(id string) (TrashRecord, error) {
	var rec TrashRecord
	err := s.db.View(func(tx *bolt.Tx) error {
		data := tx.Bucket([]byte("trash")).Get([]byte(id))
		if data == nil {
			return ErrNotFound
		}
		return json.Unmarshal(data, &rec)
	})
	return rec, err
}

func (s *Store) DeleteTrash(id string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("trash"))
		if b.Get([]byte(id)) == nil {
			return ErrNotFound
		}
		return b.Delete([]byte(id))
	})
}

func (s *Store) ListTrash(bucketFilter string) ([]TrashRecord, error) {
	var out []TrashRecord
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte("trash")).ForEach(func(_, v []byte) error {
			var rec TrashRecord
			if err := json.Unmarshal(v, &rec); err != nil {
				return err
			}
			if bucketFilter != "" && rec.OriginalBucket != bucketFilter {
				return nil
			}
			out = append(out, rec)
			return nil
		})
	})
	return out, err
}

func (s *Store) PutConsoleToken(rec ConsoleTokenRecord) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		data, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		return tx.Bucket([]byte("api_tokens")).Put([]byte(rec.ID), data)
	})
}

func (s *Store) GetConsoleToken(id string) (ConsoleTokenRecord, error) {
	var rec ConsoleTokenRecord
	err := s.db.View(func(tx *bolt.Tx) error {
		data := tx.Bucket([]byte("api_tokens")).Get([]byte(id))
		if data == nil {
			return ErrNotFound
		}
		return json.Unmarshal(data, &rec)
	})
	return rec, err
}

func (s *Store) FindConsoleTokenByHash(hash string) (ConsoleTokenRecord, error) {
	var found ConsoleTokenRecord
	var ok bool
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte("api_tokens")).ForEach(func(_, v []byte) error {
			var rec ConsoleTokenRecord
			if err := json.Unmarshal(v, &rec); err != nil {
				return err
			}
			if rec.TokenHash == hash {
				found = rec
				ok = true
			}
			return nil
		})
	})
	if err != nil {
		return ConsoleTokenRecord{}, err
	}
	if !ok {
		return ConsoleTokenRecord{}, ErrNotFound
	}
	return found, nil
}

func (s *Store) ListConsoleTokens(userID string) ([]ConsoleTokenRecord, error) {
	var out []ConsoleTokenRecord
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte("api_tokens")).ForEach(func(_, v []byte) error {
			var rec ConsoleTokenRecord
			if err := json.Unmarshal(v, &rec); err != nil {
				return err
			}
			if userID != "" && rec.UserID != userID {
				return nil
			}
			out = append(out, rec)
			return nil
		})
	})
	return out, err
}

func (s *Store) DeleteConsoleToken(id string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("api_tokens"))
		if b.Get([]byte(id)) == nil {
			return ErrNotFound
		}
		return b.Delete([]byte(id))
	})
}

func (s *Store) PutWebhook(rec WebhookRecord) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		data, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		return tx.Bucket([]byte("webhooks")).Put([]byte(rec.ID), data)
	})
}

func (s *Store) GetWebhook(id string) (WebhookRecord, error) {
	var rec WebhookRecord
	err := s.db.View(func(tx *bolt.Tx) error {
		data := tx.Bucket([]byte("webhooks")).Get([]byte(id))
		if data == nil {
			return ErrNotFound
		}
		return json.Unmarshal(data, &rec)
	})
	return rec, err
}

func (s *Store) ListWebhooks() ([]WebhookRecord, error) {
	var out []WebhookRecord
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte("webhooks")).ForEach(func(_, v []byte) error {
			var rec WebhookRecord
			if err := json.Unmarshal(v, &rec); err != nil {
				return err
			}
			out = append(out, rec)
			return nil
		})
	})
	return out, err
}

func (s *Store) DeleteWebhook(id string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("webhooks"))
		if b.Get([]byte(id)) == nil {
			return ErrNotFound
		}
		return b.Delete([]byte(id))
	})
}
