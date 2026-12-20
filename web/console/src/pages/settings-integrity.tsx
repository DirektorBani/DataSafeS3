import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw, ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { api, type ScrubStatus } from "@/lib/api";
import { PageHeader } from "@/components/page-header";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";

function formatTime(iso?: string) {
  if (!iso) return "—";
  return new Date(iso).toLocaleString();
}

function StatusItem({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="rounded-lg border bg-muted/20 p-3">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="metric-value mt-1 text-sm font-medium">{value}</dd>
    </div>
  );
}

export function IntegritySettingsPage() {
  const { t } = useTranslation(["integrity", "common"]);
  const qc = useQueryClient();
  const status = useQuery({
    queryKey: ["scrub-status"],
    queryFn: () => api.scrubStatus(),
    refetchInterval: 10_000,
  });

  const run = useMutation({
    mutationFn: () => api.scrubRun(),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["scrub-status"] });
      toast.success(t("integrity:toast.runStarted"));
    },
    onError: (e: Error) => toast.error(e.message),
  });

  const st: ScrubStatus | undefined = status.data;

  return (
    <div className="space-y-4">
      <PageHeader title={t("integrity:title")} description={t("integrity:description")} />
      <Card>
        <CardHeader className="flex flex-row items-start justify-between gap-4">
          <div>
            <CardTitle className="text-base">{t("integrity:statusTitle")}</CardTitle>
            <CardDescription>{t("integrity:statusHint")}</CardDescription>
          </div>
          {st && (
            <Badge variant={st.enabled ? "success" : "secondary"}>
              <span className={`status-dot ${st.enabled ? "status-dot-ok" : "bg-muted-foreground"}`} />
              {st.enabled ? t("integrity:yes") : t("integrity:no")}
            </Badge>
          )}
        </CardHeader>
        <CardContent className="space-y-4">
          {status.isLoading && (
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              {Array.from({ length: 6 }).map((_, i) => (
                <Skeleton key={i} className="h-16 w-full" />
              ))}
            </div>
          )}
          {st && (
            <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              <StatusItem label={t("integrity:fields.enabled")} value={st.enabled ? t("integrity:yes") : t("integrity:no")} />
              <StatusItem label={t("integrity:fields.running")} value={st.running ? t("integrity:yes") : t("integrity:no")} />
              <StatusItem label={t("integrity:fields.leader")} value={st.leader ? t("integrity:yes") : t("integrity:no")} />
              <StatusItem label={t("integrity:fields.readVerify")} value={st.read_verify ? t("integrity:yes") : t("integrity:no")} />
              <StatusItem label={t("integrity:fields.autoHeal")} value={st.auto_heal ? t("integrity:yes") : t("integrity:no")} />
              <StatusItem label={t("integrity:fields.lastFinished")} value={formatTime(st.last_finished_at)} />
              <StatusItem label={t("integrity:fields.lastObjects")} value={st.last_objects ?? 0} />
              <StatusItem label={t("integrity:fields.lastCorruptions")} value={st.last_corruptions ?? 0} />
              <StatusItem label={t("integrity:fields.lastHealed")} value={st.last_healed ?? 0} />
              <StatusItem label={t("integrity:fields.lastQuarantined")} value={st.last_quarantined ?? 0} />
            </dl>
          )}
          {st?.last_error && <p className="text-sm text-destructive">{st.last_error}</p>}
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="outline" onClick={() => status.refetch()}>
              <RefreshCw className="h-4 w-4" />
              {t("integrity:refresh")}
            </Button>
            <Button size="sm" onClick={() => run.mutate()} disabled={run.isPending || !!st?.running}>
              <ShieldCheck className="h-4 w-4" />
              {t("integrity:runNow")}
            </Button>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
