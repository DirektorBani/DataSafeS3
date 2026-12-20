package metadata

import (
	"context"
	"time"
)

// MetadataStore is the backend-agnostic metadata persistence contract.
// Implemented by BoltDB (*Store) and PostgreSQL (postgres.Store).
type MetadataStore interface {
	Close() error

	// Buckets
	PutBucket(rec BucketRecord) error
	GetBucket(name string) (BucketRecord, error)
	GetBucketByKey(storageKey string) (BucketRecord, error)
	ResolveBucket(scope BucketScope, name string) (BucketRecord, error)
	DeleteBucket(storageKey string) error
	ListBuckets() ([]BucketRecord, error)
	ListBucketsFiltered(filter BucketListFilter) ([]BucketRecord, error)
	UpdateBucket(rec BucketRecord) error
	SetBucketPolicy(bucket, policy string) error
	SetBucketLifecycle(bucket string, rules []LifecycleRule) error
	SetBucketInventory(bucket string, configs []InventoryConfig) error
	SetBucketTags(bucket string, tags map[string]string) error
	ListBucketsByTenant(tenantID string) ([]BucketRecord, error)

	// Bucket access grants (tenant admin)
	PutBucketAccessGrant(grant BucketAccessGrant) error
	ListBucketAccessGrants(bucketKey string) ([]BucketAccessGrant, error)
	DeleteBucketAccessGrant(bucketKey, userID string) error
	ReplaceBucketAccessGrants(bucketKey string, grants []BucketAccessGrant) error
	CountBucketAccessGrants(bucketKey string) (int, error)

	PutBucketPrefixAccessGrant(grant BucketPrefixAccessGrant) error
	ListBucketPrefixAccessGrants(bucketKey string) ([]BucketPrefixAccessGrant, error)
	ListUserPrefixAccessGrants(userID string) ([]BucketPrefixAccessGrant, error)
	DeleteBucketPrefixAccessGrant(bucketKey, userID, prefix string) error
	DeleteBucketPrefixAccessGrantsForUser(bucketKey, userID string) error
	ReplaceBucketPrefixAccessGrants(bucketKey string, grants []BucketPrefixAccessGrant) error
	CountBucketPrefixAccessGrants(bucketKey string) (int, error)

	PutUserNotification(rec UserNotificationRecord) error
	ListUserNotifications(userID string, limit int) ([]UserNotificationRecord, error)
	MarkUserNotificationRead(userID, id string) error
	MarkAllUserNotificationsRead(userID string) error
	CountUnreadNotifications(userID string) (int, error)
	TouchRecentItem(userID, bucket, prefix string) error
	ListRecentItems(userID string, limit int) ([]RecentItemRecord, error)

	// Objects
	PutObject(rec ObjectRecord) error
	PutObjectVersioned(rec ObjectRecord) error
	GetObject(bucket, key string) (ObjectRecord, error)
	GetObjectVersion(bucket, key, versionID string) (ObjectRecord, error)
	DeleteObject(bucket, key string) error
	DeleteObjectVersion(bucket, key, versionID string, versioningEnabled bool) error
	ListObjects(bucket, prefix string, maxKeys int) ([]ObjectRecord, error)
	ListObjectVersions(bucket, prefix string, maxKeys int) ([]ObjectRecord, error)
	ListObjectVersionIDs(bucket, key string) ([]string, error)
	ListObjectsPage(bucket, prefix, startAfter string, maxKeys int) ([]ObjectRecord, bool, string, error)
	SetObjectTags(bucket, key, versionID string, tags map[string]string) error
	SetObjectReplicationStatus(bucket, key, versionID, status string) error
	UpdateObjectMeta(bucket, key, versionID string, meta map[string]string, contentType string) error
	SetObjectLegalHold(bucket, key, versionID string, hold bool) error
	SetObjectRetention(bucket, key, versionID string, until time.Time, mode string) error
	TotalObjectBytes() (int64, error)
	CountObjects() (int, error)
	BucketObjectCount(bucket string) (int, error)
	BucketTotalSize(bucket string) (int64, error)

	// Multipart
	PutMultipart(rec MultipartRecord) error
	GetMultipart(uploadID string) (MultipartRecord, error)
	DeleteMultipart(uploadID string) error
	ListMultipart(bucket string) ([]MultipartRecord, error)

	// Access keys
	PutAccessKey(rec AccessKeyRecord) error
	GetAccessKey(accessKey string) (AccessKeyRecord, error)
	ListAccessKeys() ([]AccessKeyRecord, error)
	DeleteAccessKey(accessKey string) error

	// Users
	PutUser(rec UserRecord) error
	GetUser(id string) (UserRecord, error)
	GetUserByUsername(username string) (UserRecord, error)
	UpdateUser(rec UserRecord) error
	DeleteUser(id string) error
	ListUsers() ([]UserRecord, error)
	CountUsers() (int, error)

	// Teams
	PutTeam(rec TeamRecord) error
	GetTeam(id string) (TeamRecord, error)
	ListTeams() ([]TeamRecord, error)
	DeleteTeam(id string) error
	UpdateTeam(rec TeamRecord) error
	AddUserTeam(userID, teamID string) error
	RemoveUserTeam(userID, teamID string) error
	ListUserTeamIDs(userID string) ([]string, error)
	ListTeamMemberUserIDs(teamID string) ([]string, error)

	// Tenants
	EnsureDefaultTenant() error
	PutTenant(rec TenantRecord) error
	GetTenant(id string) (TenantRecord, error)
	ListTenants() ([]TenantRecord, error)
	DeleteTenant(id string) error

	// System config & trash
	GetSystemConfig() (SystemConfig, error)
	PutSystemConfig(cfg SystemConfig) error
	PutTrash(rec TrashRecord) error
	GetTrash(id string) (TrashRecord, error)
	DeleteTrash(id string) error
	ListTrash(bucketFilter string) ([]TrashRecord, error)

	// API tokens
	PutConsoleToken(rec ConsoleTokenRecord) error
	GetConsoleToken(id string) (ConsoleTokenRecord, error)
	FindConsoleTokenByHash(hash string) (ConsoleTokenRecord, error)
	ListConsoleTokens(userID string) ([]ConsoleTokenRecord, error)
	DeleteConsoleToken(id string) error

	// Webhooks
	PutWebhook(rec WebhookRecord) error
	GetWebhook(id string) (WebhookRecord, error)
	ListWebhooks() ([]WebhookRecord, error)
	DeleteWebhook(id string) error
	PutWebhookDelivery(rec WebhookDeliveryRecord) error
	GetWebhookDelivery(id string) (WebhookDeliveryRecord, error)
	ListWebhookDeliveries(webhookID string, limit int) ([]WebhookDeliveryRecord, error)

	// Activity / audit
	AppendActivity(rec ActivityRecord) error
	ListActivity(f ActivityFilter) (ActivityListResult, error)
	PurgeActivityBefore(cutoff time.Time) (int, error)
	ListActivityChain() ([]ActivityRecord, error)
	AuditChainHead() (seq int64, hash string, count int64, err error)
	PutAuditCheckpoint(cp AuditCheckpoint) error
	ListAuditCheckpoints() ([]AuditCheckpoint, error)
	LatestAuditCheckpoint() (AuditCheckpoint, error)

	// Usage
	AddUsageBytes(upload, download int64) error
	GetUsageCounters() (UsageCounters, error)
	PutUsageSnapshot(snap UsageSnapshot) error
	ListUsageSnapshots(days int) ([]UsageSnapshot, error)
	BucketUsageStats(filter BucketListFilter) ([]BucketUsage, error)
	OwnerUsage(owner string) (objectCount int, totalBytes int64, err error)

	// Search & favorites
	Search(query string, ownerFilter string, includeUsers bool, offset, limit int) ([]SearchResult, int, error)
	PutFavorite(rec FavoriteRecord) error
	ListFavorites(userID string) ([]FavoriteRecord, error)
	GetFavorite(userID, id string) (FavoriteRecord, error)
	DeleteFavorite(userID, id string) error
	FindFavorite(userID, favType, bucket, prefix string) (FavoriteRecord, error)

	// Gateway & replication
	PutGatewayConnection(rec GatewayConnection) error
	GetGatewayConnection(id string) (GatewayConnection, error)
	ListGatewayConnections() ([]GatewayConnection, error)
	DeleteGatewayConnection(id string) error
	PutReplicationRule(rec ReplicationRule) error
	GetReplicationRule(id string) (ReplicationRule, error)
	ListReplicationRules() ([]ReplicationRule, error)
	DeleteReplicationRule(id string) error
	ListReplicationRulesForBucket(bucket string) ([]ReplicationRule, error)
	PutReplicationTask(rec ReplicationTask) error
	GetReplicationTask(id string) (ReplicationTask, error)
	ListReplicationTasks(status string, limit int) ([]ReplicationTask, error)
	ListDueReplicationTasks(limit int, now time.Time) ([]ReplicationTask, error)
	CountPendingReplicationTasks() (int, time.Time, error)
	GetGatewayStats() (GatewayStats, error)
	PutGatewayStats(stats GatewayStats) error
	UpdateGatewayStats(fn func(*GatewayStats)) error
	AddReplicationError(rec ReplicationErrorRecord) error
	ListReplicationErrors(limit int) ([]ReplicationErrorRecord, error)
	ClearReplicationErrors() error
	RetryFailedReplicationTasks() (int, error)
	CountBrokenReplicationRules() (int, error)
	PutSyncJob(rec SyncJob) error
	GetSyncJob(id string) (SyncJob, error)
	ListSyncJobs(ruleID string, limit int) ([]SyncJob, error)

	// Federation
	PutFederationCluster(rec FederationCluster) error
	GetFederationCluster(id string) (FederationCluster, error)
	ListFederationClusters() ([]FederationCluster, error)
	DeleteFederationCluster(id string) error

	// Trusted clusters (multi-cluster mTLS pairing)
	PutTrustedCluster(rec TrustedCluster) error
	GetTrustedCluster(id string) (TrustedCluster, error)
	ListTrustedClusters(activeOnly bool) ([]TrustedCluster, error)
	DeactivateTrustedCluster(id string) error
	PutClusterPairingSession(rec ClusterPairingSession) error
	GetClusterPairingSession(tokenHash string) (ClusterPairingSession, error)
	MarkClusterPairingSessionUsed(tokenHash string, usedAt time.Time) error
	PutClusterCertificate(rec ClusterCertificate) error
	ListClusterCertificates(clusterID string) ([]ClusterCertificate, error)
	RevokeClusterCertificate(serial string, revokedAt time.Time) error
	ListRevokedClusterCertSerials() ([]string, error)

	// Shared links
	PutSharedLink(rec SharedLinkRecord) error
	GetSharedLink(id string) (SharedLinkRecord, error)
	GetSharedLinkByToken(token string) (SharedLinkRecord, error)
	ListSharedLinks(bucket, key string) ([]SharedLinkRecord, error)
	DeleteSharedLink(id string) error
	IncrementSharedLinkDownload(id string) (SharedLinkRecord, error)

	// Tenant members
	PutTenantMember(rec TenantMemberRecord) error
	GetTenantMember(tenantID, userID string) (TenantMemberRecord, error)
	ListTenantMembers(tenantID string) ([]TenantMemberRecord, error)
	ListUserTenants(userID string) ([]TenantMemberRecord, error)
	UpdateTenantMemberRole(tenantID, userID, role string) error
	DeleteTenantMember(tenantID, userID string) error

	// Tenant groups
	PutTenantGroup(rec TenantGroupRecord) error
	GetTenantGroup(id string) (TenantGroupRecord, error)
	ListTenantGroups(tenantID string) ([]TenantGroupRecord, error)
	DeleteTenantGroup(id string) error
	CountTenantGroups(tenantID string) (int, error)
	ReplaceTenantGroupBuckets(groupID string, bucketKeys []string) error
	ListTenantGroupBuckets(groupID string) ([]string, error)
	ListTenantGroupBucketKeys(tenantID string) ([]string, error)
	ReplaceUserTenantGroups(tenantID, userID string, groupIDs []string) error
	ListUserTenantGroupIDs(tenantID, userID string) ([]string, error)
	ListTenantGroupMembers(groupID string) ([]string, error)
	ListUserGroupBucketAccess(userID string) ([]UserGroupBucketAccess, error)
	RemoveUserFromTenantGroups(tenantID, userID string) error

	// HA / Postgres monitoring
	ReplicationLagSeconds() (float64, bool)

	// Site replication (Postgres)
	PutSiteReplicationPeer(rec SiteReplicationPeer) error
	GetSiteReplicationPeer(id string) (SiteReplicationPeer, error)
	ListSiteReplicationPeers() ([]SiteReplicationPeer, error)
	DeleteSiteReplicationPeer(id string) error
	PutSiteReplicationRule(rec SiteReplicationRule) error
	ListSiteReplicationRules() ([]SiteReplicationRule, error)
	DeleteSiteReplicationRule(id string) error
	ListSiteReplicationRulesForBucket(bucket string) ([]SiteReplicationRule, error)
	ListSiteReplicationRulesForTrustedCluster(clusterID string) ([]SiteReplicationRule, error)
	PutSiteReplicationTask(rec SiteReplicationTask) error
	ListDueSiteReplicationTasks(limit int, now time.Time) ([]SiteReplicationTask, error)
	ListSiteReplicationTasks() ([]SiteReplicationTask, error)
	SiteReplicationStatus() (SiteReplicationStatus, error)

	// S3 bucket replication configuration
	PutBucketReplication(rec BucketReplicationConfig) error
	GetBucketReplication(bucket string) (BucketReplicationConfig, error)
	DeleteBucketReplication(bucket string) error
	ListBucketReplication() ([]BucketReplicationConfig, error)

	// Sharing policies (global, tenant, bucket). scope_id is empty for global.
	PutSharingPolicy(rec SharingPolicy) error
	GetSharingPolicy(scope, scopeID string) (SharingPolicy, error)
	TouchSharePasswordFailure(id string, failures int, at *time.Time) error
	// ClaimShareTerminalEvent marks a share link so ShareExpired or
	// ShareLimitReached is emitted once. kind is "expired" or "limit".
	// The bool is true only for the caller that won the claim.
	ClaimShareTerminalEvent(id, kind string, at time.Time) (bool, error)

	// MFA step-up tokens and replay guards. Shared by every cluster node.
	PutMFAActionToken(rec MFAActionToken) error
	ConsumeMFAActionToken(hash string, match MFATokenMatch, now time.Time) (MFAActionToken, error)
	PurgeMFAActionTokens(now time.Time) error
	ClaimTOTPStep(userID string, step int64) (bool, error)
	ClaimMFADeniedSlot(userID, action string, now time.Time) (bool, error)
	NoteMFAStepUpFailure(userID string, now time.Time) (MFAStepUpState, error)
	MFAStepUpLocked(userID string, now time.Time) (MFAStepUpState, error)
	ClearMFAStepUpFailures(userID string) error
	ResetTOTPStep(userID string) error

	// Object encryption (ADR-0006). Shared by Bolt and Postgres.
	GetKMSState() (KMSState, error)
	InitKMSState(st KMSState) (KMSState, error)
	PutKMSState(st KMSState) error
	PutKMSKey(rec KMSKeyRecord) error
	GetKMSKey(id string) (KMSKeyRecord, error)
	ListKMSKeys() ([]KMSKeyRecord, error)
	PutKMSJob(rec KMSJob) error
	GetKMSJob(id string) (KMSJob, error)
	ListKMSJobs() ([]KMSJob, error)
	PutBucketEncryption(storageKey string, enc BucketEncryption) error
	GetBucketEncryption(storageKey string) (BucketEncryption, error)
	DeleteBucketEncryption(storageKey string) error
	// SetObjectEncryptionIfAbsent stores enc when the object has no encryption
	// marker yet. A marker already stored, including plaintext, is left as it
	// is. applied is false when the row was missing or already marked.
	// versionID empty updates the latest row.
	SetObjectEncryptionIfAbsent(bucket, key, versionID string, enc *ObjectEncryption) (applied bool, err error)
	UpsertNodeHeartbeat(nodeID, version string, at time.Time) error
	// RegisterNodeAddress records the URL other nodes use to reach nodeID.
	// Follower write forwarding reads it from this registry.
	RegisterNodeAddress(nodeID, address string) error
	UpdateNodeKMSStatus(nodeID string, st NodeKMSStatus) error
	ListNodeHeartbeats(since time.Time) ([]NodeHeartbeat, error)
	// LiveLeader is the unexpired HA lease in ha_leader_lock (1.5.0 E07).
	// holder is holder_id. ok is false when the row is missing, expired, or
	// this store has no lease table (Bolt).
	LiveLeader() (holder string, ok bool, err error)
	// ListRecentLeaderAttempts is every holder_id that ran the lease INSERT
	// since, including a follower whose ON CONFLICT WHERE did not change the
	// row. Bolt has no lease table and returns nil.
	ListRecentLeaderAttempts(since time.Time) ([]string, error)

	// Field encryption KEK registry
	ListEncryptionKeys(ctx context.Context) ([]EncryptionKeyRecord, error)
	GetEncryptionKey(ctx context.Context, kekID string) (EncryptionKeyRecord, error)
	GetActiveEncryptionKey(ctx context.Context) (EncryptionKeyRecord, error)
	InsertEncryptionKey(ctx context.Context, rec EncryptionKeyRecord) error
	SetEncryptionKeyActive(ctx context.Context, kekID string) error
}

// Compile-time check: BoltDB Store implements MetadataStore.
var _ MetadataStore = (*Store)(nil)
