import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { api } from "@/lib/api";
import { usePageVisible, visibleRefetchInterval } from "@/hooks/use-page-visible";
import { PageHeader } from "@/components/page-header";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { formatBytes } from "@/lib/utils";

function rpoTone(breached: boolean, lag: number, target: number) {
  if (breached || lag > target) return "destructive" as const;
  if (lag > target * 0.7) return "secondary" as const;
  return "outline" as const;
}

export function SiteReplicationPage() {
  const { t, i18n } = useTranslation("siteRepl");
  const pageVisible = usePageVisible();
  const pollMs = visibleRefetchInterval(12_000, pageVisible);
  const status = useQuery({
    queryKey: ["site-repl-status"],
    queryFn: () => api.siteReplicationStatus(),
    refetchInterval: pollMs,
  });
  const rpo = useQuery({
    queryKey: ["replication-rpo"],
    queryFn: () => api.replicationRPO(),
    refetchInterval: pollMs,
  });
  const peers = useQuery({ queryKey: ["site-repl-peers"], queryFn: () => api.listSiteReplicationPeers() });
  const rules = useQuery({ queryKey: ["site-repl-rules"], queryFn: () => api.listSiteReplicationRules() });
  const live = rpo.data ?? status.data;
  const lag = live?.lag_seconds ?? 0;
  const target = live?.rpo_seconds ?? 900;
  const breached = Boolean(live?.breached) || lag > target;

  return (
    <div>
      <PageHeader title={t("title")} description={t("description")} />
      {live && (
        <Card className="mb-6">
          <CardHeader className="flex flex-row items-center justify-between">
            <CardTitle className="text-base">{t("rpo.title")}</CardTitle>
            <Badge variant={rpoTone(breached, lag, target)}>
              {breached ? t("rpo.breached") : lag > target * 0.7 ? t("rpo.warning") : t("rpo.ok")}
            </Badge>
          </CardHeader>
          <CardContent className="text-sm space-y-1">
            <p>
              {t("rpo.current")}: {lag.toFixed(1)}{t("rpo.seconds")} / {target.toFixed(0)}{t("rpo.seconds")}
            </p>
            <p>
              {t("status.pending")}: {live.pending_count}
            </p>
            <p>
              {t("rpo.pendingBytes")}: {formatBytes(live.pending_bytes ?? 0, i18n.language)}
            </p>
            <p>
              {t("rpo.failed")}: {live.failed_count ?? 0}
            </p>
            {(live.buckets ?? []).length > 0 && (
              <div className="mt-3 space-y-1">
                <p className="font-medium">{t("rpo.perBucket")}</p>
                {(live.buckets ?? []).map((row) => (
                  <p key={`${row.bucket}-${row.site}-${row.engine}`}>
                    {row.bucket} → {row.site} ({row.engine}): {row.lag_seconds.toFixed(1)}{t("rpo.seconds")}, {row.pending_objects}{" "}
                    {t("rpo.objects")}, {formatBytes(row.pending_bytes, i18n.language)}
                    {row.breached ? ` — ${t("rpo.breached")}` : ""}
                  </p>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      )}
      <Card className="mb-6">
        <CardHeader>
          <CardTitle className="text-base">{t("peers.title")}</CardTitle>
        </CardHeader>
        <CardContent className="text-sm">
          {(peers.data?.peers ?? []).map((p) => (
            <p key={p.id}>
              {p.name} — {p.endpoint}
            </p>
          ))}
          {(peers.data?.peers?.length ?? 0) === 0 && <p className="text-muted-foreground">{t("peers.empty")}</p>}
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("rules.title")}</CardTitle>
        </CardHeader>
        <CardContent className="text-sm">
          {(rules.data?.rules ?? []).map((r) => (
            <p key={r.id}>
              {r.source_bucket} → {r.dest_bucket} ({r.direction})
            </p>
          ))}
          {(rules.data?.rules?.length ?? 0) === 0 && <p className="text-muted-foreground">{t("rules.empty")}</p>}
        </CardContent>
      </Card>
    </div>
  );
}
