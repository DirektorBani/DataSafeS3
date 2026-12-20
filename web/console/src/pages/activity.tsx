import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type ColumnDef } from "@tanstack/react-table";
import { useTranslation } from "react-i18next";
import { Circle, Download, RefreshCw, ShieldCheck, Stamp } from "lucide-react";
import { api, type ActivityEvent } from "@/lib/api";
import { formatDate } from "@/lib/utils";
import { PageHeader } from "@/components/page-header";
import { DataTable } from "@/components/data-table";
import { TableSkeleton } from "@/components/page-skeleton";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { cn } from "@/lib/utils";
import { toast } from "sonner";

const ACTION_VALUES = [
  "",
  "login",
  "logout",
  "bucket_created",
  "bucket_deleted",
  "object_uploaded",
  "object_downloaded",
  "object_deleted",
  "object_delete_blocked",
  "object_lock_changed",
  "object_retention_set",
  "versioning_changed",
  "activity_exported",
  "inventory_exported",
  "policy_changed",
  "trash_restored",
  "trash_purged",
  "object_scheduled_delete",
  "access_key_created",
  "access_key_deleted",
  "user_created",
  "user_deleted",
  "settings_changed",
  "kafka_brokers_changed",
  "events_outbox_dropped",
  "events_sink_degraded",
  "events_sink_recovered",
] as const;

const ACTION_LOCALE_KEYS: Record<string, string> = {
  "": "all",
  login: "login",
  logout: "logout",
  bucket_created: "bucketCreated",
  bucket_deleted: "bucketDeleted",
  object_uploaded: "objectUploaded",
  object_deleted: "objectDeleted",
  object_delete_blocked: "objectDeleteBlocked",
  object_lock_changed: "objectLockChanged",
  object_retention_set: "objectRetentionSet",
  versioning_changed: "versioningChanged",
  activity_exported: "activityExported",
  inventory_exported: "inventoryExported",
  policy_changed: "policyChanged",
  access_key_created: "keyCreated",
  access_key_deleted: "keyDeleted",
  user_created: "userCreated",
  user_deleted: "userDeleted",
  settings_changed: "settingsChanged",
  kafka_brokers_changed: "kafkaBrokersChanged",
  events_outbox_dropped: "eventsOutboxDropped",
  events_sink_degraded: "eventsSinkDegraded",
  events_sink_recovered: "eventsSinkRecovered",
};

function actionLabel(value: string, t: (key: string) => string): string {
  const key = ACTION_LOCALE_KEYS[value];
  if (key) return t(`actions.${key}`);
  if (!value) return t("actions.all");
  return value.replace(/_/g, " ");
}

export function ActivityPage() {
  const { t, i18n } = useTranslation(["activity", "common"]);
  const queryClient = useQueryClient();
  const [period, setPeriod] = useState("7d");
  const [action, setAction] = useState("");
  const [userFilter, setUserFilter] = useState("");
  const [bucketFilter, setBucketFilter] = useState("");
  const [ipFilter, setIpFilter] = useState("");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(0);
  const pageSize = 20;

  const activity = useQuery({
    queryKey: ["activity", period, action, userFilter, bucketFilter, ipFilter, search, page],
    queryFn: () =>
      api.listActivity({
        period: period || undefined,
        action: action || undefined,
        user: userFilter || undefined,
        bucket: bucketFilter || undefined,
        ip: ipFilter || undefined,
        search: search || undefined,
        offset: page * pageSize,
        limit: pageSize,
      }),
    refetchInterval: 5000,
  });

  const [live, setLive] = useState(true);
  const [exporting, setExporting] = useState(false);
  const [packing, setPacking] = useState(false);
  const [verifyMessage, setVerifyMessage] = useState<string | null>(null);
  const auditStatus = useQuery({
    queryKey: ["audit-status"],
    queryFn: () => api.auditStatus(),
    refetchInterval: 15000,
  });
  const verifyChain = useMutation({
    mutationFn: () => api.auditVerify(),
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: ["audit-status"] });
      if (result.ok) {
        const message = t("activity:chain.verifyOk", { records: result.records });
        setVerifyMessage(message);
        toast.success(message);
      } else {
        const findings = result.findings?.length ?? 0;
        const message = t("activity:chain.verifyFailed", { findings });
        setVerifyMessage(message);
        toast.error(message);
      }
    },
    onError: (e: Error) => {
      setVerifyMessage(e.message);
      toast.error(e.message || t("activity:chain.verifyError"));
    },
  });
  const createCheckpoint = useMutation({
    mutationFn: () => api.auditCheckpoint(),
    onSuccess: (checkpoint) => {
      void queryClient.invalidateQueries({ queryKey: ["audit-status"] });
      void activity.refetch();
      const message = t("activity:chain.checkpointOk", { seq: checkpoint.seq ?? auditStatus.data?.seq ?? 0 });
      toast.success(message);
    },
    onError: (e: Error) => toast.error(e.message || t("activity:chain.checkpointError")),
  });
  useEffect(() => {
    setLive(!activity.isFetching);
  }, [activity.isFetching, activity.dataUpdatedAt]);

  async function onExport(format: "csv" | "json") {
    setExporting(true);
    try {
      await api.exportActivity({
        period: period || undefined,
        action: action || undefined,
        user: userFilter || undefined,
        bucket: bucketFilter || undefined,
        ip: ipFilter || undefined,
        search: search || undefined,
        format,
      });
      toast.success(t("activity:export.done"));
      void activity.refetch();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t("activity:export.failed"));
    } finally {
      setExporting(false);
    }
  }
  async function onEvidencePack() {
    setPacking(true);
    try {
      await api.downloadEvidencePack({
        bucket: bucketFilter || undefined,
        period: period || "all",
      });
      toast.success(t("activity:evidence.done"));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t("activity:evidence.failed"));
    } finally {
      setPacking(false);
    }
  }
  const columns: ColumnDef<ActivityEvent>[] = useMemo(() => [
    {
      accessorKey: "timestamp",
      header: t("activity:columns.time"),
      cell: ({ row }) => formatDate(row.original.timestamp, i18n.language),
    },
    { accessorKey: "user", header: t("activity:columns.user") },
    { accessorKey: "action", header: t("activity:columns.action") },
    { accessorKey: "resource_type", header: t("activity:columns.resourceType") },
    {
      accessorKey: "resource_name",
      header: t("activity:columns.resource"),
      cell: ({ row }) => (
        <code className="text-xs font-mono">{row.original.resource_name}</code>
      ),
    },
    { accessorKey: "ip_address", header: t("activity:columns.ip") },
    {
      accessorKey: "client_cert_cn",
      header: t("activity:columns.clientCert"),
      cell: ({ row }) => row.original.client_cert_cn || "—",
    },
  ], [t, i18n.language]);

  const total = activity.data?.total ?? 0;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));

  return (
    <div>
      <PageHeader
        title={t("activity:title")}
        description={t("activity:description")}
        badge={
          <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
            <Circle className={cn("h-2 w-2 fill-current", live ? "text-emerald-500" : "text-amber-500")} />
            {live ? t("activity:live") : t("activity:updating")}
          </span>
        }
        actions={
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => void onExport("csv")}
              disabled={exporting}
            >
              <Download className="h-4 w-4" />
              {t("activity:export.csv")}
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void onExport("json")}
              disabled={exporting}
            >
              <Download className="h-4 w-4" />
              {t("activity:export.json")}
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void onEvidencePack()}
              disabled={packing}
            >
              <Download className="h-4 w-4" />
              {t("activity:evidence.button")}
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => activity.refetch()}
              disabled={activity.isFetching}
            >
              <RefreshCw className={`h-4 w-4 ${activity.isFetching ? "animate-spin" : ""}`} />
              {t("common:refresh")}
            </Button>
          </div>
        }
      />

      <Card className="mb-5">
        <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant="success">
                <span className="status-dot status-dot-ok" />
                {t("activity:chain.bannerTitle")}
              </Badge>
              {auditStatus.data ? (
                <span className="metric-value text-sm text-muted-foreground">
                  {t("activity:chain.status", {
                    seq: auditStatus.data.seq,
                    checkpoints: auditStatus.data.checkpoints,
                  })}
                </span>
              ) : (
                <span className="text-sm text-muted-foreground">{t("common:loading")}</span>
              )}
            </div>
            {auditStatus.data?.hash ? (
              <p className="break-all font-mono text-xs text-muted-foreground">
                {t("activity:chain.headHash", { hash: auditStatus.data.hash })}
              </p>
            ) : null}
            {verifyMessage ? <p className="text-sm">{verifyMessage}</p> : null}
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => verifyChain.mutate()}
              disabled={verifyChain.isPending}
            >
              <ShieldCheck className="h-4 w-4" />
              {t("activity:chain.verify")}
            </Button>
            <Button
              size="sm"
              onClick={() => createCheckpoint.mutate()}
              disabled={createCheckpoint.isPending}
            >
              <Stamp className="h-4 w-4" />
              {t("activity:chain.checkpoint")}
            </Button>
          </div>
        </CardContent>
      </Card>

      <div className="mb-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <div className="space-y-2">
          <Label>{t("activity:filters.period")}</Label>
          <Select value={period} onValueChange={(v) => { setPeriod(v); setPage(0); }}>
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="24h">{t("activity:period.24h")}</SelectItem>
              <SelectItem value="7d">{t("activity:period.7d")}</SelectItem>
              <SelectItem value="30d">{t("activity:period.30d")}</SelectItem>
              <SelectItem value="all">{t("activity:period.all")}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-2">
          <Label>{t("activity:filters.action")}</Label>
          <Select value={action || "all"} onValueChange={(v) => { setAction(v === "all" ? "" : v); setPage(0); }}>
            <SelectTrigger>
              <SelectValue placeholder={t("activity:actions.all")} />
            </SelectTrigger>
            <SelectContent>
              {ACTION_VALUES.map((value) => (
                <SelectItem key={value || "all"} value={value || "all"}>
                  {actionLabel(value, t)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-2">
          <Label>{t("activity:filters.user")}</Label>
          <Input placeholder={t("activity:placeholder.username")} value={userFilter} onChange={(e) => { setUserFilter(e.target.value); setPage(0); }} />
        </div>
        <div className="space-y-2">
          <Label>{t("activity:filters.bucket")}</Label>
          <Input placeholder={t("activity:placeholder.bucket")} value={bucketFilter} onChange={(e) => { setBucketFilter(e.target.value); setPage(0); }} />
        </div>
        <div className="space-y-2">
          <Label>{t("activity:filters.ip")}</Label>
          <Input placeholder={t("activity:placeholder.ip")} value={ipFilter} onChange={(e) => { setIpFilter(e.target.value); setPage(0); }} />
        </div>
        <div className="space-y-2">
          <Label>{t("activity:filters.search")}</Label>
          <Input
            placeholder={t("activity:placeholder.search")}
            value={search}
            onChange={(e) => { setSearch(e.target.value); setPage(0); }}
          />
        </div>
      </div>

      {activity.isLoading ? (
        <TableSkeleton />
      ) : (
        <>
          <DataTable
            columns={columns}
            data={activity.data?.events ?? []}
            emptyMessage={t("activity:empty")}
            pageSize={pageSize}
          />
          {pageCount > 1 && (
            <div className="mt-4 flex items-center justify-between">
              <p className="text-sm text-muted-foreground">
                {t("activity:pagination", { total, page: page + 1, pages: pageCount })}
              </p>
              <div className="flex gap-2">
                <Button variant="outline" size="sm" disabled={page === 0} onClick={() => setPage((p) => p - 1)}>
                  {t("common:previous")}
                </Button>
                <Button variant="outline" size="sm" disabled={page + 1 >= pageCount} onClick={() => setPage((p) => p + 1)}>
                  {t("common:next")}
                </Button>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}
