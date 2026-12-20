import { requestStepUp } from "@/lib/step-up";

const API_BASE = "/api/v1";
const TOKEN_KEY = "datasafe_admin_token";
const ROLE_KEY = "datasafe_admin_role";
const USER_KEY = "datasafe_admin_user";
const AUTH_SOURCE_KEY = "datasafe_auth_source";
const TENANT_MEMBERSHIPS_KEY = "datasafe_tenant_memberships";
const IS_TENANT_ADMIN_KEY = "datasafe_is_tenant_admin";

export type UserRole = "administrator" | "operator" | "user";
export type TenantRole = "tenant_admin" | "member" | "viewer";

export type TenantMembership = {
  tenant_id: string;
  tenant_name?: string;
  role: TenantRole | string;
};

export type Bucket = {
  name: string;
  created_at: string;
  owner?: string;
  owner_id?: string;
  visibility?: string;
  default_encryption?: string;
  encryption_provider?: string;
  kms_key_status?: string;
  kms_master_key_id?: string;
  tenant_id?: string;
  storage_key?: string;
  access?: {
    ownership: "owned" | "shared" | "tenant";
    can_read: boolean;
    can_write: boolean;
    shared_by?: string | null;
    shared_prefixes?: string[];
  };
};
export type ObjectRow = {
  key: string;
  size: number;
  etag: string;
  last_modified: string;
  version_id?: string;
  content_type?: string;
  scheduled_delete_at?: string;
  legal_hold?: boolean;
  retention_until?: string;
  storage_class?: string;
  metadata?: Record<string, string>;
  tags?: Record<string, string>;
  created_at?: string;
};

export type LifecycleTag = { key: string; value: string };

export type LifecycleFilter = {
  prefix?: string;
  tag?: LifecycleTag;
  and?: {
    prefix?: string;
    tags?: LifecycleTag[];
    object_size_greater_than?: number;
    object_size_less_than?: number;
  };
  object_size_greater_than?: number;
  object_size_less_than?: number;
};

export type LifecycleRule = {
  id: string;
  name?: string;
  prefix?: string;
  action?: string;
  expiration_days: number;
  enabled: boolean;
  filter?: LifecycleFilter;
  expiration?: { days?: number; date?: string; expired_object_delete_marker?: boolean };
  noncurrent_version_expiration?: { noncurrent_days: number; newer_noncurrent_versions?: number };
  noncurrent_version_transition?: { noncurrent_days: number; newer_noncurrent_versions?: number; storage_class: string };
  transition?: { days?: number; date?: string; storage_class: string };
  abort_incomplete_multipart_upload?: { days_after_initiation: number };
};

export type QuotaInfo = {
  max_size_bytes: number;
  max_objects: number;
  used_size: number;
  used_objects: number;
  remaining_size?: number;
  remaining_objects?: number;
};
export type AccessKey = {
  access_key: string;
  label: string;
  created_at: string;
  owner?: string;
  created_with_mfa?: boolean;
};
export type CreatedKey = AccessKey & { secret_key: string };

export type ActivityEvent = {
  id: string;
  seq?: number;
  timestamp: string;
  user: string;
  action: string;
  resource_type: string;
  resource_name: string;
  ip_address: string;
  prev_hash?: string;
  hash?: string;
  client_cert_cn?: string;
  client_cert_san?: string;
};

export type SIEMSettings = {
  enabled: boolean;
  address?: string;
  protocol?: string;
  format?: string;
  tls_ca_file?: string;
  tls_cert_file?: string;
  tls_key_file?: string;
  hostname?: string;
  app_name?: string;
  env_locked?: boolean;
};

export type AuditStatus = {
  seq: number;
  hash: string;
  count: number;
  checkpoints: number;
  public_key: string;
  worm_bucket?: string;
  siem_enabled?: boolean;
};

export type AuditVerifyFinding = {
  kind: string;
  seq?: number;
  id?: string;
  message: string;
};

export type AuditVerifyResult = {
  ok: boolean;
  records: number;
  checkpoints?: number;
  head_seq?: number;
  head_hash?: string;
  findings?: AuditVerifyFinding[];
};

export type AuditCheckpoint = {
  id: string;
  seq: number;
  last_hash: string;
  record_count: number;
  created_at: string;
  prev_checkpoint_hash?: string;
  hash: string;
  public_key: string;
  signature: string;
};

export type UsageSummary = {
  bucket_count: number;
  object_count: number;
  total_size: number;
  upload_bytes: number;
  download_bytes: number;
};

export type BucketUsage = {
  name: string;
  object_count: number;
  total_size: number;
  last_activity?: string;
  owner: string;
};

export type UsageResponse = {
  scope?: { system_wide: boolean };
  summary: UsageSummary;
  quota?: QuotaInfo;
  buckets: BucketUsage[];
  storage_growth: { date: string; bytes: number }[];
  objects_growth: { date: string; objects: number }[];
};

export type ConsoleUser = {
  id: string;
  username: string;
  email: string;
  role: UserRole;
  status: "active" | "suspended";
  max_size_bytes?: number;
  max_objects?: number;
  last_login?: string;
  created_at: string;
};

export type KMSJob = {
  id: string;
  type: string;
  bucket: string;
  key_id: string;
  target_version: number;
  status: string;
  total: number;
  done: number;
  errors: number;
  eta_seconds: number;
  samples?: string[];
  holder_id?: string;
  started_by?: string;
  vault_delete_error?: string;
};

export type BucketEncryption = {
  enabled: boolean;
  algorithm: string;
  provider: string;
  key_id: string;
  key_version?: number;
  key_status: string;
  active_job_id?: string;
  visibility: string;
  server_key_configured: boolean;
  vault_configured: boolean;
  kms_available?: boolean;
  kms_probed?: boolean;
  allowlist: string;
  can_edit: boolean;
  default_key_id: string;
  metadata_backend?: string;
  ha_enabled?: boolean;
};

export type KMSSettings = {
  status: "unconfigured" | "checking" | "connected" | "error" | string;
  provider?: string;
  addr?: string;
  namespace?: string;
  transit_mount?: string;
  ca_cert?: string;
  auth?: "approle" | "token" | string;
  role_id?: string;
  secret_id_set?: boolean;
  token_set?: boolean;
  env_locked?: {
    provider?: boolean;
    addr?: boolean;
    namespace?: boolean;
    mount?: boolean;
    ca_cert?: boolean;
    role_id?: boolean;
    secret?: boolean;
    token?: boolean;
  };
  allowlist?: string;
  error?: string;
  message?: string;
  kms_available?: boolean;
};

export type KMSNodeStatus = {
  node_id: string;
  version?: string;
  provider?: string;
  available?: boolean | null;
  error?: string;
  checked_at?: string;
};

export type BucketSettings = {
  name: string;
  owner: string;
  owner_id?: string;
  description: string;
  versioning_enabled: boolean;
  versioning_suspended?: boolean;
  object_lock_enabled: boolean;
  retention_days?: number;
  retention_mode?: "GOVERNANCE" | "COMPLIANCE" | string;
  storage_class?: string;
  tenant_id?: string;
  visibility: string;
  max_size_bytes: number;
  max_objects: number;
  lifecycle_rules: LifecycleRule[];
  tags?: Record<string, string>;
  read_verify?: boolean;
};

export type ScrubStatus = {
  running: boolean;
  enabled: boolean;
  leader: boolean;
  read_verify: boolean;
  auto_heal: boolean;
  interval?: string;
  bytes_per_sec?: number;
  last_started_at?: string;
  last_finished_at?: string;
  last_duration_ms?: number;
  last_objects?: number;
  last_bytes?: number;
  last_corruptions?: number;
  last_healed?: number;
  last_quarantined?: number;
  last_error?: string;
  current_bucket?: string;
};

export type SignedVerificationReport = {
  manifest: {
    version: number;
    bucket: string;
    generated_at: string;
    summary: {
      objects: number;
      ok: number;
      repaired: number;
      corrupt: number;
      quarantined: number;
      missing: number;
      bytes: number;
    };
  };
  signature: string;
  key_id: string;
};

export const QUOTA_PRESETS = [
  { label: "Unlimited", bytes: 0 },
  { label: "10 GB", bytes: 10 * 1024 * 1024 * 1024 },
  { label: "100 GB", bytes: 100 * 1024 * 1024 * 1024 },
  { label: "1 TB", bytes: 1024 * 1024 * 1024 * 1024 },
] as const;

export const OBJECT_QUOTA_PRESETS = [
  { label: "Unlimited", count: 0 },
  { label: "1 000", count: 1000 },
  { label: "10 000", count: 10000 },
  { label: "100 000", count: 100000 },
  { label: "1 000 000", count: 1000000 },
] as const;

export type TrashItem = {
  id: string;
  original_bucket: string;
  original_key: string;
  trash_key: string;
  size: number;
  deleted_by?: string;
  deleted_at: string;
};

export type APIToken = {
  id: string;
  name: string;
  username: string;
  scopes: string[];
  expires_at: string;
  created_at: string;
};

export type Webhook = {
  id: string;
  name: string;
  url: string;
  events: string[];
  headers?: Record<string, string>;
  enabled: boolean;
  created_at: string;
};

export const WEBHOOK_EVENTS = [
  "ObjectCreated",
  "ObjectDeleted",
  "BucketCreated",
  "BucketDeleted",
  "UserCreated",
] as const;

export type StorageQuotaUnit = "MB" | "GB" | "TB";

export function bytesFromQuota(value: number, unit: StorageQuotaUnit): number {
  if (value <= 0) return 0;
  const mult = unit === "TB" ? 1024 ** 4 : unit === "GB" ? 1024 ** 3 : 1024 ** 2;
  return Math.round(value * mult);
}

export function quotaFromBytes(bytes: number): { value: number; unit: StorageQuotaUnit; unlimited: boolean } {
  if (!bytes || bytes <= 0) return { value: 0, unit: "GB", unlimited: true };
  if (bytes % 1024 ** 4 === 0) return { value: bytes / 1024 ** 4, unit: "TB", unlimited: false };
  if (bytes % 1024 ** 3 === 0) return { value: bytes / 1024 ** 3, unit: "GB", unlimited: false };
  return { value: Math.max(1, Math.round(bytes / 1024 ** 2)), unit: "MB", unlimited: false };
}

export type LogSinkEndpoint = {
  enabled?: boolean;
  address?: string;
  username?: string;
  password?: string;
  token?: string;
  tls?: boolean;
  headers?: Record<string, string>;
  index?: string;
};

export type LoggingConfig = {
  syslog?: LogSinkEndpoint;
  loki?: LogSinkEndpoint;
  elasticsearch?: LogSinkEndpoint;
  webhook?: LogSinkEndpoint;
};

export type SystemConfig = {
  initial_setup_completed?: boolean;
  admin_first_login_completed?: boolean;
  admin_password_changed?: boolean;
  soft_delete_enabled: boolean;
  trash_retention_days: number;
  external_s3?: ExternalS3Config;
  ldap?: LDAPConfig;
  oidc?: OIDCConfig;
  mfa?: MFASettings;
  cluster?: ClusterConfig;
  logging?: LoggingConfig;
  siem?: SIEMSettings;
  audit?: {
    worm_bucket?: string;
    checkpoint_interval?: string;
    checkpoint_every?: number;
  };
};

export type ExternalS3Config = {
  endpoint: string;
  access_key_id: string;
  secret_access_key?: string;
  bucket: string;
  region: string;
  use_ssl: boolean;
};

export type SetupStatus = {
  initial_setup_completed: boolean;
  admin_first_login_completed: boolean;
  admin_password_changed: boolean;
  needs_password_change: boolean;
  needs_setup: boolean;
};

export type SharedLink = {
  id: string;
  bucket: string;
  key: string;
  token: string;
  expires_at?: string;
  max_downloads: number;
  download_count: number;
  created_by: string;
  created_at: string;
};

export type TenantMember = {
  user_id: string;
  username?: string;
  email?: string;
  role: string;
  groups?: { id: string; name: string }[];
};

export type TenantGroup = {
  id: string;
  tenant_id: string;
  name: string;
  external_name?: string;
  description?: string;
  access_level: "read" | "read_write";
  created_at: string;
  bucket_count?: number;
  member_count?: number;
};

export type BucketAccessGrant = {
  user_id: string;
  username?: string;
  prefix?: string;
  can_read: boolean;
  can_write: boolean;
  level?: "read" | "write" | "admin" | string;
};

export type SharingPolicy = {
  public_access_blocked?: boolean | null;
  share_links_allowed?: boolean | null;
  presign_allowed?: boolean | null;
  max_share_ttl_sec?: number | null;
  max_presign_ttl_sec?: number | null;
  share_password_required?: boolean | null;
};

export type EffectiveSharing = {
  public_access_blocked: boolean;
  share_links_allowed: boolean;
  presign_allowed: boolean;
  max_share_ttl_sec: number;
  max_presign_ttl_sec: number;
  share_password_required: boolean;
  public_access_blocked_by?: string;
  share_links_blocked_by?: string;
  presign_blocked_by?: string;
  password_required_by?: string;
};

export type SharingView = {
  policy: SharingPolicy;
  effective: EffectiveSharing;
  locked: string[];
};

export type UserNotification = {
  id: string;
  kind: string;
  title: string;
  body?: string;
  link?: string;
  read_at?: string;
  created_at: string;
};

export type RecentItem = {
  id: string;
  bucket: string;
  prefix?: string;
  accessed_at: string;
};

export type LDAPConfig = {
  enabled?: boolean;
  url?: string;
  bind_dn?: string;
  bind_password?: string;
  base_dn?: string;
  group_dn?: string;
  user_attr?: string;
  group_attr?: string;
  group_role_map?: Record<string, string>;
  sync_on_login?: boolean;
  sync_interval_minutes?: number;
};

export type TLSStatus = {
  enabled: boolean;
  mode: string;
  min_version?: string;
  client_auth?: string;
  cert_file?: string;
  subject?: string;
  dns_names?: string[];
  not_after?: string;
  hot_reload?: boolean;
  acme_directory?: string;
  console_addr?: string;
  console_tls?: boolean;
  last_reload?: string;
  last_reload_ok?: boolean;
  reload_error?: string;
  native_go_tls?: boolean;
  gost_proxy_mode?: boolean;
};

export type SecurityStatus = {
  weak_secrets: string[];
  doc?: string;
  operator_write_all?: boolean;
  tls?: TLSStatus;
};

export type OIDCConfig = {
  enabled?: boolean;
  issuer?: string;
  internal_issuer?: string;
  client_id?: string;
  client_secret?: string;
  redirect_url?: string;
  groups_claim?: string;
};

export type MFASettings = {
  require_admin_mfa?: boolean;
  require_bucket_admin_mfa?: boolean;
  grace_period_days?: number;
  apply_to_tenant_admins?: boolean;
  apply_to_global_admins?: boolean;
  enabled_at?: string;
  oidc_accepted_amr?: string[];
  oidc_accepted_acr?: string[];
};

export type MFAPolicyView = {
  policy: MFASettings;
  dangerous_actions: string[];
  users_without_mfa: {
    user_id: string;
    username: string;
    grace_until?: string;
    in_grace: boolean;
  }[];
};

export type MeMFAPolicy = {
  applies: boolean;
  in_grace: boolean;
  grace_until?: string;
  has_factor: boolean;
  has_local_factor: boolean;
  banner: boolean;
};

export type ClusterNode = {
  id: string;
  address: string;
  role: string;
  status?: string;
};

export type ErasurePoolStatus = {
  pool_id: string;
  layout: string;
  codec: string;
  write_quorum: number;
  read_quorum: number;
  sets: number;
  healthy: boolean;
  degraded: boolean;
  degraded_objects: number;
  drives_online: number;
  drives_offline: number;
  nodes_online: number;
  nodes_offline: number;
  heal_in_progress: boolean;
  rebalance_progress: number;
  rebalance_running: boolean;
  drives: { id: string; node_id: string; path: string; online: boolean; error?: string }[];
  nodes: { id: string; online: boolean; drives_online: number; drives_total: number }[];
};

export type ClusterConfig = {
  distributed_mode?: boolean;
  nodes?: ClusterNode[];
  erasure_coding_planned?: boolean;
  disk_paths?: string[];
};

export type Tenant = {
  id: string;
  name: string;
  status: string;
  created_at: string;
};

export type Team = {
  id: string;
  name: string;
  created_at: string;
};

export type TeamMember = {
  user_id: string;
  username: string;
  email: string;
};

export type GatewayConnection = {
  id: string;
  name: string;
  endpoint: string;
  region: string;
  access_key: string;
  path_style: boolean;
  tls_verify: boolean;
  status?: string;
  last_check?: string;
  created_at: string;
};

export type ReplicationRule = {
  id: string;
  name?: string;
  source_bucket: string;
  dest_connection_id: string;
  dest_bucket: string;
  enabled: boolean;
  created_at: string;
  sync_schedule?: string;
  last_sync_at?: string;
  last_sync_status?: string;
  last_sync_error?: string;
  last_sync_objects?: number;
};

export type SiteReplicationPeer = {
  id: string;
  name: string;
  endpoint: string;
  access_key: string;
  enabled: boolean;
  created_at: string;
};

export type SiteReplicationRule = {
  id: string;
  peer_id?: string;
  trusted_cluster_id?: string;
  source_bucket: string;
  dest_bucket: string;
  direction: string;
  enabled: boolean;
  created_at: string;
};

export type ReplicationRPOBucket = {
  bucket: string;
  site: string;
  engine: string;
  lag_seconds: number;
  pending_objects: number;
  pending_bytes: number;
  failed_objects: number;
  rpo_seconds: number;
  breached: boolean;
};

export type SiteReplicationStatus = {
  pending_count: number;
  lag_seconds: number;
  last_error?: string;
  last_processed_at?: string;
  pending_bytes?: number;
  failed_count?: number;
  rpo_seconds?: number;
  breached?: boolean;
  buckets?: ReplicationRPOBucket[];
};

export type ReplicationTask = {
  id: string;
  rule_id: string;
  event: string;
  source_bucket: string;
  key: string;
  status: string;
  attempts: number;
  bytes: number;
  error?: string;
  created_at: string;
  processed_at?: string;
};

export type ReplicationError = {
  id: string;
  task_id?: string;
  rule_id: string;
  event: string;
  source_bucket: string;
  key: string;
  message: string;
  created_at: string;
};

export type SyncJob = {
  id: string;
  rule_id: string;
  status: string;
  objects_synced: number;
  errors: number;
  message?: string;
  started_at: string;
  ended_at?: string;
};

export type GatewayHealth = {
  connections_total: number;
  connections_ok: number;
  rules_total: number;
  rules_broken?: number;
  public_read_rules?: number;
  recent_jobs: SyncJob[];
  recent_errors?: ReplicationError[];
  queue_pending: number;
  queue_lag_seconds: number;
  bytes_replicated: number;
  replication_errors: number;
  tasks_completed: number;
  last_processed_at?: string;
};

export type FederationCluster = {
  id: string;
  name: string;
  endpoint: string;
  region?: string;
  status?: string;
  cluster_id: string;
  created_at: string;
};

export type TrustedCluster = {
  id: string;
  name: string;
  endpoint: string;
  auth_mode: string;
  peer_ca_fingerprint?: string;
  status: string;
  cert_expires_at?: string;
  last_rotated_at?: string;
  next_rotation_at?: string;
  safety_number?: string;
  created_at: string;
  active: boolean;
  is_local?: boolean;
};

export type ClusterCertificate = {
  serial: string;
  cluster_id: string;
  role: string;
  not_before: string;
  not_after: string;
  revoked_at?: string;
};

export const RETENTION_PRESETS = [
  { label: "30 days", days: 30 },
  { label: "90 days", days: 90 },
  { label: "1 year", days: 365 },
] as const;

export const STORAGE_CLASSES = [
  { value: "hot", label: "Hot" },
  { value: "warm", label: "Warm" },
  { value: "cold", label: "Cold" },
] as const;

export type SearchResult = {
  type: "bucket" | "object" | "user";
  name: string;
  bucket?: string;
  key?: string;
  size?: number;
  owner?: string;
  username?: string;
  email?: string;
  last_modified?: string;
};

export type Favorite = {
  id: string;
  user_id: string;
  type: "bucket" | "folder";
  bucket: string;
  prefix?: string;
  created_at: string;
};

export type WebhookDelivery = {
  id: string;
  webhook_id: string;
  event: string;
  url: string;
  status_code: number;
  success: boolean;
  error?: string;
  attempts: number;
  payload: string;
  created_at: string;
  last_attempt: string;
};

export type MultipartUploadProgress = {
  loaded: number;
  total: number;
  partsDone: number;
  partsTotal: number;
  speed: number;
  eta: number;
};

export const MULTIPART_THRESHOLD = 64 * 1024 * 1024;
export const MULTIPART_PART_SIZE = 64 * 1024 * 1024;
export const MULTIPART_UPLOAD_CONCURRENCY = 4;

export function getToken(): string | null {
  return sessionStorage.getItem(TOKEN_KEY);
}

export function getRole(): UserRole | null {
  const r = sessionStorage.getItem(ROLE_KEY);
  return r as UserRole | null;
}

export function getUsername(): string | null {
  return sessionStorage.getItem(USER_KEY);
}

export function setToken(token: string): void {
  sessionStorage.setItem(TOKEN_KEY, token);
}

export function setSession(token: string, role: UserRole, username: string, authSource?: string): void {
  sessionStorage.setItem(TOKEN_KEY, token);
  sessionStorage.setItem(ROLE_KEY, role);
  sessionStorage.setItem(USER_KEY, username);
  if (authSource) {
    sessionStorage.setItem(AUTH_SOURCE_KEY, authSource);
  } else {
    sessionStorage.removeItem(AUTH_SOURCE_KEY);
  }
}

export function getTenantMemberships(): TenantMembership[] {
  const raw = sessionStorage.getItem(TENANT_MEMBERSHIPS_KEY);
  if (!raw) return [];
  try {
    return JSON.parse(raw) as TenantMembership[];
  } catch {
    return [];
  }
}

export function isTenantAdminSession(): boolean {
  return sessionStorage.getItem(IS_TENANT_ADMIN_KEY) === "1" || isAdministrator();
}

export function canManageTenant(tenantId: string): boolean {
  if (isAdministrator()) return true;
  return getTenantMemberships().some((m) => m.tenant_id === tenantId && m.role === "tenant_admin");
}

export function setSessionProfile(
  token: string,
  role: UserRole,
  username: string,
  opts?: { authSource?: string; tenantMemberships?: TenantMembership[]; isTenantAdmin?: boolean }
): void {
  setSession(token, role, username, opts?.authSource);
  if (opts?.tenantMemberships) {
    sessionStorage.setItem(TENANT_MEMBERSHIPS_KEY, JSON.stringify(opts.tenantMemberships));
  } else {
    sessionStorage.removeItem(TENANT_MEMBERSHIPS_KEY);
  }
  if (opts?.isTenantAdmin) {
    sessionStorage.setItem(IS_TENANT_ADMIN_KEY, "1");
  } else {
    sessionStorage.removeItem(IS_TENANT_ADMIN_KEY);
  }
}

export async function refreshSessionFromMe(): Promise<void> {
  const token = getToken();
  if (!token) return;
  const me = await fetchJSON<{
    username: string;
    role: UserRole;
    auth_source?: string;
    tenant_memberships?: TenantMembership[];
    is_tenant_admin?: boolean;
    mfa_setup_required?: boolean;
    mfa_enabled?: boolean;
  }>("/me");
  setSessionProfile(token, me.role, me.username, {
    authSource: me.auth_source,
    tenantMemberships: me.tenant_memberships,
    isTenantAdmin: me.is_tenant_admin,
  });
  if (me.mfa_setup_required) {
    localStorage.setItem("datasafe_mfa_setup_required", "1");
  } else if (me.mfa_enabled) {
    localStorage.removeItem("datasafe_mfa_setup_required");
  }
}

export function isMfaSetupRequired(): boolean {
  return localStorage.getItem("datasafe_mfa_setup_required") === "1";
}

export function getAuthSource(): string | null {
  return sessionStorage.getItem(AUTH_SOURCE_KEY);
}

export function clearToken(): void {
  sessionStorage.removeItem(TOKEN_KEY);
  sessionStorage.removeItem(ROLE_KEY);
  sessionStorage.removeItem(USER_KEY);
  sessionStorage.removeItem(AUTH_SOURCE_KEY);
  sessionStorage.removeItem(TENANT_MEMBERSHIPS_KEY);
  sessionStorage.removeItem(IS_TENANT_ADMIN_KEY);
  localStorage.removeItem("datasafe_mfa_setup_required");
}

export function isAuthenticated(): boolean {
  return !!getToken();
}

export function isAdministrator(): boolean {
  return getRole() === "administrator";
}

export class ApiError extends Error {
  status: number;
  /** Parsed JSON body fields when the API returns structured errors. */
  body?: Record<string, unknown>;
  constructor(message: string, status: number, body?: Record<string, unknown>) {
    super(message);
    this.status = status;
    this.body = body;
  }

  objectCount(): number | undefined {
    const n = this.body?.object_count;
    return typeof n === "number" ? n : undefined;
  }
}

async function readAPIError(res: Response): Promise<{ message: string; body?: Record<string, unknown> }> {
  const text = await res.text();
  let message = text || res.statusText;
  let body: Record<string, unknown> | undefined;
  try {
    const json = JSON.parse(text) as Record<string, unknown>;
    body = json;
    if (typeof json.error === "string") message = json.error;
  } catch {
    /* use raw text */
  }
  return { message, body };
}

function keepsSession(error: string): boolean {
  return error === "step_up_required" || error === "mfa_token_invalid" || error === "invalid code";
}

async function fetchJSON<T>(path: string, init?: RequestInit, stepUpRetried = false): Promise<T> {
  const headers = new Headers(init?.headers);
  const token = getToken();
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }
  if (!headers.has("X-DataSafe-Channel")) {
    headers.set("X-DataSafe-Channel", "console");
  }
  const res = await fetch(`${API_BASE}${path}`, { ...init, headers });
  if (res.status === 401) {
    const { message, body } = await readAPIError(res);
    const code = typeof body?.error === "string" ? body.error : "";
    if (code === "step_up_required" && !stepUpRetried) {
      const mfa = await requestStepUp({
        action: String(body?.action ?? ""),
        target: String(body?.target ?? ""),
      });
      const retryHeaders = new Headers(init?.headers);
      retryHeaders.set("X-DataSafe-MFA-Token", mfa);
      return fetchJSON<T>(path, { ...init, headers: retryHeaders }, true);
    }
    if (keepsSession(code)) {
      throw new ApiError(message, 401, body);
    }
    clearToken();
    window.dispatchEvent(new Event("datasafe:unauthorized"));
    throw new ApiError("Session expired. Please sign in again.", 401, body);
  }
  if (!res.ok) {
    const { message, body } = await readAPIError(res);
    throw new ApiError(message, res.status, body);
  }
  if (res.status === 204) return {} as T;
  return res.json();
}

async function downloadAuthenticated(path: string, fallbackName: string): Promise<void> {
  const headers = new Headers();
  const token = getToken();
  if (token) headers.set("Authorization", `Bearer ${token}`);
  const res = await fetch(`${API_BASE}${path}`, { headers });
  if (res.status === 401) {
    clearToken();
    window.dispatchEvent(new Event("datasafe:unauthorized"));
    throw new ApiError("Session expired. Please sign in again.", 401);
  }
  if (!res.ok) {
    const text = await res.text();
    let message = text || res.statusText;
    try {
      const json = JSON.parse(text) as { error?: string };
      if (json.error) message = json.error;
    } catch {
      /* raw */
    }
    throw new ApiError(message, res.status);
  }
  const blob = await res.blob();
  const cd = res.headers.get("Content-Disposition") ?? "";
  const match = /filename="?([^";]+)"?/i.exec(cd);
  const name = match?.[1] ?? fallbackName;
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

export async function login(username: string, password: string): Promise<{
  mfa_required?: boolean;
  mfa_token?: string;
  mfa_setup_required?: boolean;
  webauthn_required?: boolean;
  webauthn_available?: boolean;
}> {
  const res = await fetch(`${API_BASE}/admin/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ username, password }),
  });
  const text = await res.text();
  let data: Record<string, unknown> = {};
  try {
    data = JSON.parse(text);
  } catch {
    /* */
  }
  if (!res.ok) {
    throw new ApiError((data.error as string) || text || "Login failed", res.status);
  }
  if (data.mfa_required) {
    return {
      mfa_required: true,
      mfa_token: data.mfa_token as string,
      webauthn_required: data.webauthn_required === true,
      webauthn_available: data.webauthn_available === true,
    };
  }
  setSession(data.token as string, (data.role as UserRole) ?? "administrator", data.username as string);
  if (data.mfa_setup_required) {
    localStorage.setItem("datasafe_mfa_setup_required", "1");
  } else {
    localStorage.removeItem("datasafe_mfa_setup_required");
  }
  try {
    await refreshSessionFromMe();
  } catch {
    /* profile enrichment optional */
  }
  return {};
}

export async function exchangeOidcCode(exchangeCode: string): Promise<{ token: string; auth_source?: string }> {
  const res = await fetch(`${API_BASE}/auth/oidc/exchange`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ exchange_code: exchangeCode }),
  });
  const text = await res.text();
  let data: Record<string, unknown> = {};
  try {
    data = JSON.parse(text);
  } catch {
    /* */
  }
  if (!res.ok) {
    throw new ApiError((data.error as string) || text || "OIDC exchange failed", res.status);
  }
  return { token: data.token as string, auth_source: data.auth_source as string | undefined };
}

export async function loginMFA(mfaToken: string, code: string): Promise<void> {
  const res = await fetch(`${API_BASE}/mfa/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ mfa_token: mfaToken, totp_code: code }),
  });
  if (!res.ok) {
    const text = await res.text();
    let message = text || "MFA login failed";
    try {
      const json = JSON.parse(text);
      if (json.error) message = json.error;
    } catch {
      /* */
    }
    throw new ApiError(message, res.status);
  }
  const data = await res.json();
  setSession(data.token, data.role ?? "administrator", data.username);
  try {
    await refreshSessionFromMe();
  } catch {
    /* profile enrichment optional */
  }
}

export async function loginWebAuthnBegin(mfaToken: string): Promise<Record<string, unknown>> {
  const res = await fetch(`${API_BASE}/auth/mfa/webauthn/begin`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ mfa_token: mfaToken }),
  });
  const text = await res.text();
  let data: Record<string, unknown> = {};
  try {
    data = JSON.parse(text) as Record<string, unknown>;
  } catch {
    /* */
  }
  if (!res.ok) {
    throw new ApiError((data.error as string) || text || "WebAuthn login failed", res.status, data);
  }
  return data;
}

export async function loginWebAuthnFinish(mfaToken: string, credential: unknown): Promise<void> {
  const res = await fetch(`${API_BASE}/auth/mfa/webauthn/finish`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-DataSafe-MFA-Token": mfaToken,
    },
    body: JSON.stringify(credential),
  });
  const text = await res.text();
  let data: Record<string, unknown> = {};
  try {
    data = JSON.parse(text) as Record<string, unknown>;
  } catch {
    /* */
  }
  if (!res.ok) {
    throw new ApiError((data.error as string) || text || "WebAuthn login failed", res.status, data);
  }
  setSession(data.token as string, (data.role as UserRole) ?? "administrator", data.username as string);
  try {
    await refreshSessionFromMe();
  } catch {
    /* profile enrichment optional */
  }
}

export async function logout(): Promise<{ oidc_logout_url?: string }> {
  try {
    const res = await fetch(`${API_BASE}/admin/logout`, {
      method: "POST",
      headers: {
        Authorization: getToken() ? `Bearer ${getToken()}` : "",
      },
    });
    if (res.status === 401) {
      clearToken();
      return {};
    }
    if (res.status === 204) {
      clearToken();
      return {};
    }
    if (!res.ok) {
      clearToken();
      return {};
    }
    const data = (await res.json()) as { oidc_logout_url?: string };
    clearToken();
    return data;
  } catch {
    clearToken();
    return {};
  }
}

export const api = {
  health: () => fetchJSON<{ status: string; version: string; commit: string }>("/health"),

  listBuckets: (filter?: "owned" | "shared" | "tenant" | "all") => {
    const q = filter && filter !== "all" ? `?filter=${encodeURIComponent(filter)}` : "";
    return fetchJSON<{ buckets: Bucket[] }>(`/buckets${q}`);
  },
  createBucket: (name: string, opts?: { visibility?: string }) =>
    fetchJSON<{ bucket: string; visibility?: string }>(`/buckets/${encodeURIComponent(name)}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ visibility: opts?.visibility ?? "private" }),
    }),
  deleteBucket: (name: string) =>
    fetchJSON<void>(`/buckets/${encodeURIComponent(name)}`, { method: "DELETE" }),

  listObjects: (bucket: string, prefix?: string, delimiter?: string, opts?: { startAfter?: string; maxKeys?: number }) => {
    const q = new URLSearchParams();
    if (prefix) q.set("prefix", prefix);
    if (delimiter) q.set("delimiter", delimiter);
    if (opts?.startAfter) q.set("start_after", opts.startAfter);
    if (opts?.maxKeys) q.set("max_keys", String(opts.maxKeys));
    const qs = q.toString();
    return fetchJSON<{
      objects: ObjectRow[];
      folders?: string[];
      truncated?: boolean;
      next_marker?: string;
    }>(`/buckets/${encodeURIComponent(bucket)}/objects${qs ? `?${qs}` : ""}`);
  },

  listVersions: (bucket: string, prefix?: string) => {
    const q = prefix ? `?prefix=${encodeURIComponent(prefix)}` : "";
    return fetchJSON<{ versions: ObjectRow[] }>(
      `/buckets/${encodeURIComponent(bucket)}/versions${q}`
    );
  },

  getBucketSettings: (bucket: string) =>
    fetchJSON<BucketSettings>(`/buckets/${encodeURIComponent(bucket)}/settings`),

  scrubStatus: () => fetchJSON<ScrubStatus>("/scrub/status"),
  scrubRun: (bucket?: string) =>
    fetchJSON<ScrubStatus>("/scrub/run", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(bucket ? { bucket } : {}),
    }),
  verifyBucket: (bucket: string) =>
    fetchJSON<SignedVerificationReport>(`/buckets/${encodeURIComponent(bucket)}/verify`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({}),
    }),
  downloadVerifyReport: async (bucket: string) => {
    const token = getToken();
    const headers = new Headers();
    if (token) headers.set("Authorization", `Bearer ${token}`);
    headers.set("X-DataSafe-Channel", "console");
    const res = await fetch(
      `${API_BASE}/buckets/${encodeURIComponent(bucket)}/verify/report?download=1`,
      { headers },
    );
    if (!res.ok) {
      const { message } = await readAPIError(res);
      throw new ApiError(message, res.status);
    }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${bucket}-verification.json`;
    a.click();
    URL.revokeObjectURL(url);
  },

  createFolder: (bucket: string, name: string) =>
    fetchJSON<{ object: ObjectRow }>(`/buckets/${encodeURIComponent(bucket)}/folders`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    }),

  deleteFolder: (bucket: string, prefix: string, recursive: boolean) =>
    fetchJSON<{ deleted: number }>(`/buckets/${encodeURIComponent(bucket)}/folders`, {
      method: "DELETE",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ prefix, recursive }),
    }),

  bulkDeleteObjects: (bucket: string, keys: string[]) =>
    fetchJSON<{ deleted: number; errors: string[] }>(
      `/buckets/${encodeURIComponent(bucket)}/bulk-delete`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ keys }),
      }
    ),

  objectAction: (
    bucket: string,
    body: {
      action: "restore" | "copy" | "move" | "rename";
      key: string;
      dest_key?: string;
      dest_bucket?: string;
      version_id?: string;
    }
  ) =>
    fetchJSON<{ object: ObjectRow }>(`/buckets/${encodeURIComponent(bucket)}/object-actions`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),

  getObjectMeta: (bucket: string, key: string, versionId?: string) => {
    const q = new URLSearchParams({ key });
    if (versionId) q.set("versionId", versionId);
    return fetchJSON<{ object: ObjectRow }>(
      `/buckets/${encodeURIComponent(bucket)}/object-meta?${q}`
    );
  },

  downloadObjectUrl: (bucket: string, key: string, versionId?: string) => {
    const q = versionId ? `?versionId=${encodeURIComponent(versionId)}` : "";
    return `${API_BASE}/buckets/${encodeURIComponent(bucket)}/objects/${encodeURIComponent(key)}${q}`;
  },

  downloadObject: async (bucket: string, key: string, versionId?: string) => {
    const token = getToken();
    const q = versionId ? `?versionId=${encodeURIComponent(versionId)}` : "";
    const res = await fetch(
      `${API_BASE}/buckets/${encodeURIComponent(bucket)}/objects/${encodeURIComponent(key)}${q}`,
      { headers: token ? { Authorization: `Bearer ${token}` } : {} }
    );
    if (!res.ok) {
      const text = await res.text();
      let message = text || res.statusText;
      try {
        const json = JSON.parse(text) as { error?: string };
        if (json.error) message = json.error;
      } catch {
        /* raw body */
      }
      throw new ApiError(message, res.status);
    }
    return res.blob();
  },

  presign: (body: {
    method?: string;
    bucket: string;
    key: string;
    expires_seconds: number;
    endpoint?: string;
  }) =>
    fetchJSON<{ url: string }>("/presign", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),

  putLifecycle: (bucket: string, rules: LifecycleRule[]) =>
    fetchJSON<{ ok: boolean }>(`/buckets/${encodeURIComponent(bucket)}/lifecycle`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ rules }),
    }),

  uploadObject: async (bucket: string, key: string, file: File, onProgress?: (pct: number) => void) => {
    const token = getToken();
    const headers: Record<string, string> = {
      "Content-Type": file.type || "application/octet-stream",
    };
    if (token) headers.Authorization = `Bearer ${token}`;

    return new Promise<ObjectRow>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open("PUT", `${API_BASE}/buckets/${encodeURIComponent(bucket)}/objects/${encodeURIComponent(key)}`);
      Object.entries(headers).forEach(([k, v]) => xhr.setRequestHeader(k, v));
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable && onProgress) {
          onProgress(Math.round((e.loaded / e.total) * 100));
        }
      };
      xhr.onload = () => {
        if (xhr.status === 401) {
          clearToken();
          window.dispatchEvent(new Event("datasafe:unauthorized"));
          reject(new ApiError("Session expired.", 401));
          return;
        }
        if (xhr.status >= 200 && xhr.status < 300) {
          try {
            const data = JSON.parse(xhr.responseText);
            resolve(data.object ?? { key, size: file.size, etag: "", last_modified: new Date().toISOString() });
          } catch {
            resolve({ key, size: file.size, etag: "", last_modified: new Date().toISOString() });
          }
          return;
        }
        let message = xhr.responseText || "Upload failed";
        try {
          const json = JSON.parse(xhr.responseText) as { message?: string; error?: string };
          message = json.message || json.error || message;
        } catch {
          /* raw body */
        }
        reject(new ApiError(message, xhr.status));
      };
      xhr.onerror = () => reject(new ApiError("Upload failed", 0));
      xhr.send(file);
    });
  },

  deleteObject: (bucket: string, key: string, options?: { schedule?: "1d" | "1w" | "1m"; versionId?: string }) => {
    const q = new URLSearchParams();
    if (options?.schedule) q.set("schedule", options.schedule);
    if (options?.versionId) q.set("versionId", options.versionId);
    const qs = q.toString();
    return fetchJSON<void | { scheduled_delete_at: string }>(
      `/buckets/${encodeURIComponent(bucket)}/objects/${encodeURIComponent(key)}${qs ? `?${qs}` : ""}`,
      { method: "DELETE" }
    );
  },

  listKeys: () => fetchJSON<{ keys: AccessKey[] }>("/keys"),
  createKey: (label: string) =>
    fetchJSON<CreatedKey>("/keys", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ label }),
    }),
  deleteKey: (accessKey: string) =>
    fetchJSON<void>(`/keys/${encodeURIComponent(accessKey)}`, { method: "DELETE" }),

  getPolicy: (bucket: string) =>
    fetchJSON<{ policy: string }>(`/buckets/${encodeURIComponent(bucket)}/policy`),
  putPolicy: (bucket: string, policy: string) =>
    fetchJSON<{ ok: boolean }>(`/buckets/${encodeURIComponent(bucket)}/policy`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ policy }),
    }),

  getLifecycle: (bucket: string) =>
    fetchJSON<{ rules: unknown[] }>(`/buckets/${encodeURIComponent(bucket)}/lifecycle`),

  me: () =>
    fetchJSON<{
      username: string;
      role: UserRole;
      user_id: string;
      email?: string;
      status?: string;
      tenant_id?: string;
      tenant_memberships?: TenantMembership[];
      is_tenant_admin?: boolean;
      auth_source?: string;
    }>("/me"),

  listActivity: (params?: {
    period?: string;
    user?: string;
    action?: string;
    bucket?: string;
    ip?: string;
    search?: string;
    offset?: number;
    limit?: number;
  }) => {
    const q = new URLSearchParams();
    if (params?.period) q.set("period", params.period);
    if (params?.user) q.set("user", params.user);
    if (params?.action) q.set("action", params.action);
    if (params?.bucket) q.set("bucket", params.bucket);
    if (params?.ip) q.set("ip", params.ip);
    if (params?.search) q.set("search", params.search);
    if (params?.offset != null) q.set("offset", String(params.offset));
    if (params?.limit != null) q.set("limit", String(params.limit));
    const qs = q.toString();
    return fetchJSON<{ events: ActivityEvent[]; total: number }>(
      `/activity${qs ? `?${qs}` : ""}`
    );
  },

  exportActivity: async (params?: {
    period?: string;
    user?: string;
    action?: string;
    bucket?: string;
    ip?: string;
    search?: string;
    format?: "csv" | "json";
  }) => {
    const q = new URLSearchParams();
    if (params?.period) q.set("period", params.period);
    if (params?.user) q.set("user", params.user);
    if (params?.action) q.set("action", params.action);
    if (params?.bucket) q.set("bucket", params.bucket);
    if (params?.ip) q.set("ip", params.ip);
    if (params?.search) q.set("search", params.search);
    q.set("format", params?.format ?? "csv");
    const qs = q.toString();
    await downloadAuthenticated(`/activity/export?${qs}`, `activity-export.${params?.format ?? "csv"}`);
  },

  auditStatus: () => fetchJSON<AuditStatus>("/audit/status"),
  auditVerify: async (): Promise<AuditVerifyResult> => {
    const headers = new Headers({ "X-DataSafe-Channel": "console" });
    const token = getToken();
    if (token) headers.set("Authorization", `Bearer ${token}`);
    const res = await fetch(`${API_BASE}/audit/verify`, { headers });
    const text = await res.text();
    let body: AuditVerifyResult | Record<string, unknown> = {};
    try {
      body = text ? (JSON.parse(text) as AuditVerifyResult) : {};
    } catch {
      throw new ApiError(text || res.statusText, res.status);
    }
    if (res.status === 409) {
      return body as AuditVerifyResult;
    }
    if (!res.ok) {
      const message = typeof (body as { error?: string }).error === "string"
        ? (body as { error: string }).error
        : text || res.statusText;
      throw new ApiError(message, res.status, body as Record<string, unknown>);
    }
    return body as AuditVerifyResult;
  },
  auditCheckpoint: () =>
    fetchJSON<AuditCheckpoint & { ok?: boolean }>("/audit/checkpoint", { method: "POST" }),
  downloadEvidencePack: async (body?: { bucket?: string; prefix?: string; period?: string }) => {
    const headers = new Headers({ "Content-Type": "application/json" });
    const token = getToken();
    if (token) headers.set("Authorization", `Bearer ${token}`);
    const res = await fetch(`${API_BASE}/evidence-pack`, {
      method: "POST",
      headers,
      body: JSON.stringify(body ?? { period: "all" }),
    });
    if (!res.ok) {
      const text = await res.text();
      throw new ApiError(text || res.statusText, res.status);
    }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `evidence-pack-${new Date().toISOString().replace(/[:.]/g, "")}.zip`;
    a.click();
    URL.revokeObjectURL(url);
  },
  getSIEMSettings: () => fetchJSON<SIEMSettings>("/siem/settings"),
  putSIEMSettings: (body: SIEMSettings) =>
    fetchJSON<{ ok: boolean }>("/siem/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  testSIEM: () => fetchJSON<{ ok: boolean }>("/siem/test", { method: "POST" }),

  listInventoryJobs: (limit?: number) => {
    const q = limit != null ? `?limit=${encodeURIComponent(String(limit))}` : "";
    return fetchJSON<{
      jobs: Array<{
        id: string;
        bucket: string;
        status: string;
        error?: string;
        object_count?: number;
        created_at?: string;
      }>;
      limit: number;
    }>(`/inventory/jobs${q}`);
  },

  createInventoryJob: (body: {
    bucket: string;
    prefix?: string;
    format?: string;
    schedule?: string;
    dest_bucket?: string;
    dest_key?: string;
  }) =>
    fetchJSON<{
      id: string;
      bucket: string;
      prefix?: string;
      format: string;
      status: string;
      error?: string;
      object_count?: number;
      truncated?: boolean;
      dest_bucket?: string;
      dest_key?: string;
    }>("/inventory/jobs", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),

  downloadInventoryJob: async (id: string, filename?: string) => {
    await downloadAuthenticated(
      `/inventory/jobs/${encodeURIComponent(id)}/download`,
      filename ?? `inventory-${id}.csv`
    );
  },

  listBucketInventory: (bucket: string) =>
    fetchJSON<{
      configurations: Array<{
        id: string;
        enabled: boolean;
        dest_bucket: string;
        dest_prefix?: string;
        dest_format: string;
        schedule: string;
        filter_prefix?: string;
        last_run_at?: string;
      }>;
    }>(`/buckets/${encodeURIComponent(bucket)}/inventory`),

  putBucketInventory: (
    bucket: string,
    body: {
      id: string;
      dest_bucket: string;
      dest_prefix?: string;
      dest_format?: string;
      schedule?: string;
      filter_prefix?: string;
    }
  ) =>
    fetchJSON(`/buckets/${encodeURIComponent(bucket)}/inventory`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),

  deleteBucketInventory: (bucket: string, id: string) =>
    fetchJSON(`/buckets/${encodeURIComponent(bucket)}/inventory/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),

  selectObject: (
    bucket: string,
    body: { key: string; sql: string; format?: string; json_type?: string; file_header_info?: string }
  ) =>
    fetchJSON<{
      records: string;
      bytes_scanned: number;
      bytes_processed: number;
      bytes_returned: number;
    }>(`/buckets/${encodeURIComponent(bucket)}/select`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),

  getUsage: () => fetchJSON<UsageResponse>("/usage"),

  listUsers: () => fetchJSON<{ users: ConsoleUser[] }>("/users"),
  createUser: (body: {
    username: string;
    email: string;
    password: string;
    role: UserRole;
    status?: string;
  }) =>
    fetchJSON<{ user_id: string }>("/users", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  updateUser: (
    id: string,
    body: {
      email?: string;
      role?: UserRole;
      status?: string;
      max_size_bytes?: number;
      max_objects?: number;
    }
  ) =>
    fetchJSON<{ ok: boolean }>(`/users/${encodeURIComponent(id)}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteUser: (id: string) =>
    fetchJSON<void>(`/users/${encodeURIComponent(id)}`, { method: "DELETE" }),
  resetPassword: (id: string, password: string) =>
    fetchJSON<{ ok: boolean }>(`/users/${encodeURIComponent(id)}/reset-password`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ password }),
    }),
  resetMFA: (id: string, reason: string) =>
    fetchJSON<{ ok: boolean }>(`/users/${encodeURIComponent(id)}/mfa/reset`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ reason }),
    }),
  getMFAPolicy: () => fetchJSON<MFAPolicyView>("/settings/mfa-policy"),
  putMFAPolicy: (policy: MFASettings) =>
    fetchJSON<{ policy: MFASettings }>("/settings/mfa-policy", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(policy),
    }),
  stepUp: (action: string, target: string, code: string) =>
    fetchJSON<{ token: string; expires_at: string; action: string; target: string }>("/auth/step-up", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action, target, totp_code: code }),
    }),
  stepUpWebAuthnBegin: (action: string, target: string) =>
    fetchJSON<Record<string, unknown>>("/auth/step-up/webauthn/begin", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action, target }),
    }),
  stepUpWebAuthnFinish: (credential: unknown) =>
    fetchJSON<{ token: string; expires_at: string; action: string; target: string }>(
      "/auth/step-up/webauthn/finish",
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(credential),
      },
    ),

  listBucketSettings: () => fetchJSON<{ buckets: BucketSettings[] }>("/settings/buckets"),
  updateBucketSettings: (name: string, body: Partial<BucketSettings>) =>
    fetchJSON<{ ok: boolean }>(`/settings/buckets/${encodeURIComponent(name)}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  batchUpdateBucketSettings: async (
    updates: { name: string; body: Partial<BucketSettings> }[]
  ): Promise<{ ok: number; failed: { name: string; error: string }[] }> => {
    const results = await Promise.allSettled(
      updates.map(({ name, body }) =>
        fetchJSON<{ ok: boolean }>(`/settings/buckets/${encodeURIComponent(name)}`, {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        })
      )
    );
    let ok = 0;
    const failed: { name: string; error: string }[] = [];
    results.forEach((result, i) => {
      if (result.status === "fulfilled") {
        ok += 1;
      } else {
        const err = result.reason;
        failed.push({
          name: updates[i].name,
          error: err instanceof Error ? err.message : String(err),
        });
      }
    });
    return { ok, failed };
  },

  getSystemConfig: () => fetchJSON<SystemConfig>("/settings/system"),
  updateSystemConfig: (body: Partial<SystemConfig>) =>
    fetchJSON<{ ok: boolean }>("/settings/system", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),

  getSetupStatus: () => fetchJSON<SetupStatus>("/setup/status"),
  testSetupS3: (body: ExternalS3Config) =>
    fetchJSON<{ ok: boolean; message: string }>("/setup/s3/test", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  saveSetupS3: (body: ExternalS3Config) =>
    fetchJSON<{ initial_setup_completed: boolean; needs_setup: boolean }>("/setup/s3/save", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  completeSetup: () =>
    fetchJSON<{ initial_setup_completed: boolean; needs_setup: boolean }>("/setup/complete", {
      method: "POST",
    }),

  listTrash: (bucket?: string) => {
    const q = bucket ? `?bucket=${encodeURIComponent(bucket)}` : "";
    return fetchJSON<{ items: TrashItem[] }>(`/trash${q}`);
  },
  restoreTrash: (id: string) =>
    fetchJSON<{ object: ObjectRow }>(`/trash/${encodeURIComponent(id)}/restore`, { method: "POST" }),
  purgeTrash: (id: string) =>
    fetchJSON<void>(`/trash/${encodeURIComponent(id)}`, { method: "DELETE" }),

  listAPITokens: () => fetchJSON<{ tokens: APIToken[] }>("/tokens"),
  createAPIToken: (body: { name: string; expires_days?: number; scopes?: string[] }) =>
    fetchJSON<{ id: string; name: string; token: string; scopes: string[]; expires_at: string }>("/tokens", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteAPIToken: (id: string) =>
    fetchJSON<void>(`/tokens/${encodeURIComponent(id)}`, { method: "DELETE" }),

  eventDelivery: () =>
    fetchJSON<{
      queue_depth: number;
      sinks: {
        name: string;
        status: "connected" | "degraded" | "disabled" | string;
        last_error: string;
        queue_depth: number;
        delivered: number;
        failed: number;
      }[];
    }>("/events/delivery"),
  sendTestEvent: () =>
    fetchJSON<{ event_id: string }>("/events/test", { method: "POST" }),

  listWebhooks: () => fetchJSON<{ webhooks: Webhook[] }>("/webhooks"),
  createWebhook: (body: { name?: string; url: string; events?: string[]; headers?: Record<string, string>; enabled?: boolean }) =>
    fetchJSON<{ webhook: Webhook }>("/webhooks", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  updateWebhook: (id: string, body: Partial<Webhook>) =>
    fetchJSON<{ webhook: Webhook }>(`/webhooks/${encodeURIComponent(id)}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteWebhook: (id: string) =>
    fetchJSON<void>(`/webhooks/${encodeURIComponent(id)}`, { method: "DELETE" }),
  webhookTemplates: () =>
    fetchJSON<{ templates: { name: string; url: string }[] }>("/webhooks/templates"),
  listWebhookDeliveries: (id: string, limit?: number) => {
    const q = limit ? `?limit=${limit}` : "";
    return fetchJSON<{ deliveries: WebhookDelivery[] }>(`/webhooks/${encodeURIComponent(id)}/deliveries${q}`);
  },
  retryWebhookDelivery: (webhookId: string, deliveryId: string) =>
    fetchJSON<{ ok: boolean }>(
      `/webhooks/${encodeURIComponent(webhookId)}/deliveries/${encodeURIComponent(deliveryId)}/retry`,
      { method: "POST" }
    ),

  search: (q: string, offset?: number, limit?: number) => {
    const params = new URLSearchParams({ q });
    if (offset != null) params.set("offset", String(offset));
    if (limit != null) params.set("limit", String(limit));
    return fetchJSON<{ results: SearchResult[]; total: number; offset: number; limit: number }>(
      `/search?${params}`
    );
  },

  listFavorites: () => fetchJSON<{ favorites: Favorite[] }>("/favorites"),
  createFavorite: (body: { type?: string; bucket: string; prefix?: string }) =>
    fetchJSON<{ favorite: Favorite }>("/favorites", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteFavorite: (id: string) =>
    fetchJSON<void>(`/favorites/${encodeURIComponent(id)}`, { method: "DELETE" }),

  getBucketTags: (bucket: string) =>
    fetchJSON<{ tags: Record<string, string> }>(`/buckets/${encodeURIComponent(bucket)}/tags`),
  putBucketTags: (bucket: string, tags: Record<string, string>) =>
    fetchJSON<{ tags: Record<string, string> }>(`/buckets/${encodeURIComponent(bucket)}/tags`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ tags }),
    }),
  getObjectTags: (bucket: string, key: string, versionId?: string) => {
    const q = new URLSearchParams({ key });
    if (versionId) q.set("versionId", versionId);
    return fetchJSON<{ tags: Record<string, string> }>(
      `/buckets/${encodeURIComponent(bucket)}/object-tags?${q}`
    );
  },
  putObjectTags: (bucket: string, key: string, tags: Record<string, string>, versionId?: string) => {
    const q = new URLSearchParams({ key });
    if (versionId) q.set("versionId", versionId);
    return fetchJSON<{ tags: Record<string, string> }>(
      `/buckets/${encodeURIComponent(bucket)}/object-tags?${q}`,
      { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ tags }) }
    );
  },
  putObjectMeta: (
    bucket: string,
    key: string,
    body: { metadata?: Record<string, string>; content_type?: string; tags?: Record<string, string> },
    versionId?: string
  ) => {
    const q = new URLSearchParams({ key });
    if (versionId) q.set("versionId", versionId);
    return fetchJSON<{ object: ObjectRow }>(
      `/buckets/${encodeURIComponent(bucket)}/object-meta?${q}`,
      { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }
    );
  },

  initiateMultipart: (bucket: string, key: string, contentType?: string) =>
    fetchJSON<{ upload_id: string; bucket: string; key: string }>(
      `/buckets/${encodeURIComponent(bucket)}/multipart`,
      { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ key, content_type: contentType }) }
    ),
  uploadMultipartPart: async (
    bucket: string,
    uploadId: string,
    partNumber: number,
    blob: Blob,
    onProgress?: (loaded: number) => void
  ) => {
    const token = getToken();
    return new Promise<{ etag: string; part_number: number }>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open(
        "PUT",
        `${API_BASE}/buckets/${encodeURIComponent(bucket)}/multipart/${encodeURIComponent(uploadId)}/parts/${partNumber}`
      );
      if (token) xhr.setRequestHeader("Authorization", `Bearer ${token}`);
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable && onProgress) onProgress(e.loaded);
      };
      xhr.onload = () => {
        if (xhr.status >= 200 && xhr.status < 300) {
          try {
            resolve(JSON.parse(xhr.responseText));
          } catch {
            reject(new ApiError("Invalid response", xhr.status));
          }
        } else {
          reject(new ApiError(xhr.responseText || "Part upload failed", xhr.status));
        }
      };
      xhr.onerror = () => reject(new ApiError("Part upload failed", 0));
      xhr.send(blob);
    });
  },
  completeMultipart: (
    bucket: string,
    uploadId: string,
    parts: { part_number: number; etag: string }[]
  ) =>
    fetchJSON<{ object: ObjectRow }>(
      `/buckets/${encodeURIComponent(bucket)}/multipart/${encodeURIComponent(uploadId)}/complete`,
      { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ parts }) }
    ),
  abortMultipart: (bucket: string, uploadId: string) =>
    fetchJSON<void>(`/buckets/${encodeURIComponent(bucket)}/multipart/${encodeURIComponent(uploadId)}`, {
      method: "DELETE",
    }),

  getOIDCConfig: async () => {
    const res = await fetch(`${API_BASE}/auth/oidc/config`, {
      headers: { "X-DataSafe-Channel": "console" },
    });
    if (!res.ok) {
      const text = await res.text();
      throw new ApiError(text || res.statusText, res.status);
    }
    const data = (await res.json()) as {
      enabled?: boolean | string;
      issuer?: string;
      issuer_reachable?: boolean;
      issuer_error?: string;
    };
    const enabled = data.enabled === true || data.enabled === "true" || data.enabled === "1";
    return { ...data, enabled };
  },
  getLoginOptions: () =>
    fetchJSON<{
      local_login_enabled: boolean;
    }>("/auth/login-options"),
  exchangeOidcCode: (exchangeCode: string) => exchangeOidcCode(exchangeCode),
  testLDAP: (body: LDAPConfig) =>
    fetchJSON<{ ok: boolean; message?: string; error?: string }>("/settings/ldap/test", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  syncLDAP: () =>
    fetchJSON<{ synced: number; created?: number; updated?: number; suspended?: number; total_found: number }>(
      "/settings/ldap/sync",
      { method: "POST" },
    ),
  getSecurityStatus: () => fetchJSON<SecurityStatus>("/settings/security-status"),
  getKMSSettings: () => fetchJSON<KMSSettings>("/kms/settings"),
  putKMSSettings: (body: {
    addr?: string;
    namespace?: string;
    transit_mount?: string;
    ca_cert?: string;
    auth?: string;
    role_id?: string;
    secret_id?: string;
    token?: string;
  }) =>
    fetchJSON<KMSSettings>("/kms/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  testKMS: (body: {
    addr?: string;
    namespace?: string;
    transit_mount?: string;
    ca_cert?: string;
    auth?: string;
    role_id?: string;
    secret_id?: string;
    token?: string;
  }) =>
    fetchJSON<{ ok: boolean; error?: string; message?: string }>("/kms/test", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  getKMSNodes: () => fetchJSON<{ nodes: KMSNodeStatus[] }>("/kms/nodes"),
  getGlobalSharing: () => fetchJSON<SharingView>("/settings/sharing"),
  putGlobalSharing: (body: SharingPolicy) =>
    fetchJSON<SharingView>("/settings/sharing", { method: "PUT", body: JSON.stringify(body) }),
  getTenantSharing: (id: string) => fetchJSON<SharingView>(`/tenants/${encodeURIComponent(id)}/sharing`),
  putTenantSharing: (id: string, body: SharingPolicy) =>
    fetchJSON<SharingView>(`/tenants/${encodeURIComponent(id)}/sharing`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  getBucketEncryption: (bucket: string) =>
    fetchJSON<BucketEncryption>(`/buckets/${encodeURIComponent(bucket)}/encryption`),
  putBucketEncryption: (
    bucket: string,
    body: { enabled: boolean; provider?: string; key_id?: string }
  ) =>
    fetchJSON<BucketEncryption>(`/buckets/${encodeURIComponent(bucket)}/encryption`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  rotateKMSKey: (id: string) =>
    fetchJSON<{ id: string; key_version: number; generation: number; status: string }>(
      `/kms/keys/${encodeURIComponent(id)}/rotate`,
      { method: "POST" }
    ),
  startEncryptExisting: (bucket: string) =>
    fetchJSON<KMSJob>(`/buckets/${encodeURIComponent(bucket)}/encryption/rewrap`, { method: "POST" }),
  destroyBucketKey: (bucket: string, confirm: string) =>
    fetchJSON<KMSJob>(`/buckets/${encodeURIComponent(bucket)}/encryption/destroy`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ confirm }),
    }),
  getKMSJob: (id: string) => fetchJSON<KMSJob>(`/kms/jobs/${encodeURIComponent(id)}`),
  getKMSJobReport: (id: string) => fetchJSON<KMSJob>(`/kms/jobs/${encodeURIComponent(id)}/report`),
  getBucketSharing: (bucket: string) =>
    fetchJSON<SharingView>(`/buckets/${encodeURIComponent(bucket)}/sharing`),
  putBucketSharing: (bucket: string, body: SharingPolicy) =>
    fetchJSON<SharingView>(`/buckets/${encodeURIComponent(bucket)}/sharing`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  revokeAllShares: (bucket: string) =>
    fetchJSON<{ revoked: number }>(`/buckets/${encodeURIComponent(bucket)}/shares/revoke-all`, {
      method: "POST",
    }),
  mfaEnroll: () =>
    fetchJSON<{ secret: string; otpauth_uri: string; qr_url: string; qr_code: string }>("/mfa/enroll", { method: "POST" }),
  mfaVerify: (code: string) =>
    fetchJSON<{ ok: boolean; recovery_codes: string[] }>("/mfa/verify-enroll", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code }),
    }),
  mfaDisable: (password: string, code: string) =>
    fetchJSON<{ ok: boolean }>("/mfa/disable", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ password, code }),
    }),
  webauthnRegisterBegin: () =>
    fetchJSON<PublicKeyCredentialCreationOptionsJSON>("/me/mfa/webauthn/register/begin", { method: "POST" }),
  webauthnRegisterFinish: (credential: unknown) =>
    fetchJSON<{ ok: boolean; passkeys: number }>("/me/mfa/webauthn/register/finish", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(credential),
    }),
  setLegalHold: (bucket: string, key: string, hold: boolean, versionId?: string) =>
    fetchJSON<{ ok: boolean }>(`/buckets/${encodeURIComponent(bucket)}/legal-hold`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ key, hold, version_id: versionId }),
    }),
  listTenants: () => fetchJSON<{ tenants: Tenant[] }>("/tenants"),
  createTenant: (name: string) =>
    fetchJSON<{ tenant: Tenant }>("/tenants", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    }),
  deleteTenant: (id: string) => fetchJSON<void>(`/tenants/${encodeURIComponent(id)}`, { method: "DELETE" }),
  listTeams: () => fetchJSON<{ teams: Team[] }>("/teams"),
  createTeam: (name: string) =>
    fetchJSON<{ team: Team }>("/teams", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    }),
  updateTeam: (id: string, name: string) =>
    fetchJSON<{ team: Team }>(`/teams/${encodeURIComponent(id)}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    }),
  deleteTeam: (id: string) => fetchJSON<void>(`/teams/${encodeURIComponent(id)}`, { method: "DELETE" }),
  listTeamMembers: (teamId: string) =>
    fetchJSON<{ members: TeamMember[] }>(`/teams/${encodeURIComponent(teamId)}/members`),
  setTeamMembers: (teamId: string, userIds: string[]) =>
    fetchJSON<{ members: TeamMember[] }>(`/teams/${encodeURIComponent(teamId)}/members`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ user_ids: userIds }),
    }),
  listTenantMembers: (tenantId: string) =>
    fetchJSON<{ members: TenantMember[] }>(`/tenants/${encodeURIComponent(tenantId)}/members`),
  addTenantMember: (tenantId: string, body: { user_id: string; role?: string; group_ids?: string[] }) =>
    fetchJSON<{ member: TenantMember }>(`/tenants/${encodeURIComponent(tenantId)}/members`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  createTenantUser: (
    tenantId: string,
    body: { username: string; password: string; email?: string; role?: TenantRole; group_ids?: string[] }
  ) =>
    fetchJSON<{ user: ConsoleUser; member: TenantMember }>(
      `/tenants/${encodeURIComponent(tenantId)}/users`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      }
    ),
  updateTenantMember: (tenantId: string, userId: string, role: string) =>
    fetchJSON<{ ok: boolean }>(`/tenants/${encodeURIComponent(tenantId)}/members/${encodeURIComponent(userId)}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ role }),
    }),
  removeTenantMember: (tenantId: string, userId: string) =>
    fetchJSON<void>(`/tenants/${encodeURIComponent(tenantId)}/members/${encodeURIComponent(userId)}`, {
      method: "DELETE",
    }),
  listTenantGroups: (tenantId: string) =>
    fetchJSON<{ groups: TenantGroup[] }>(`/tenants/${encodeURIComponent(tenantId)}/groups`),
  listTenantBuckets: (tenantId: string) =>
    fetchJSON<{ buckets: Bucket[]; tenant_id: string }>(`/tenants/${encodeURIComponent(tenantId)}/buckets`),
  getTenantGroup: (tenantId: string, groupId: string) =>
    fetchJSON<{ group: TenantGroup; bucket_keys: string[]; member_ids: string[] }>(
      `/tenants/${encodeURIComponent(tenantId)}/groups/${encodeURIComponent(groupId)}`
    ),
  createTenantGroup: (
    tenantId: string,
    body: { name: string; external_name?: string; description?: string; access_level?: "read" | "read_write" }
  ) =>
    fetchJSON<{ group: TenantGroup }>(`/tenants/${encodeURIComponent(tenantId)}/groups`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  updateTenantGroup: (
    tenantId: string,
    groupId: string,
    body: { name?: string; external_name?: string; description?: string; access_level?: "read" | "read_write" }
  ) =>
    fetchJSON<{ group: TenantGroup }>(
      `/tenants/${encodeURIComponent(tenantId)}/groups/${encodeURIComponent(groupId)}`,
      { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }
    ),
  deleteTenantGroup: (tenantId: string, groupId: string) =>
    fetchJSON<void>(`/tenants/${encodeURIComponent(tenantId)}/groups/${encodeURIComponent(groupId)}`, {
      method: "DELETE",
    }),
  setTenantGroupBuckets: (tenantId: string, groupId: string, bucketKeys: string[]) =>
    fetchJSON<{ ok: boolean; bucket_keys: string[] }>(
      `/tenants/${encodeURIComponent(tenantId)}/groups/${encodeURIComponent(groupId)}/buckets`,
      { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ bucket_keys: bucketKeys }) }
    ),
  setMemberGroups: (tenantId: string, userId: string, groupIds: string[]) =>
    fetchJSON<{ ok: boolean; group_ids: string[] }>(
      `/tenants/${encodeURIComponent(tenantId)}/members/${encodeURIComponent(userId)}/groups`,
      { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ group_ids: groupIds }) }
    ),
  listBucketAccess: (tenantId: string, bucket: string) =>
    fetchJSON<{ grants: BucketAccessGrant[]; prefix_grants?: BucketAccessGrant[]; bucket: string; tenant_id: string }>(
      `/tenants/${encodeURIComponent(tenantId)}/buckets/${encodeURIComponent(bucket)}/access`
    ),
  listBucketAccessByBucket: (bucket: string) =>
    fetchJSON<{ grants: BucketAccessGrant[]; prefix_grants?: BucketAccessGrant[]; bucket: string; tenant_id: string }>(
      `/buckets/${encodeURIComponent(bucket)}/access`
    ),
  putBucketAccess: (
    tenantId: string,
    bucket: string,
    body: {
      grants: { user_id: string; can_read: boolean; can_write: boolean }[];
      prefix_grants?: { user_id: string; prefix: string; can_read: boolean; can_write: boolean }[];
    }
  ) =>
    fetchJSON<{ ok: boolean; grants: number; prefix_grants?: number }>(
      `/tenants/${encodeURIComponent(tenantId)}/buckets/${encodeURIComponent(bucket)}/access`,
      {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      }
    ),
  putBucketAccessByBucket: (
    bucket: string,
    body: {
      grants: { user_id: string; can_read: boolean; can_write: boolean }[];
      prefix_grants?: { user_id: string; prefix: string; can_read: boolean; can_write: boolean }[];
    }
  ) =>
    fetchJSON<{ ok: boolean; grants: number; prefix_grants?: number }>(
      `/buckets/${encodeURIComponent(bucket)}/access`,
      {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      }
    ),
  listNotifications: () =>
    fetchJSON<{ notifications: UserNotification[]; unread: number }>("/notifications"),
  markNotificationRead: (id: string) =>
    fetchJSON<void>(`/notifications/${encodeURIComponent(id)}/read`, { method: "POST" }),
  markAllNotificationsRead: () =>
    fetchJSON<void>("/notifications/read-all", { method: "POST" }),
  listRecent: () => fetchJSON<{ items: RecentItem[] }>("/recent"),
  listShareableUsers: (bucket: string, q?: string) => {
    const params = new URLSearchParams({ bucket });
    if (q?.trim()) params.set("q", q.trim());
    return fetchJSON<{ users: BucketAccessGrant[]; bucket: string }>(
      `/shareable-users?${params.toString()}`
    );
  },
  listSharedLinks: (bucket: string, key?: string) => {
    const q = key ? `?key=${encodeURIComponent(key)}` : "";
    return fetchJSON<{ shares: SharedLink[] }>(`/buckets/${encodeURIComponent(bucket)}/shares${q}`);
  },
  createSharedLink: (bucket: string, body: { key: string; expires_in_sec?: number; max_downloads?: number; password?: string }) =>
    fetchJSON<{ share: SharedLink; url: string }>(`/buckets/${encodeURIComponent(bucket)}/shares`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  revokeSharedLink: (id: string) =>
    fetchJSON<void>(`/shares/${encodeURIComponent(id)}`, { method: "DELETE" }),
  listGatewayConnections: () => fetchJSON<{ connections: GatewayConnection[] }>("/gateway/connections"),
  createGatewayConnection: (body: Partial<GatewayConnection> & { secret_key?: string }) =>
    fetchJSON<{ connection: GatewayConnection }>("/gateway/connections", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteGatewayConnection: (id: string) =>
    fetchJSON<void>(`/gateway/connections/${encodeURIComponent(id)}`, { method: "DELETE" }),
  testGatewayConnection: (id: string) =>
    fetchJSON<{ ok: boolean; message: string; status: string }>(
      `/gateway/connections/${encodeURIComponent(id)}/test`,
      { method: "POST" }
    ),
  listReplicationRules: () => fetchJSON<{ rules: ReplicationRule[] }>("/gateway/replication"),
  createReplicationRule: (body: Partial<ReplicationRule>) =>
    fetchJSON<{ rule: ReplicationRule }>("/gateway/replication", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  updateReplicationRule: (id: string, body: { sync_schedule: string }) =>
    fetchJSON<{ rule: ReplicationRule }>(`/gateway/replication/${encodeURIComponent(id)}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteReplicationRule: (id: string) =>
    fetchJSON<void>(`/gateway/replication/${encodeURIComponent(id)}`, { method: "DELETE" }),
  triggerSyncJob: (ruleId: string) =>
    fetchJSON<{ job: SyncJob }>(`/gateway/replication/${encodeURIComponent(ruleId)}/sync`, { method: "POST" }),
  listSyncJobs: (ruleId?: string) => {
    const q = ruleId ? `?rule_id=${encodeURIComponent(ruleId)}` : "";
    return fetchJSON<{ jobs: SyncJob[] }>(`/gateway/sync-jobs${q}`);
  },
  gatewayHealth: () => fetchJSON<GatewayHealth>("/gateway/health"),
  listReplicationQueue: (status?: string) => {
    const q = status ? `?status=${encodeURIComponent(status)}` : "";
    return fetchJSON<{ tasks: ReplicationTask[] }>(`/gateway/replication/queue${q}`);
  },
  retryFailedReplication: () =>
    fetchJSON<{ retried: number }>("/gateway/replication/retry-failed", { method: "POST" }),
  clearReplicationErrors: () =>
    fetchJSON<{ cleared: boolean }>("/gateway/replication/clear-errors", { method: "POST" }),
  listFederationClusters: (clusterId?: string) => {
    const q = clusterId ? `?cluster_id=${encodeURIComponent(clusterId)}` : "";
    return fetchJSON<{ clusters: FederationCluster[] }>(`/federation/clusters${q}`);
  },
  createFederationCluster: (body: { name: string; endpoint: string; region?: string; cluster_id: string }) =>
    fetchJSON<{ cluster: FederationCluster }>("/federation/clusters", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteFederationCluster: (id: string) =>
    fetchJSON<void>(`/federation/clusters/${encodeURIComponent(id)}`, { method: "DELETE" }),
  testFederationCluster: (id: string) =>
    fetchJSON<{ status: string; detail?: string }>(`/federation/clusters/${encodeURIComponent(id)}/test`, {
      method: "POST",
    }),
  clusterStatus: () =>
    fetchJSON<{
      distributed_mode: boolean;
      erasure_coding_planned: boolean;
      object_backend?: string;
      erasure_degraded?: boolean;
      erasure?: ErasurePoolStatus;
      ha_enabled?: boolean;
      is_leader?: boolean;
      node_id?: string;
      disk_paths: string[];
      nodes: ClusterNode[];
    }>("/cluster/status"),
  erasureStatus: () =>
    fetchJSON<{ enabled: boolean; pool?: ErasurePoolStatus }>("/erasure/status"),
  erasureHeal: () => fetchJSON<{ healed_bytes: number }>("/erasure/heal", { method: "POST" }),
  erasureRebalance: () => fetchJSON<{ moved: number }>("/erasure/rebalance", { method: "POST" }),
  listTrustedClusters: () => fetchJSON<{ clusters: TrustedCluster[] }>("/clusters"),
  getTrustedCluster: (id: string) =>
    fetchJSON<{ cluster: TrustedCluster; certificates: ClusterCertificate[] }>(
      `/clusters/${encodeURIComponent(id)}`,
    ),
  createClusterPairingCode: () =>
    fetchJSON<{ token: string; expires_at: string; qr_payload: string }>("/clusters/pairing-codes", {
      method: "POST",
    }),
  joinTrustedCluster: (body: { initiator_url: string; token: string; name?: string }) =>
    fetchJSON<{ cluster: TrustedCluster }>("/clusters/pair/join", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  revokeTrustedCluster: (id: string) =>
    fetchJSON<{ ok: boolean; status: string }>(`/clusters/${encodeURIComponent(id)}/revoke`, {
      method: "POST",
    }),
  listClusterReplicationRules: (clusterId: string) =>
    fetchJSON<{ rules: SiteReplicationRule[]; status: SiteReplicationStatus }>(
      `/clusters/${encodeURIComponent(clusterId)}/replication-rules`,
    ),
  createClusterReplicationRule: (
    clusterId: string,
    body: { source_bucket: string; dest_bucket: string; direction?: string; enabled?: boolean },
  ) =>
    fetchJSON<{ rule: SiteReplicationRule }>(`/clusters/${encodeURIComponent(clusterId)}/replication-rules`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteClusterReplicationRule: (clusterId: string, ruleId: string) =>
    fetchJSON<{ deleted: string }>(
      `/clusters/${encodeURIComponent(clusterId)}/replication-rules/${encodeURIComponent(ruleId)}`,
      { method: "DELETE" },
    ),
  listSiteReplicationPeers: () => fetchJSON<{ peers: SiteReplicationPeer[] }>("/site-replication/peers"),
  createSiteReplicationPeer: (body: Partial<SiteReplicationPeer>) =>
    fetchJSON<{ peer: SiteReplicationPeer }>("/site-replication/peers", { method: "POST", body: JSON.stringify(body) }),
  deleteSiteReplicationPeer: (id: string) =>
    fetchJSON<void>(`/site-replication/peers/${encodeURIComponent(id)}`, { method: "DELETE" }),
  listSiteReplicationRules: () => fetchJSON<{ rules: SiteReplicationRule[] }>("/site-replication/rules"),
  createSiteReplicationRule: (body: Partial<SiteReplicationRule>) =>
    fetchJSON<{ rule: SiteReplicationRule }>("/site-replication/rules", { method: "POST", body: JSON.stringify(body) }),
  deleteSiteReplicationRule: (id: string) =>
    fetchJSON<void>(`/site-replication/rules/${encodeURIComponent(id)}`, { method: "DELETE" }),
  siteReplicationStatus: () => fetchJSON<SiteReplicationStatus>("/site-replication/status"),
  replicationRPO: () => fetchJSON<SiteReplicationStatus>("/replication/rpo"),
  getMe: () =>
    fetchJSON<{
      username: string;
      email?: string;
      role: UserRole;
      user_id: string;
      tenant_id?: string;
      locale?: string;
      mfa_enabled?: boolean;
      mfa_setup_required?: boolean;
      mfa_policy?: MeMFAPolicy;
      webauthn_enabled?: boolean;
      passkey_count?: number;
      auth_source?: string;
      tenant_memberships?: TenantMembership[];
      is_tenant_admin?: boolean;
    }>("/me"),

  updateLocale: (locale: string) =>
    fetchJSON<{ ok: boolean }>("/me/locale", {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ locale }),
    }),

  changePassword: (current_password: string, new_password: string) =>
    fetchJSON<{ ok: boolean }>("/me/password", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ current_password, new_password }),
    }),
};

export async function uploadObjectMultipart(
  bucket: string,
  key: string,
  file: File,
  onProgress?: (p: MultipartUploadProgress) => void,
  concurrency = MULTIPART_UPLOAD_CONCURRENCY,
) {
  const partSize = MULTIPART_PART_SIZE;
  const partsTotal = Math.ceil(file.size / partSize);
  const { upload_id: uploadId } = await api.initiateMultipart(bucket, key, file.type || "application/octet-stream");
  const parts: { part_number: number; etag: string }[] = new Array(partsTotal);
  const partLoaded = new Array<number>(partsTotal).fill(0);
  const startTime = Date.now();

  const reportProgress = (partsDone: number) => {
    const nowLoaded = partLoaded.reduce((a, b) => a + b, 0);
    const elapsed = (Date.now() - startTime) / 1000;
    const speed = elapsed > 0 ? nowLoaded / elapsed : 0;
    onProgress?.({
      loaded: nowLoaded,
      total: file.size,
      partsDone,
      partsTotal,
      speed,
      eta: speed > 0 ? (file.size - nowLoaded) / speed : 0,
    });
  };

  const uploadPart = async (index: number) => {
    const start = index * partSize;
    const end = Math.min(start + partSize, file.size);
    const blob = file.slice(start, end);
    const partNumber = index + 1;
    const res = await api.uploadMultipartPart(bucket, uploadId, partNumber, blob, (partBytes) => {
      partLoaded[index] = partBytes;
      reportProgress(parts.filter(Boolean).length);
    });
    partLoaded[index] = blob.size;
    parts[index] = { part_number: res.part_number, etag: res.etag };
    reportProgress(parts.filter(Boolean).length);
  };

  try {
    let nextPart = 0;
    const worker = async () => {
      while (true) {
        const index = nextPart++;
        if (index >= partsTotal) break;
        await uploadPart(index);
      }
    };
    await Promise.all(
      Array.from({ length: Math.min(concurrency, partsTotal) }, () => worker()),
    );
    return await api.completeMultipart(bucket, uploadId, parts.filter(Boolean));
  } catch (err) {
    try {
      await api.abortMultipart(bucket, uploadId);
    } catch {
      /* ignore */
    }
    throw err;
  }
}

export async function fetchMetricsSummary(): Promise<{
  buckets: number;
  storageBytes: number;
}> {
  try {
    const res = await fetch("/metrics");
    if (!res.ok) throw new Error("metrics unavailable");
    const text = await res.text();
    const buckets = parsePromGauge(text, "datasafe_buckets_total");
    const storageBytes = parsePromGauge(text, "datasafe_storage_bytes");
    return { buckets, storageBytes };
  } catch {
    return { buckets: 0, storageBytes: 0 };
  }
}

function parsePromGauge(text: string, name: string): number {
  const re = new RegExp(`^${name}\\s+(\\S+)`, "m");
  const match = text.match(re);
  return match ? parseFloat(match[1]) : 0;
}
