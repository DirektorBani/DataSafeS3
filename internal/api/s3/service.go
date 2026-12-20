package s3

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DirektorBani/datasafe/internal/auth"
	"github.com/DirektorBani/datasafe/internal/events"
	"github.com/DirektorBani/datasafe/internal/federation"
	"github.com/DirektorBani/datasafe/internal/kms"
	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/policy"
	"github.com/DirektorBani/datasafe/internal/storage"
)

type Service struct {
	Backend  storage.ObjectBackend
	Meta     metadata.MetadataStore
	Signer   *auth.Signer
	Region   string
	OwnerKey string
	SSE      *storage.SSECipher
	Local    *kms.Local
	vault    atomic.Value // vaultSlot
	// FederationPeers lists registered peer clusters for cross-node GetObject.
	FederationPeers func() ([]metadata.FederationCluster, error)
	// OnObjectEvent is called after successful put/delete/copy (event: put|delete|copy).
	// Replication enqueue uses this. Bucket-notification HTTP does not.
	OnObjectEvent func(event, bucket, key string)
	// OnBucketNotification is the legacy direct HTTP path used only by
	// EmitBucketNotification. The server delivers bucket notifications from the outbox.
	OnBucketNotification func(webhookURL, event, bucket, key string, size int64)
	// ObjectOutbox builds durable rows for this object mutation.
	// kind is "put", "delete", or "multipart". Nil writes no rows from this path.
	ObjectOutbox func(ctx context.Context, bucket metadata.BucketRecord, obj metadata.ObjectRecord, kind string) []events.OutboxRecord
	// OnOutboxDropped reports rows the pending cap marked dropped inside the commit.
	OnOutboxDropped func(n int)
	// ReplicateObject copies the stored bytes to other HA nodes after a local write.
	// Nil when this process is not in an HA group. The copy is the ciphertext on disk.
	ReplicateObject func(ctx context.Context, bucket, key, versionID string)
	// FetchStoredObject copies stored bytes onto this disk when metadata names
	// the object and the local file is missing. Nil outside an HA group.
	FetchStoredObject func(ctx context.Context, bucket, key, versionID string) error
	// OnReplicationConfigChanged applies an S3 ReplicationConfiguration onto
	// the site/gateway engines. Nil skips engine translation.
	OnReplicationConfigChanged func(storageBucket string, cfg metadata.BucketReplicationConfig, deleted bool) error
	// putStripes serializes writers of one key on this process so the file,
	// etag, and metadata row belong to the same last writer.
	putStripes [64]sync.Mutex
}

type vaultSlot struct {
	src kms.DEKSource
}

func NewService(backend storage.ObjectBackend, meta metadata.MetadataStore, signer *auth.Signer, region, ownerKey string) *Service {
	s := &Service{
		Backend:  backend,
		Meta:     meta,
		Signer:   signer,
		Region:   region,
		OwnerKey: ownerKey,
	}
	s.vault.Store(vaultSlot{})
	return s
}

// SetVaultKMS installs or clears the Transit provider. Nil keeps SSE-KMS on the local key.
func (s *Service) SetVaultKMS(src kms.DEKSource) {
	if s == nil {
		return
	}
	s.vault.Store(vaultSlot{src: src})
}

// VaultKMS is the Transit provider, or nil when Vault is not enabled.
func (s *Service) VaultKMS() kms.DEKSource {
	if s == nil {
		return nil
	}
	v, _ := s.vault.Load().(vaultSlot)
	return v.src
}

// SetSSE enables SSE-S3 encryption for object payloads.
func (s *Service) SetSSE(c *storage.SSECipher) {
	s.SSE = c
}

func (s *Service) IsPublicReadBucket(logicalBucket string) bool {
	buckets, err := s.Meta.ListBuckets()
	if err != nil {
		return false
	}
	for _, rec := range buckets {
		if rec.Name == logicalBucket && rec.Visibility == "public-read" {
			return true
		}
	}
	return false
}

func (s *Service) PublicReadStorageKey(logicalBucket string) (string, error) {
	return s.publicReadStorageKey(logicalBucket)
}

func (s *Service) publicReadStorageKey(logicalBucket string) (string, error) {
	buckets, err := s.Meta.ListBuckets()
	if err != nil {
		return "", err
	}
	for _, rec := range buckets {
		if rec.Name == logicalBucket && rec.Visibility == "public-read" {
			return rec.EffectiveStorageKey(), nil
		}
	}
	return "", metadata.ErrNotFound
}

func (s *Service) Authorize(logicalBucket, key, action, principal string) bool {
	return s.AuthorizeRequest(logicalBucket, key, action, principal, "", false)
}

// AuthorizeRequest is Authorize with the caller address. A bucket policy that
// names this access key is the only allow for that key: a bucket grant cannot
// widen it. ListAllMyBuckets is allowed when the key's owner owns a bucket,
// holds a grant, is an administrator or operator, or a policy allows that
// action. A key with none of those is HTTP 403, not an empty 200.
func (s *Service) AuthorizeRequest(logicalBucket, key, action, principal, sourceIP string, secure bool) bool {
	if principal == "" {
		return false
	}
	if principal == s.OwnerKey {
		return true
	}
	if logicalBucket == "" {
		return s.allowListAllMyBuckets(principal)
	}
	_, rec, err := s.ResolveBucketKey(principal, logicalBucket)
	if err != nil {
		return false
	}
	resource := policy.BucketARN(logicalBucket)
	if key != "" {
		resource = policy.ObjectARN(logicalBucket, key)
	}
	if ak, err := s.Meta.GetAccessKey(principal); err == nil {
		if policyBindsAccessKey(rec.Policy, ak.AccessKey) {
			return policy.EvaluateContext(rec.Policy, policy.EvalContext{
				Action:          action,
				Resource:        resource,
				Principals:      []string{ak.AccessKey, policy.AccessKeyARN(ak.AccessKey)},
				SourceIP:        sourceIP,
				SecureTransport: secure,
			})
		}
		if !s.bucketVisibleToAccessKey(ak, rec) {
			return false
		}
		var allowed bool
		if auth.IsS3WriteAction(action) {
			if key != "" {
				allowed = s.objectWritableByAccessKey(ak, rec, key)
			} else {
				allowed = s.bucketWritableByAccessKey(ak, rec)
			}
		} else if key != "" {
			allowed = s.objectVisibleToAccessKey(ak, rec, key)
		} else {
			allowed = true
		}
		if !allowed || s.policyDenies(rec, action, key, principal, &ak, sourceIP, secure) {
			return false
		}
		return true
	}
	if rec.Owner == principal {
		return !s.policyDenies(rec, action, key, principal, nil, sourceIP, secure)
	}
	return policy.EvaluateContext(rec.Policy, policy.EvalContext{
		Action: action, Resource: resource,
		Principals:      []string{principal, policy.UserARN(principal), policy.AccessKeyARN(principal)},
		SourceIP:        sourceIP,
		SecureTransport: secure,
	})
}

func (s *Service) allowListAllMyBuckets(principal string) bool {
	if principal == s.OwnerKey {
		return true
	}
	ak, err := s.Meta.GetAccessKey(principal)
	if err != nil {
		return false
	}
	role, userID, username, _ := s.accessKeyIdentity(ak)
	if auth.CanSeeAllBuckets(role) {
		return true
	}
	buckets, err := s.Meta.ListBuckets()
	if err != nil {
		return false
	}
	if accessKeyOwnsOrGranted(userID, username, buckets, s.grantBucketKeysForUser(userID)) {
		return true
	}
	for _, b := range buckets {
		if strings.TrimSpace(b.Policy) == "" {
			continue
		}
		for _, resource := range []string{"*", "arn:aws:s3:::*", policy.BucketARN(b.Name)} {
			if policy.EvaluateContext(b.Policy, policy.EvalContext{
				Action:     "s3:ListAllMyBuckets",
				Resource:   resource,
				Principals: []string{ak.AccessKey, policy.AccessKeyARN(ak.AccessKey)},
			}) {
				return true
			}
		}
	}
	return false
}

// accessKeyOwnsOrGranted is ownership or an explicit bucket grant. Tenant
// membership alone does not count: an imported user with no bucket of their
// own must not receive an empty 200.
func accessKeyOwnsOrGranted(userID, username string, buckets []metadata.BucketRecord, grants map[string]struct{}) bool {
	for _, b := range buckets {
		if userID != "" && b.OwnerID == userID {
			return true
		}
		if username != "" && b.Owner == username {
			return true
		}
		if _, ok := grants[b.EffectiveStorageKey()]; ok {
			return true
		}
	}
	return false
}

// policyVisibleToAccessKey reports a bucket a policy lets this key read or
// list. An empty policy does not count, and a policy that does not name the
// key does not count.
func policyVisibleToAccessKey(policyJSON, accessKey, bucket string) bool {
	if !policyBindsAccessKey(policyJSON, accessKey) {
		return false
	}
	principals := []string{accessKey, policy.AccessKeyARN(accessKey)}
	checks := []struct{ action, resource string }{
		{"s3:ListBucket", policy.BucketARN(bucket)},
		{"s3:ListBucket", "*"},
		{"s3:ListAllMyBuckets", policy.BucketARN(bucket)},
		{"s3:ListAllMyBuckets", "*"},
		{"s3:GetBucketLocation", policy.BucketARN(bucket)},
		{"s3:GetObject", policy.ObjectARN(bucket, "object")},
		{"s3:GetObject", "*"},
	}
	for _, c := range checks {
		if policy.EvaluateContext(policyJSON, policy.EvalContext{
			Action: c.action, Resource: c.resource, Principals: principals,
		}) {
			return true
		}
	}
	return false
}

func (s *Service) userTenantMemberships(userID string) []auth.TenantMembership {
	if userID == "" {
		return nil
	}
	recs, _ := s.Meta.ListUserTenants(userID)
	out := make([]auth.TenantMembership, 0, len(recs))
	for _, r := range recs {
		out = append(out, auth.TenantMembership{TenantID: r.TenantID, Role: r.Role})
	}
	return out
}

func tenantIDsFromMemberships(m []auth.TenantMembership) []string {
	out := make([]string, 0, len(m))
	for _, t := range m {
		if t.TenantID != "" {
			out = append(out, t.TenantID)
		}
	}
	return out
}

func (s *Service) bucketVisibleToAccessKey(ak metadata.AccessKeyRecord, rec metadata.BucketRecord) bool {
	role, userID, username, teamIDs := s.accessKeyIdentity(ak)
	return s.resolveBucketAccess(role, userID, username, teamIDs, rec, false)
}

func (s *Service) bucketWritableByAccessKey(ak metadata.AccessKeyRecord, rec metadata.BucketRecord) bool {
	role, userID, username, teamIDs := s.accessKeyIdentity(ak)
	return s.resolveBucketAccess(role, userID, username, teamIDs, rec, true)
}

func (s *Service) ListBucketsForAccessKey(ctx context.Context, accessKey string) ([]metadata.BucketRecord, error) {
	if accessKey == s.OwnerKey {
		return s.Meta.ListBuckets()
	}
	ak, err := s.Meta.GetAccessKey(accessKey)
	if err != nil {
		return nil, err
	}
	userID := ak.OwnerID
	username := ak.Owner
	role := metadata.RoleUser
	if userID != "" {
		if u, err := s.Meta.GetUser(userID); err == nil {
			role = u.Role
			if username == "" {
				username = u.Username
			}
		}
	} else if username != "" {
		if u, err := s.Meta.GetUserByUsername(username); err == nil {
			userID = u.ID
			role = u.Role
		}
	}
	filter := metadata.BucketListFilter{Unfiltered: auth.CanSeeAllBuckets(role)}
	if !filter.Unfiltered {
		tenants := s.userTenantMemberships(userID)
		filter.TeamIDs = s.userTeamIDs(userID)
		filter.TenantIDs = tenantIDsFromMemberships(tenants)
		filter.TenantAdminIDs = s.tenantAdminIDs(tenants)
		filter.GroupBucketKeys = s.groupBucketKeysForUser(userID)
		filter.TenantsWithGroups = s.tenantsWithGroupsForUser(tenants)
		filter.GrantBucketKeys = s.grantBucketKeysForUser(userID)
		filter.UserID = userID
		filter.Username = username
	}
	listed, err := s.Meta.ListBucketsFiltered(filter)
	if err != nil || filter.Unfiltered {
		return listed, err
	}
	seen := map[string]struct{}{}
	for _, b := range listed {
		seen[b.EffectiveStorageKey()] = struct{}{}
	}
	all, err := s.Meta.ListBuckets()
	if err != nil {
		return listed, nil
	}
	for _, b := range all {
		key := b.EffectiveStorageKey()
		if _, ok := seen[key]; ok {
			continue
		}
		if !policyVisibleToAccessKey(b.Policy, ak.AccessKey, b.Name) {
			continue
		}
		listed = append(listed, b)
		seen[key] = struct{}{}
	}
	return listed, nil
}

func (s *Service) bucketScopeForPrincipal(principal string) metadata.BucketScope {
	_, ownerID, _, tenantID := s.resolveBucketOwner(principal)
	if metadata.IsTenantScoped(tenantID) {
		return metadata.BucketScope{Kind: metadata.ScopeTenant, TenantID: tenantID}
	}
	if ownerID != "" {
		members, _ := s.Meta.ListUserTenants(ownerID)
		return metadata.BucketScopeForUser(tenantID, ownerID, members)
	}
	return metadata.BucketScope{Kind: metadata.ScopeOwner, OwnerID: ownerID}
}

// ResolveBucketKey maps a logical bucket name to storage key for the given principal.
func (s *Service) ResolveBucketKey(principal, logicalName string) (string, metadata.BucketRecord, error) {
	if principal == s.OwnerKey {
		if rec, err := s.Meta.GetBucketByKey(logicalName); err == nil {
			return rec.EffectiveStorageKey(), rec, nil
		}
		if buckets, err := s.Meta.ListBuckets(); err == nil {
			for _, b := range buckets {
				if b.Name == logicalName {
					return b.EffectiveStorageKey(), b, nil
				}
			}
		}
	}
	scope := s.bucketScopeForPrincipal(principal)
	rec, err := s.Meta.ResolveBucket(scope, logicalName)
	if err != nil {
		_, ownerID, _, _ := s.resolveBucketOwner(principal)
		if scope.Kind != metadata.ScopeOwner && ownerID != "" {
			ownerScope := metadata.BucketScope{Kind: metadata.ScopeOwner, OwnerID: ownerID}
			if ownerRec, ownerErr := s.Meta.ResolveBucket(ownerScope, logicalName); ownerErr == nil {
				rec = ownerRec
				err = nil
			}
		}
		if err != nil {
			rec, err = s.Meta.GetBucket(logicalName)
			if err != nil {
				return "", rec, err
			}
		}
	}
	return rec.EffectiveStorageKey(), rec, nil
}

// normalizeBucketKey accepts either a storage key or logical bucket name.
func (s *Service) normalizeBucketKey(bucket string) string {
	if rec, err := s.Meta.GetBucketByKey(bucket); err == nil {
		return rec.EffectiveStorageKey()
	}
	if all, err := s.Meta.ListBuckets(); err == nil {
		for _, b := range all {
			if b.Name == bucket {
				return b.EffectiveStorageKey()
			}
		}
	}
	return bucket
}

func (s *Service) resolveBucketOwner(principal string) (owner, ownerID, teamID, tenantID string) {
	owner = principal
	if u, err := s.Meta.GetUserByUsername(principal); err == nil {
		owner = u.Username
		ownerID = u.ID
		teamID = u.TeamID
		tenantID = u.TenantID
		return
	}
	ak, err := s.Meta.GetAccessKey(principal)
	if err != nil {
		return
	}
	ownerID = ak.OwnerID
	owner = ak.Owner
	if ownerID != "" {
		if u, uerr := s.Meta.GetUser(ownerID); uerr == nil {
			if owner == "" {
				owner = u.Username
			}
			teamID = u.TeamID
			tenantID = u.TenantID
		}
		return
	}
	if owner != "" {
		if u, uerr := s.Meta.GetUserByUsername(owner); uerr == nil {
			ownerID = u.ID
			teamID = u.TeamID
			tenantID = u.TenantID
		}
	}
	return
}

func (s *Service) CreateBucket(ctx context.Context, name, owner string) error {
	_, err := s.createBucket(ctx, name, owner, nil)
	return err
}

// CreateBucketNotifying creates the bucket and writes ev in the same metadata transaction.
func (s *Service) CreateBucketNotifying(ctx context.Context, name, owner string, ev *events.OutboxRecord) (int, error) {
	var evs []events.OutboxRecord
	if ev != nil {
		evs = []events.OutboxRecord{*ev}
	}
	return s.createBucket(ctx, name, owner, evs)
}

// callerOwnsBucket reports a logical name this caller already owns.
// A second CreateBucket must not insert another row: that row has no
// encryption, and name resolution then serves it in place of the original.
func (s *Service) callerOwnsBucket(principal, name string) bool {
	if principal == s.OwnerKey {
		if _, rec, err := s.ResolveBucketKey(principal, name); err == nil && rec.Name == name {
			return true
		}
		return false
	}
	ownerName, ownerID, _, _ := s.resolveBucketOwner(principal)
	scope := s.bucketScopeForPrincipal(principal)
	if rec, err := s.Meta.ResolveBucket(scope, name); err == nil && rec.Name == name {
		return true
	}
	if ownerID != "" && scope.Kind != metadata.ScopeOwner {
		ownerScope := metadata.BucketScope{Kind: metadata.ScopeOwner, OwnerID: ownerID}
		if rec, err := s.Meta.ResolveBucket(ownerScope, name); err == nil && rec.Name == name {
			return true
		}
	}
	buckets, err := s.Meta.ListBuckets()
	if err != nil {
		return false
	}
	for _, b := range buckets {
		if b.Name != name {
			continue
		}
		if ownerID != "" && b.OwnerID == ownerID {
			return true
		}
		if ownerName != "" && b.Owner == ownerName {
			return true
		}
	}
	return false
}

func (s *Service) createBucket(ctx context.Context, name, owner string, evs []events.OutboxRecord) (int, error) {
	if s.callerOwnsBucket(owner, name) {
		return 0, metadata.ErrBucketExists
	}
	ownerName, ownerID, teamID, tenantID := s.resolveBucketOwner(owner)
	scope := s.bucketScopeForPrincipal(owner)
	if scope.Kind == metadata.ScopeOwner && ownerID == "" {
		scope.OwnerID = ownerName
	}
	storageKey := metadata.MakeStorageKey(scope, name)
	backendErr := s.Backend.CreateBucket(storageKey)
	if backendErr != nil && backendErr != storage.ErrBucketExists {
		return 0, backendErr
	}
	rec := metadata.BucketRecord{
		StorageKey: storageKey,
		Name:       name,
		CreatedAt:  time.Now().UTC(),
		Owner:      ownerName,
		OwnerID:    ownerID,
		TeamID:     teamID,
	}
	if scope.Kind == metadata.ScopeTenant {
		rec.TenantID = scope.TenantID
	} else if tenantID != "" {
		rec.TenantID = tenantID
	}
	if rec.TenantID == "" {
		rec.TenantID = metadata.DefaultTenantID
	}
	for i := range evs {
		if evs[i].TenantID == "" {
			evs[i].TenantID = rec.TenantID
		}
		if evs[i].Bucket == "" {
			evs[i].Bucket = rec.Name
		}
	}
	dropped, err := s.commitBucket(rec, evs)
	if err != nil {
		if backendErr == nil {
			_ = s.Backend.DeleteBucket(storageKey)
		}
		return 0, err
	}
	return dropped, nil
}

func (s *Service) DeleteBucket(ctx context.Context, storageKey string) error {
	_, err := s.deleteBucket(ctx, storageKey, nil)
	return err
}

// DeleteBucketNotifying removes bucket metadata and writes evs in the same transaction,
// then deletes the backend directory.
func (s *Service) DeleteBucketNotifying(ctx context.Context, storageKey string, evs []events.OutboxRecord) (int, error) {
	return s.deleteBucket(ctx, storageKey, evs)
}

func (s *Service) deleteBucket(ctx context.Context, storageKey string, evs []events.OutboxRecord) (int, error) {
	storageKey = s.normalizeBucketKey(storageKey)
	dropped, err := s.commitDeleteBucket(storageKey, evs)
	if err != nil {
		return 0, err
	}
	if err := s.Backend.DeleteBucket(storageKey); err != nil {
		return dropped, err
	}
	return dropped, nil
}

func (s *Service) ListBuckets(ctx context.Context) ([]metadata.BucketRecord, error) {
	return s.Meta.ListBuckets()
}

func (s *Service) bucketVersioning(bucket string) bool {
	bucket = s.normalizeBucketKey(bucket)
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return false
	}
	return rec.Versioning
}

func (s *Service) bucketVersioningSuspended(bucket string) bool {
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return false
	}
	return rec.VersioningSuspended
}

func (s *Service) versioningActive(bucket string) bool {
	bucket = s.normalizeBucketKey(bucket)
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return false
	}
	// Object Lock requires versioning to stay enabled. A stored Suspended
	// flag does not turn it off.
	if rec.ObjectLock {
		return true
	}
	return rec.Versioning && !rec.VersioningSuspended
}

func (s *Service) PutObject(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string, userMeta map[string]string) (metadata.ObjectRecord, error) {
	rec, _, err := s.putObject(ctx, bucket, key, r, size, contentType, userMeta, nil)
	return rec, err
}

// PutObjectNotifying stores the object and, when build returns rows, writes them
// in the same metadata transaction as the object record.
func (s *Service) PutObjectNotifying(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string, userMeta map[string]string, build func(metadata.ObjectRecord) []events.OutboxRecord) (metadata.ObjectRecord, int, error) {
	return s.putObject(ctx, bucket, key, r, size, contentType, userMeta, build)
}

func (s *Service) lockPut(bucket, key string) func() {
	h := fnv.New32a()
	_, _ = h.Write([]byte(bucket))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(key))
	mu := &s.putStripes[h.Sum32()%uint32(len(s.putStripes))]
	mu.Lock()
	return mu.Unlock
}

func (s *Service) putObject(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string, userMeta map[string]string, build func(metadata.ObjectRecord) []events.OutboxRecord) (metadata.ObjectRecord, int, error) {
	bucket = s.normalizeBucketKey(bucket)
	// One node, one key: the last writer to enter this section wins, and its
	// bytes, etag, and metadata row agree. Unique temp names cover writers
	// outside this process.
	unlock := s.lockPut(bucket, key)
	defer unlock()
	bucketRec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	if err := s.checkQuota(bucketRec, bucket, key, size); err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	body, counter, encMeta, err := s.prepareObjectEncryption(ctx, bucketRec, r)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	r = body
	if counter != nil {
		size = -1
	}
	versionID := newVersionID()
	var etag string
	versionedPut := s.versioningActive(bucket)
	suspended := s.bucketVersioning(bucket) && s.bucketVersioningSuspended(bucket)
	if versionedPut {
		etag, err = s.Backend.PutObjectVersion(ctx, bucket, key, versionID, r, size, contentType)
	} else if suspended {
		existing, err := s.Meta.GetObject(bucket, key)
		if err == nil && existing.VersionID != "" && !existing.IsDeleteMarker {
			versionID = existing.VersionID
			etag, err = s.Backend.PutObjectVersion(ctx, bucket, key, versionID, r, size, contentType)
		} else {
			s.purgeObjectData(ctx, bucket, key)
			etag, err = s.Backend.PutObject(ctx, bucket, key, r, size, contentType)
			versionID = ""
		}
	} else {
		s.purgeObjectData(ctx, bucket, key)
		etag, err = s.Backend.PutObject(ctx, bucket, key, r, size, contentType)
		versionID = ""
	}
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	var info storage.ObjectInfo
	if versionedPut || (suspended && versionID != "") {
		info, err = s.Backend.StatObjectVersion(ctx, bucket, key, versionID)
	} else {
		info, err = s.Backend.StatObject(ctx, bucket, key)
	}
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	rec := metadata.ObjectRecord{
		Bucket:       bucket,
		Key:          key,
		Size:         info.Size,
		ETag:         etag,
		ContentType:  contentType,
		VersionID:    versionID,
		LastModified: time.Now().UTC(),
		Metadata:     userMeta,
		CreatedAt:    info.LastModified,
		Encryption:   encMeta,
	}
	if counter != nil {
		rec.Size = counter.n
		if rec.Encryption != nil {
			rec.Encryption.PlainSize = counter.n
		}
	}
	if bucketRec.StorageClass != "" {
		rec.StorageClass = bucketRec.StorageClass
	}
	if replicaPutFrom(ctx) {
		rec.ReplicationStatus = metadata.ReplicationStatusReplica
	}
	if bucketRec.ObjectLock && bucketRec.RetentionDays > 0 {
		until := info.LastModified.Add(time.Duration(bucketRec.RetentionDays) * 24 * time.Hour)
		rec.RetentionUntil = &until
	}
	if existing, err := s.Meta.GetObject(bucket, key); err == nil && !existing.IsDeleteMarker {
		if !existing.CreatedAt.IsZero() {
			rec.CreatedAt = existing.CreatedAt
		}
	}
	var evs []events.OutboxRecord
	if build != nil {
		evs = build(rec)
	}
	evs = s.appendObjectOutbox(ctx, bucketRec, rec, "put", evs)
	dropped, err := s.commitObjectRecord(rec, versionedPut || (suspended && versionID != ""), evs)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	s.noteDropped(dropped)
	if s.OnObjectEvent != nil {
		s.OnObjectEvent(metadata.ReplEventPut, bucket, key)
	}
	if s.ReplicateObject != nil {
		s.ReplicateObject(ctx, bucket, key, versionID)
	}
	return rec, dropped, nil
}

func (s *Service) appendObjectOutbox(ctx context.Context, bucketRec metadata.BucketRecord, obj metadata.ObjectRecord, kind string, evs []events.OutboxRecord) []events.OutboxRecord {
	if s.ObjectOutbox == nil {
		return evs
	}
	extra := s.ObjectOutbox(ctx, bucketRec, obj, kind)
	if len(extra) == 0 {
		return evs
	}
	return append(evs, extra...)
}

func (s *Service) noteDropped(n int) {
	if n > 0 && s.OnOutboxDropped != nil {
		s.OnOutboxDropped(n)
	}
}

func (s *Service) purgeObjectData(ctx context.Context, bucket, key string) {
	ids, _ := s.Meta.ListObjectVersionIDs(bucket, key)
	for _, id := range ids {
		_ = s.Backend.DeleteObjectVersion(ctx, bucket, key, id)
	}
	_ = s.Backend.DeleteAllObjectVersions(ctx, bucket, key)
}

func (s *Service) GetObject(ctx context.Context, bucket, key, versionID string) (io.ReadCloser, metadata.ObjectRecord, error) {
	bucket = s.normalizeBucketKey(bucket)
	if s.bucketKeyDestroyed(bucket) {
		rec, _ := s.Meta.GetObject(bucket, key)
		if versionID != "" {
			if v, verr := s.Meta.GetObjectVersion(bucket, key, versionID); verr == nil {
				rec = v
			}
		}
		return nil, rec, ErrKeyDestroyed
	}
	var rec metadata.ObjectRecord
	var err error
	if versionID != "" {
		rec, err = s.Meta.GetObjectVersion(bucket, key, versionID)
	} else {
		rec, err = s.Meta.GetObject(bucket, key)
	}
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) && versionID == "" {
			if rc, fedRec, fedErr := s.getObjectFromFederation(ctx, bucket, key); fedErr == nil {
				return rc, fedRec, nil
			}
		}
		return nil, metadata.ObjectRecord{}, err
	}
	vid := rec.VersionID
	rc, _, err := s.Backend.GetObjectVersion(ctx, bucket, key, vid)
	if errors.Is(err, storage.ErrNotFound) && s.FetchStoredObject != nil {
		// Metadata names the object. A missing file with no reachable peer
		// is 503, not NoSuchKey: the row is still there.
		if ferr := s.FetchStoredObject(ctx, bucket, key, vid); ferr == nil {
			rc, _, err = s.Backend.GetObjectVersion(ctx, bucket, key, vid)
		}
		if err != nil {
			return nil, rec, ErrObjectUnavailable
		}
	}
	if err != nil {
		return nil, metadata.ObjectRecord{}, err
	}
	// A file already on this disk is returned as stored. This path does not
	// compare the bytes with the metadata ETag. A corrupted local copy is
	// still served. Peer intake checks the ETag before it keeps a copy.
	return s.openDecrypted(rc, rec)
}

func (s *Service) getObjectFromFederation(ctx context.Context, storageBucket, key string) (io.ReadCloser, metadata.ObjectRecord, error) {
	if s.FederationPeers == nil {
		return nil, metadata.ObjectRecord{}, metadata.ErrNotFound
	}
	peers, err := s.FederationPeers()
	if err != nil || len(peers) == 0 {
		return nil, metadata.ObjectRecord{}, metadata.ErrNotFound
	}
	logicalBucket := storageBucket
	if rec, err := s.Meta.GetBucketByKey(storageBucket); err == nil {
		logicalBucket = rec.Name
	}
	for _, peer := range peers {
		if !peerCanRead(peer) {
			continue
		}
		data, ct, err := federation.ProxyGetObject(ctx, peer.Endpoint, logicalBucket, key)
		if err != nil {
			continue
		}
		rec := metadata.ObjectRecord{
			Bucket:       storageBucket,
			Key:          key,
			Size:         int64(len(data)),
			ContentType:  ct,
			LastModified: time.Now().UTC(),
		}
		return io.NopCloser(bytes.NewReader(data)), rec, nil
	}
	return nil, metadata.ObjectRecord{}, metadata.ErrNotFound
}

func peerCanRead(peer metadata.FederationCluster) bool {
	if len(peer.Capabilities) == 0 {
		return true
	}
	for _, c := range peer.Capabilities {
		if c == "read" || c == "list" {
			return true
		}
	}
	return false
}

func (s *Service) HeadObject(ctx context.Context, bucket, key, versionID string) (metadata.ObjectRecord, error) {
	bucket = s.normalizeBucketKey(bucket)
	if s.bucketKeyDestroyed(bucket) {
		return metadata.ObjectRecord{}, ErrKeyDestroyed
	}
	var rec metadata.ObjectRecord
	var err error
	if versionID != "" {
		rec, err = s.Meta.GetObjectVersion(bucket, key, versionID)
	} else {
		rec, err = s.Meta.GetObject(bucket, key)
	}
	if err != nil {
		return rec, err
	}
	return displayedSize(rec), nil
}

func (s *Service) GetObjectTags(ctx context.Context, bucket, key, versionID string) (map[string]string, error) {
	bucket = s.normalizeBucketKey(bucket)
	rec, err := s.HeadObject(ctx, bucket, key, versionID)
	if err != nil {
		return nil, err
	}
	if rec.Tags == nil {
		return map[string]string{}, nil
	}
	return rec.Tags, nil
}

func (s *Service) SetObjectTags(ctx context.Context, bucket, key, versionID string, tags map[string]string) error {
	bucket = s.normalizeBucketKey(bucket)
	return s.Meta.SetObjectTags(bucket, key, versionID, tags)
}

// ObjectDeleteInfo is what one DeleteObject did, for the multi-object response.
type ObjectDeleteInfo struct {
	// Missing is set when the key or version was not stored.
	Missing bool
	// DeleteMarker is set when a delete marker was created or removed.
	DeleteMarker bool
	// VersionID is a removed object version. Empty on an unversioned delete.
	VersionID string
	// DeleteMarkerVersionID is the marker that was created or removed.
	DeleteMarkerVersionID string
}

// DeleteOptions selects DeleteObject behavior that single-key DELETE and
// DeleteObjects share.
type DeleteOptions struct {
	// BypassGovernance skips an unexpired GOVERNANCE retention. COMPLIANCE and
	// legal hold are never skipped. The caller must already have authorized
	// s3:BypassGovernanceRetention.
	BypassGovernance bool
}

func (s *Service) checkDeleteAllowed(bucket, key, versionID string, bypassGovernance bool) error {
	rec, err := s.Meta.GetObjectVersion(bucket, key, versionID)
	if err != nil {
		return err
	}
	if rec.LegalHold {
		return metadata.ErrLegalHold
	}
	mode := strings.ToUpper(strings.TrimSpace(rec.RetentionMode))
	locked := rec.RetentionUntil != nil && time.Now().UTC().Before(rec.RetentionUntil.UTC())
	if bucketRec, berr := s.Meta.GetBucketByKey(bucket); berr == nil && bucketRec.ObjectLock && bucketRec.RetentionDays > 0 {
		base := rec.CreatedAt
		if base.IsZero() {
			base = rec.LastModified
		}
		until := base.Add(time.Duration(bucketRec.RetentionDays) * 24 * time.Hour)
		if time.Now().UTC().Before(until) {
			locked = true
			if mode == "" {
				mode = strings.ToUpper(strings.TrimSpace(bucketRec.RetentionMode))
			}
		}
	}
	if !locked {
		return nil
	}
	if mode == "" {
		mode = metadata.RetentionGovernance
	}
	if bypassGovernance && mode != metadata.RetentionCompliance {
		return nil
	}
	return metadata.ErrRetentionLocked
}

func (s *Service) DeleteObject(ctx context.Context, bucket, key, versionID string) error {
	_, err := s.DeleteObjectResult(ctx, bucket, key, versionID, DeleteOptions{})
	return err
}

// DeleteObjectResult deletes one key and reports marker or version ids.
func (s *Service) DeleteObjectResult(ctx context.Context, bucket, key, versionID string, opt DeleteOptions) (ObjectDeleteInfo, error) {
	_, info, err := s.deleteObject(ctx, bucket, key, versionID, nil, opt.BypassGovernance)
	return info, err
}

// DeleteObjectNotifying deletes object metadata and writes evs in that same transaction.
func (s *Service) DeleteObjectNotifying(ctx context.Context, bucket, key, versionID string, evs []events.OutboxRecord) (int, error) {
	n, _, err := s.deleteObject(ctx, bucket, key, versionID, evs, false)
	return n, err
}

func (s *Service) deleteObject(ctx context.Context, bucket, key, versionID string, evs []events.OutboxRecord, bypassGovernance bool) (int, ObjectDeleteInfo, error) {
	bucket = s.normalizeBucketKey(bucket)
	versioning := s.versioningActive(bucket)
	allowedErr := s.checkDeleteAllowed(bucket, key, versionID, bypassGovernance)
	if allowedErr != nil && !(errors.Is(allowedErr, metadata.ErrNotFound) && versioning && versionID == "") {
		return 0, ObjectDeleteInfo{Missing: errors.Is(allowedErr, metadata.ErrNotFound)}, allowedErr
	}
	var bucketRec metadata.BucketRecord
	if rec, err := s.Meta.GetBucketByKey(bucket); err == nil {
		bucketRec = rec
	}
	if versioning && versionID == "" {
		markerID := newVersionID()
		rec := metadata.ObjectRecord{
			Bucket:         bucket,
			Key:            key,
			Size:           0,
			VersionID:      markerID,
			IsDeleteMarker: true,
			LastModified:   time.Now().UTC(),
			Metadata:       userMetadataFrom(ctx),
		}
		if replicaPutFrom(ctx) {
			rec.ReplicationStatus = metadata.ReplicationStatusReplica
		}
		evs = s.appendObjectOutbox(ctx, bucketRec, rec, "delete", evs)
		dropped, err := s.commitObjectRecord(rec, true, evs)
		if err != nil {
			return 0, ObjectDeleteInfo{}, err
		}
		s.noteDropped(dropped)
		if s.OnObjectEvent != nil {
			s.OnObjectEvent(metadata.ReplEventDelete, bucket, key)
		}
		return dropped, ObjectDeleteInfo{
			DeleteMarker:          true,
			VersionID:             markerID,
			DeleteMarkerVersionID: markerID,
		}, nil
	}
	rec, err := s.Meta.GetObjectVersion(bucket, key, versionID)
	if err != nil {
		return 0, ObjectDeleteInfo{Missing: errors.Is(err, metadata.ErrNotFound)}, err
	}
	vid := rec.VersionID
	evs = s.appendObjectOutbox(ctx, bucketRec, rec, "delete", evs)
	dropped, err := s.commitDeleteVersion(bucket, key, versionID, versioning, evs)
	if err != nil {
		return 0, ObjectDeleteInfo{}, err
	}
	s.noteDropped(dropped)
	if !rec.IsDeleteMarker {
		if err := s.Backend.DeleteObjectVersion(ctx, bucket, key, vid); err != nil && err != storage.ErrNotFound {
			return dropped, ObjectDeleteInfo{}, err
		}
		if !versioning {
			_ = s.Backend.DeleteAllObjectVersions(ctx, bucket, key)
		}
	}
	if s.OnObjectEvent != nil {
		s.OnObjectEvent(metadata.ReplEventDelete, bucket, key)
	}
	info := ObjectDeleteInfo{}
	if versionID != "" {
		info.VersionID = vid
	}
	if rec.IsDeleteMarker {
		info.DeleteMarker = true
		info.DeleteMarkerVersionID = vid
	}
	return dropped, info, nil
}

func (s *Service) ListObjectVersions(ctx context.Context, bucket, prefix string, maxKeys int) ([]metadata.ObjectRecord, error) {
	bucket = s.normalizeBucketKey(bucket)
	if _, err := s.Meta.GetBucketByKey(bucket); err != nil {
		return nil, err
	}
	return s.Meta.ListObjectVersions(bucket, prefix, maxKeys)
}

func (s *Service) ListObjects(ctx context.Context, bucket, prefix string, maxKeys int) ([]metadata.ObjectRecord, error) {
	bucket = s.normalizeBucketKey(bucket)
	logicalBucket := bucket
	if rec, err := s.Meta.GetBucketByKey(bucket); err == nil {
		logicalBucket = rec.Name
	} else if _, err := s.Meta.GetBucket(bucket); err != nil {
		return nil, err
	}
	objs, err := s.Meta.ListObjects(bucket, prefix, maxKeys)
	if err != nil {
		return nil, err
	}
	return s.mergeFederationList(ctx, logicalBucket, prefix, maxKeys, objs)
}

func (s *Service) mergeFederationList(ctx context.Context, logicalBucket, prefix string, maxKeys int, local []metadata.ObjectRecord) ([]metadata.ObjectRecord, error) {
	if s.FederationPeers == nil {
		return local, nil
	}
	peers, err := s.FederationPeers()
	if err != nil || len(peers) == 0 {
		return local, nil
	}
	var federated []federation.FederatedObject
	for _, peer := range peers {
		if !peerCanRead(peer) {
			continue
		}
		items, err := federation.ProxyListObjects(ctx, peer, logicalBucket, prefix, maxKeys)
		if err != nil {
			continue
		}
		federated = append(federated, items...)
	}
	merged := federation.MergeFederatedObjects(local, federated)
	if maxKeys > 0 && len(merged) > maxKeys {
		merged = merged[:maxKeys]
	}
	return merged, nil
}

func (s *Service) CopyObject(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) (metadata.ObjectRecord, error) {
	srcBucket = s.normalizeBucketKey(srcBucket)
	dstBucket = s.normalizeBucketKey(dstBucket)
	rc, src, err := s.GetObject(ctx, srcBucket, srcKey, "")
	if err != nil {
		return metadata.ObjectRecord{}, err
	}
	defer rc.Close()
	rec, err := s.PutObject(ctx, dstBucket, dstKey, rc, src.Size, src.ContentType, src.Metadata)
	if err != nil {
		return metadata.ObjectRecord{}, err
	}
	if len(src.Tags) > 0 {
		_ = s.Meta.SetObjectTags(dstBucket, dstKey, rec.VersionID, src.Tags)
		rec.Tags = src.Tags
	}
	if src.StorageClass != "" && rec.StorageClass == "" {
		rec.StorageClass = src.StorageClass
	}
	return rec, nil
}

func (s *Service) CreateMultipartUpload(ctx context.Context, bucket, key string) (string, error) {
	bucket = s.normalizeBucketKey(bucket)
	bucketRec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return "", err
	}
	_, _, encMeta, err := s.prepareObjectEncryption(ctx, bucketRec, bytes.NewReader(nil))
	if err != nil {
		return "", err
	}
	uploadID := newUploadID()
	if err := s.Backend.CreateMultipartUpload(ctx, bucket, key, uploadID); err != nil {
		return "", err
	}
	rec := metadata.MultipartRecord{
		UploadID:    uploadID,
		Bucket:      bucket,
		Key:         key,
		Initiated:   time.Now().UTC(),
		ContentType: contentTypeFrom(ctx),
		Metadata:    userMetadataFrom(ctx),
		Encryption:  encMeta,
	}
	if err := s.Meta.PutMultipart(rec); err != nil {
		return "", err
	}
	return uploadID, nil
}

func (s *Service) UploadPart(ctx context.Context, bucket, key, uploadID string, partNumber int, r io.Reader, size int64) (string, error) {
	bucket = s.normalizeBucketKey(bucket)
	mp, err := s.Meta.GetMultipart(uploadID)
	if err != nil {
		return "", err
	}
	if mp.Bucket != bucket || mp.Key != key {
		return "", metadata.ErrNotFound
	}
	if mp.Encryption != nil && mp.Encryption.Sealed() && mp.Encryption.FormatVersion == 1 {
		dek, err := s.unwrapDEK(mp.Encryption)
		if err != nil {
			return "", err
		}
		enc, err := kms.EncryptReader(dek, r, kms.DefaultChunk)
		if err != nil {
			return "", err
		}
		r = enc
		size = -1
	}
	return s.Backend.UploadPart(ctx, bucket, key, uploadID, partNumber, r, size)
}

func (s *Service) CompleteMultipartUpload(ctx context.Context, bucket, key, uploadID string, parts []storage.PartInfo) (metadata.ObjectRecord, error) {
	rec, _, err := s.completeMultipart(ctx, bucket, key, uploadID, parts, nil)
	return rec, err
}

// CompleteMultipartNotifying completes the upload and writes the events build returns
// in the same transaction as the object metadata row. DeleteMultipart stays a following write.
func (s *Service) CompleteMultipartNotifying(ctx context.Context, bucket, key, uploadID string, parts []storage.PartInfo, build func(metadata.ObjectRecord) []events.OutboxRecord) (metadata.ObjectRecord, int, error) {
	return s.completeMultipart(ctx, bucket, key, uploadID, parts, build)
}

func (s *Service) completeMultipart(ctx context.Context, bucket, key, uploadID string, parts []storage.PartInfo, build func(metadata.ObjectRecord) []events.OutboxRecord) (metadata.ObjectRecord, int, error) {
	bucket = s.normalizeBucketKey(bucket)
	mp, err := s.Meta.GetMultipart(uploadID)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	if mp.Bucket != bucket || mp.Key != key {
		return metadata.ObjectRecord{}, 0, metadata.ErrNotFound
	}
	if mp.Encryption != nil && mp.Encryption.Sealed() && mp.Encryption.FormatVersion == 1 {
		return s.completeEncryptedMultipart(ctx, bucket, key, uploadID, mp, parts, build)
	}
	etag, err := s.Backend.CompleteMultipartUpload(ctx, bucket, key, uploadID, parts)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	info, err := s.Backend.StatObject(ctx, bucket, key)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	bucketRec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	if err := s.checkQuota(bucketRec, bucket, key, info.Size); err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	versionID := newVersionID()
	rec := metadata.ObjectRecord{
		Bucket:       bucket,
		Key:          key,
		Size:         info.Size,
		ETag:         etag,
		ContentType:  mp.ContentType,
		VersionID:    versionID,
		LastModified: time.Now().UTC(),
		Metadata:     mp.Metadata,
	}
	versioned := bucketRec.ObjectLock || (bucketRec.Versioning && !bucketRec.VersioningSuspended)
	if versioned {
		// The completed object is a file at the key path. A version lives at
		// key/versions/<id>, so the file has to move aside before that directory exists.
		rc, _, err := s.Backend.GetObject(ctx, bucket, key)
		if err != nil {
			return metadata.ObjectRecord{}, 0, err
		}
		tmp, err := os.CreateTemp("", "datasafe-mpu-*")
		if err != nil {
			rc.Close()
			return metadata.ObjectRecord{}, 0, err
		}
		_, copyErr := io.Copy(tmp, rc)
		rc.Close()
		if copyErr != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return metadata.ObjectRecord{}, 0, copyErr
		}
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return metadata.ObjectRecord{}, 0, err
		}
		if err := s.Backend.DeleteObject(ctx, bucket, key); err != nil && err != storage.ErrNotFound {
			tmp.Close()
			os.Remove(tmp.Name())
			return metadata.ObjectRecord{}, 0, err
		}
		_, err = s.Backend.PutObjectVersion(ctx, bucket, key, versionID, tmp, info.Size, "")
		tmp.Close()
		os.Remove(tmp.Name())
		if err != nil {
			return metadata.ObjectRecord{}, 0, err
		}
		info, _ = s.Backend.StatObjectVersion(ctx, bucket, key, versionID)
		rec.LastModified = time.Now().UTC()
	} else {
		rec.VersionID = ""
	}
	var evs []events.OutboxRecord
	if build != nil {
		evs = build(rec)
	}
	evs = s.appendObjectOutbox(ctx, bucketRec, rec, "multipart", evs)
	dropped, err := s.commitObjectRecord(rec, versioned, evs)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	s.noteDropped(dropped)
	_ = s.Meta.DeleteMultipart(uploadID)
	return rec, dropped, nil
}

func (s *Service) AbortMultipartUpload(ctx context.Context, bucket, key, uploadID string) error {
	bucket = s.normalizeBucketKey(bucket)
	mp, err := s.Meta.GetMultipart(uploadID)
	if err != nil {
		return err
	}
	if mp.Bucket != bucket || mp.Key != key {
		return metadata.ErrNotFound
	}
	if err := s.Backend.AbortMultipartUpload(ctx, bucket, key, uploadID); err != nil {
		return err
	}
	return s.Meta.DeleteMultipart(uploadID)
}

// PruneScheduledDeletesOnce deletes objects whose scheduled deletion time has passed.
func (s *Service) PruneScheduledDeletesOnce(ctx context.Context) []metadata.ObjectRecord {
	buckets, err := s.Meta.ListBuckets()
	if err != nil {
		return nil
	}
	now := time.Now().UTC()
	var deleted []metadata.ObjectRecord
	for _, b := range buckets {
		objs, err := s.Meta.ListObjects(b.Name, "", 0)
		if err != nil {
			continue
		}
		for _, obj := range objs {
			if obj.ScheduledDeleteAt == nil || obj.ScheduledDeleteAt.After(now) {
				continue
			}
			if err := s.DeleteObject(ctx, b.Name, obj.Key, ""); err != nil {
				continue
			}
			deleted = append(deleted, obj)
		}
	}
	return deleted
}

func (s *Service) PruneExpiredOnce(ctx context.Context) {
	s.pruneExpired(ctx)
}

func (s *Service) RunLifecycle(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.pruneExpired(ctx)
		}
	}
}

func (s *Service) pruneExpired(ctx context.Context) {
	buckets, err := s.Meta.ListBuckets()
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, b := range buckets {
		for _, rule := range b.LifecycleRules {
			if !rule.Enabled {
				continue
			}
			action := rule.Action
			if action == "" {
				action = metadata.LifecycleExpire
			}
			switch action {
			case metadata.LifecycleAbortMultipart:
				if rule.ExpirationDays <= 0 {
					continue
				}
				cutoff := now.Add(-time.Duration(rule.ExpirationDays) * 24 * time.Hour)
				mps, err := s.Meta.ListMultipart(b.EffectiveStorageKey())
				if err != nil {
					continue
				}
				for _, mp := range mps {
					if mp.Initiated.Before(cutoff) {
						_ = s.AbortMultipartUpload(ctx, mp.Bucket, mp.Key, mp.UploadID)
					}
				}
			case metadata.LifecycleExpireNoncurrent:
				if rule.ExpirationDays <= 0 {
					continue
				}
				cutoff := now.Add(-time.Duration(rule.ExpirationDays) * 24 * time.Hour)
				versions, err := s.Meta.ListObjectVersions(b.Name, rule.Prefix, 0)
				if err != nil {
					continue
				}
				latestByKey := map[string]string{}
				for _, v := range versions {
					latest, err := s.Meta.GetObject(b.Name, v.Key)
					if err == nil && latest.VersionID == v.VersionID {
						latestByKey[v.Key] = v.VersionID
					}
				}
				for _, v := range versions {
					if v.VersionID == "" || v.VersionID == latestByKey[v.Key] {
						continue
					}
					if v.LastModified.Before(cutoff) {
						_ = s.DeleteObject(ctx, b.Name, v.Key, v.VersionID)
					}
				}
			default:
				if rule.ExpirationDays <= 0 {
					continue
				}
				objs, err := s.Meta.ListObjects(b.Name, rule.Prefix, 0)
				if err != nil {
					continue
				}
				cutoff := now.Add(-time.Duration(rule.ExpirationDays) * 24 * time.Hour)
				for _, obj := range objs {
					if obj.LastModified.Before(cutoff) {
						_ = s.DeleteObject(ctx, b.Name, obj.Key, "")
					}
				}
			}
		}
	}
}

// errObjectLockVersioning is PutBucketVersioning on a bucket that has Object Lock.
// AWS keeps that versioning state at Enabled.
var errObjectLockVersioning = errors.New("object lock configuration is present, so versioning cannot be suspended")

func (s *Service) GetBucketVersioning(bucket string) (string, error) {
	bucket = s.normalizeBucketKey(bucket)
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return "", err
	}
	if rec.ObjectLock || (rec.Versioning && !rec.VersioningSuspended) {
		return "Enabled", nil
	}
	if rec.Versioning {
		return "Suspended", nil
	}
	return "Suspended", nil
}

func (s *Service) SetBucketVersioning(bucket string, status string) error {
	bucket = s.normalizeBucketKey(bucket)
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return err
	}
	if rec.ObjectLock && !strings.EqualFold(status, "enabled") {
		return errObjectLockVersioning
	}
	switch strings.ToLower(status) {
	case "enabled":
		rec.Versioning = true
		rec.VersioningSuspended = false
	case "suspended":
		rec.Versioning = true
		rec.VersioningSuspended = true
	default:
		rec.Versioning = false
		rec.VersioningSuspended = false
	}
	return s.Meta.UpdateBucket(rec)
}

// ListMultipartUploads returns in-progress uploads for a bucket storage key.
// Rows stored under the logical name are included, so a scoped bucket
// (storage key o__… / t__…) still lists an upload that was written either way.
func (s *Service) ListMultipartUploads(bucket string) ([]metadata.MultipartRecord, error) {
	bucket = s.normalizeBucketKey(bucket)
	rows, err := s.Meta.ListMultipart(bucket)
	if err != nil {
		return nil, err
	}
	if rec, gerr := s.Meta.GetBucketByKey(bucket); gerr == nil && rec.Name != "" && rec.Name != bucket {
		more, merr := s.Meta.ListMultipart(rec.Name)
		if merr != nil {
			return nil, merr
		}
		rows = append(rows, more...)
	}
	seen := make(map[string]struct{}, len(rows))
	out := make([]metadata.MultipartRecord, 0, len(rows))
	for _, rec := range rows {
		if rec.UploadID == "" {
			continue
		}
		if _, ok := seen[rec.UploadID]; ok {
			continue
		}
		seen[rec.UploadID] = struct{}{}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Key == out[j].Key {
			return out[i].UploadID < out[j].UploadID
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

func (s *Service) GetBucketLifecycle(bucket string) ([]metadata.LifecycleRule, error) {
	bucket = s.normalizeBucketKey(bucket)
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return nil, err
	}
	return rec.LifecycleRules, nil
}

func (s *Service) SetBucketLifecycle(bucket string, rules []metadata.LifecycleRule) error {
	bucket = s.normalizeBucketKey(bucket)
	return s.Meta.SetBucketLifecycle(bucket, rules)
}

var errReplicationVersioning = errors.New("versioning must be enabled on the bucket to configure replication")

func (s *Service) GetBucketReplication(bucket string) (metadata.BucketReplicationConfig, error) {
	bucket = s.normalizeBucketKey(bucket)
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return metadata.BucketReplicationConfig{}, err
	}
	cfg, err := s.Meta.GetBucketReplication(rec.Name)
	if err != nil {
		cfg, err = s.Meta.GetBucketReplication(bucket)
	}
	return cfg, err
}

func (s *Service) PutBucketReplication(bucket string, cfg metadata.BucketReplicationConfig) error {
	bucket = s.normalizeBucketKey(bucket)
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return err
	}
	if !rec.Versioning || rec.VersioningSuspended {
		return errReplicationVersioning
	}
	cfg.Bucket = rec.Name
	if cfg.Bucket == "" {
		cfg.Bucket = bucket
	}
	if s.OnReplicationConfigChanged != nil {
		return s.OnReplicationConfigChanged(bucket, cfg, false)
	}
	return s.Meta.PutBucketReplication(cfg)
}

func (s *Service) DeleteBucketReplication(bucket string) error {
	bucket = s.normalizeBucketKey(bucket)
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return err
	}
	name := rec.Name
	if name == "" {
		name = bucket
	}
	if s.OnReplicationConfigChanged != nil {
		_ = s.OnReplicationConfigChanged(bucket, metadata.BucketReplicationConfig{Bucket: name}, true)
	}
	err = s.Meta.DeleteBucketReplication(name)
	if err == metadata.ErrNotFound {
		err = s.Meta.DeleteBucketReplication(bucket)
	}
	return err
}

type replicaPutKey struct{}

// WithReplicaPut marks a PutObject as a replica write (status REPLICA).
func WithReplicaPut(ctx context.Context) context.Context {
	return context.WithValue(ctx, replicaPutKey{}, true)
}

func replicaPutFrom(ctx context.Context) bool {
	v, _ := ctx.Value(replicaPutKey{}).(bool)
	return v
}

func (s *Service) EnsureTrashBucket(ctx context.Context) error {
	if _, err := s.Meta.GetBucket(metadata.TrashBucketName); err == nil {
		return nil
	}
	return s.CreateBucket(ctx, metadata.TrashBucketName, "system")
}

func (s *Service) MoveToTrash(ctx context.Context, bucket, key, versionID, deletedBy string) (metadata.TrashRecord, error) {
	tr, _, err := s.moveToTrash(ctx, bucket, key, versionID, deletedBy, nil)
	return tr, err
}

// MoveToTrashNotifying moves the object to trash. build, when set, runs after the
// trash row exists and its events are committed with the original object delete.
// The trash copy and trash row are earlier transactions.
func (s *Service) MoveToTrashNotifying(ctx context.Context, bucket, key, versionID, deletedBy string, build func(metadata.TrashRecord) []events.OutboxRecord) (metadata.TrashRecord, int, error) {
	return s.moveToTrash(ctx, bucket, key, versionID, deletedBy, build)
}

func (s *Service) moveToTrash(ctx context.Context, bucket, key, versionID, deletedBy string, build func(metadata.TrashRecord) []events.OutboxRecord) (metadata.TrashRecord, int, error) {
	bucket = s.normalizeBucketKey(bucket)
	if err := s.EnsureTrashBucket(ctx); err != nil {
		return metadata.TrashRecord{}, 0, err
	}
	src, err := s.Meta.GetObjectVersion(bucket, key, versionID)
	if err != nil {
		return metadata.TrashRecord{}, 0, err
	}
	if src.IsDeleteMarker {
		return metadata.TrashRecord{}, 0, metadata.ErrNotFound
	}
	srcVID := src.VersionID
	rc, _, err := s.Backend.GetObjectVersion(ctx, bucket, key, srcVID)
	if err != nil {
		return metadata.TrashRecord{}, 0, err
	}
	body, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return metadata.TrashRecord{}, 0, err
	}
	trashKey := bucket + "/" + key + "/" + fmt.Sprintf("%d", time.Now().UTC().UnixNano())
	if srcVID != "" {
		trashKey += "/" + srcVID
	}
	_, err = s.PutObject(ctx, metadata.TrashBucketName, trashKey, bytes.NewReader(body), src.Size, src.ContentType, src.Metadata)
	if err != nil {
		return metadata.TrashRecord{}, 0, err
	}
	tr := metadata.TrashRecord{
		ID:             newVersionID(),
		OriginalBucket: bucket,
		OriginalKey:    key,
		TrashKey:       trashKey,
		Size:           src.Size,
		VersionID:      srcVID,
		DeletedBy:      deletedBy,
		DeletedAt:      time.Now().UTC(),
	}
	if err := s.Meta.PutTrash(tr); err != nil {
		return metadata.TrashRecord{}, 0, err
	}
	var evs []events.OutboxRecord
	if build != nil {
		evs = build(tr)
	}
	dropped, _, err := s.deleteObject(ctx, bucket, key, versionID, evs, false)
	if err != nil {
		return metadata.TrashRecord{}, 0, err
	}
	return tr, dropped, nil
}

func (s *Service) RestoreFromTrash(ctx context.Context, trashID string) (metadata.ObjectRecord, error) {
	rec, _, err := s.restoreFromTrash(ctx, trashID, nil)
	return rec, err
}

// RestoreFromTrashNotifying restores the object and writes the events build returns
// in the same transaction as the restored object metadata.
func (s *Service) RestoreFromTrashNotifying(ctx context.Context, trashID string, build func(metadata.ObjectRecord) []events.OutboxRecord) (metadata.ObjectRecord, int, error) {
	return s.restoreFromTrash(ctx, trashID, build)
}

func (s *Service) restoreFromTrash(ctx context.Context, trashID string, build func(metadata.ObjectRecord) []events.OutboxRecord) (metadata.ObjectRecord, int, error) {
	tr, err := s.Meta.GetTrash(trashID)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	trashBucket := s.normalizeBucketKey(metadata.TrashBucketName)
	rc, _, err := s.Backend.GetObject(ctx, trashBucket, tr.TrashKey)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	defer rc.Close()
	rec, dropped, err := s.putObject(ctx, tr.OriginalBucket, tr.OriginalKey, rc, tr.Size, "", nil, build)
	if err != nil {
		return metadata.ObjectRecord{}, 0, err
	}
	_ = s.Backend.DeleteObject(ctx, trashBucket, tr.TrashKey)
	_ = s.Meta.DeleteTrash(trashID)
	return rec, dropped, nil
}

func (s *Service) PurgeTrashItem(ctx context.Context, trashID string) error {
	tr, err := s.Meta.GetTrash(trashID)
	if err != nil {
		return err
	}
	_ = s.Backend.DeleteObject(ctx, s.normalizeBucketKey(metadata.TrashBucketName), tr.TrashKey)
	return s.Meta.DeleteTrash(trashID)
}

func (s *Service) PruneTrashOnce(ctx context.Context, retentionDays int) []metadata.TrashRecord {
	if retentionDays <= 0 {
		return nil
	}
	items, err := s.Meta.ListTrash("")
	if err != nil {
		return nil
	}
	cutoff := time.Now().UTC().Add(-time.Duration(retentionDays) * 24 * time.Hour)
	var purged []metadata.TrashRecord
	for _, tr := range items {
		if tr.DeletedAt.After(cutoff) {
			continue
		}
		if err := s.PurgeTrashItem(ctx, tr.ID); err != nil {
			continue
		}
		purged = append(purged, tr)
	}
	return purged
}

func (s *Service) RestoreObjectVersion(ctx context.Context, bucket, key, versionID string) (metadata.ObjectRecord, error) {
	bucket = s.normalizeBucketKey(bucket)
	rc, rec, err := s.GetObject(ctx, bucket, key, versionID)
	if err != nil {
		return metadata.ObjectRecord{}, err
	}
	defer rc.Close()
	return s.PutObject(ctx, bucket, key, rc, rec.Size, rec.ContentType, rec.Metadata)
}

func (s *Service) checkQuota(bucketRec metadata.BucketRecord, bucket, key string, newSize int64) error {
	var existingSize int64
	isNewKey := true
	if existing, err := s.Meta.GetObject(bucket, key); err == nil && !existing.IsDeleteMarker {
		isNewKey = false
		existingSize = existing.Size
	}
	netSize := newSize - existingSize
	if netSize < 0 {
		netSize = 0
	}

	if bucketRec.MaxObjects > 0 && isNewKey {
		count, err := s.Meta.BucketObjectCount(bucketRec.EffectiveStorageKey())
		if err != nil {
			return err
		}
		if int64(count) >= bucketRec.MaxObjects {
			return metadata.ErrQuotaExceeded
		}
	}
	if bucketRec.MaxSizeBytes > 0 {
		total, err := s.Meta.BucketTotalSize(bucketRec.EffectiveStorageKey())
		if err != nil {
			return err
		}
		if total+netSize > bucketRec.MaxSizeBytes {
			return metadata.ErrQuotaExceeded
		}
	}
	owner := bucketRec.Owner
	if owner == "" {
		return nil
	}
	user, err := s.Meta.GetUserByUsername(owner)
	if err != nil {
		return nil
	}
	if user.MaxObjects > 0 && isNewKey {
		objCount, _, err := s.Meta.OwnerUsage(owner)
		if err != nil {
			return err
		}
		if int64(objCount) >= user.MaxObjects {
			return metadata.ErrQuotaExceeded
		}
	}
	if user.MaxSizeBytes > 0 {
		_, usedBytes, err := s.Meta.OwnerUsage(owner)
		if err != nil {
			return err
		}
		if usedBytes+netSize > user.MaxSizeBytes {
			return metadata.ErrQuotaExceeded
		}
	}
	return nil
}

func newVersionID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newUploadID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func ParseRange(header string, size int64) (start, end int64, ok bool) {
	if header == "" {
		return 0, size - 1, true
	}
	if !strings.HasPrefix(header, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(header, "bytes=")
	if strings.HasPrefix(spec, "-") {
		n, err := strconv.ParseInt(strings.TrimPrefix(spec, "-"), 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true
	}
	parts := strings.SplitN(spec, "-", 2)
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 {
		return 0, 0, false
	}
	if parts[1] == "" {
		return start, size - 1, true
	}
	end, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err2 != nil || end < start {
		return 0, 0, false
	}
	if end >= size {
		end = size - 1
	}
	return start, end, true
}

func ContentRange(start, end, total int64) string {
	return fmt.Sprintf("bytes %d-%d/%d", start, end, total)
}
