import type { LifecycleRule } from "@/lib/api";

export type BackupTool = "veeam" | "pgbackrest" | "restic" | "kopia" | "clickhouse";

export const BACKUP_TOOLS: BackupTool[] = ["veeam", "pgbackrest", "restic", "kopia", "clickhouse"];

export function recommendedBackupLifecycle(): LifecycleRule[] {
  return [
    {
      id: "abort-incomplete-uploads",
      name: "abort-incomplete-uploads",
      prefix: "",
      action: "abort_multipart",
      expiration_days: 7,
      enabled: true,
      abort_incomplete_multipart_upload: { days_after_initiation: 7 },
    },
    {
      id: "expire-noncurrent-backups",
      name: "expire-noncurrent-backups",
      prefix: "",
      action: "expire_noncurrent",
      expiration_days: 30,
      enabled: true,
      noncurrent_version_expiration: { noncurrent_days: 30, newer_noncurrent_versions: 3 },
    },
    {
      id: "cleanup-expired-markers",
      name: "cleanup-expired-markers",
      prefix: "",
      expiration_days: 0,
      enabled: true,
      expiration: { expired_object_delete_marker: true },
    },
  ];
}

export function backupBucketPolicy(bucket: string, tool: BackupTool): string {
  const bucketArn = `arn:aws:s3:::${bucket}`;
  const objectArn = `arn:aws:s3:::${bucket}/*`;
  const bucketActions = [
    "s3:ListBucket",
    "s3:ListBucketVersions",
    "s3:ListBucketMultipartUploads",
    "s3:GetBucketLocation",
    "s3:GetBucketVersioning",
    "s3:GetLifecycleConfiguration",
    "s3:GetBucketObjectLockConfiguration",
  ];
  const objectActions = [
    "s3:GetObject",
    "s3:GetObjectVersion",
    "s3:PutObject",
    "s3:DeleteObject",
    "s3:DeleteObjectVersion",
    "s3:AbortMultipartUpload",
    "s3:ListMultipartUploadParts",
    "s3:GetObjectTagging",
    "s3:PutObjectTagging",
  ];
  if (tool === "veeam" || tool === "pgbackrest") {
    objectActions.push(
      "s3:GetObjectRetention",
      "s3:PutObjectRetention",
      "s3:GetObjectLegalHold",
      "s3:PutObjectLegalHold",
      "s3:GetObjectVersionTagging"
    );
    bucketActions.push("s3:PutBucketObjectLockConfiguration", "s3:PutLifecycleConfiguration");
  }
  if (tool === "clickhouse") {
    objectActions.push("s3:GetObjectAttributes");
  }
  return JSON.stringify(
    {
      Version: "2012-10-17",
      Statement: [
        {
          Sid: "BackupBucket",
          Effect: "Allow",
          Principal: "*",
          Action: bucketActions,
          Resource: [bucketArn],
        },
        {
          Sid: "BackupObjects",
          Effect: "Allow",
          Principal: "*",
          Action: objectActions,
          Resource: [objectArn],
        },
      ],
    },
    null,
    2
  );
}

export function lifecycleRuleSummaryParts(rule: LifecycleRule): { key: string; values?: Record<string, string | number> }[] {
  const parts: { key: string; values?: Record<string, string | number> }[] = [];
  if (rule.expiration?.expired_object_delete_marker) parts.push({ key: "expiredMarker" });
  if (rule.expiration?.days || (rule.action === "expire" && rule.expiration_days)) {
    parts.push({ key: "expireDaysShort", values: { days: rule.expiration?.days || rule.expiration_days } });
  }
  if (rule.noncurrent_version_expiration) {
    parts.push({ key: "noncurrentDaysShort", values: { days: rule.noncurrent_version_expiration.noncurrent_days } });
  } else if (rule.action === "expire_noncurrent" && rule.expiration_days) {
    parts.push({ key: "noncurrentDaysShort", values: { days: rule.expiration_days } });
  }
  if (rule.abort_incomplete_multipart_upload || rule.action === "abort_multipart") {
    parts.push({
      key: "abortDaysShort",
      values: { days: rule.abort_incomplete_multipart_upload?.days_after_initiation || rule.expiration_days },
    });
  }
  if (rule.transition) parts.push({ key: "transitionShort", values: { storageClass: rule.transition.storage_class } });
  if (rule.noncurrent_version_transition) {
    parts.push({ key: "noncurrentTransitionShort", values: { storageClass: rule.noncurrent_version_transition.storage_class } });
  }
  return parts;
}
