import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw, ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { api, type ScrubStatus } from "@/lib/api";
import { PageHeader } from "@/components/page-header";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";

function formatTime(iso?: string) {
  if (!iso) return "—";
  return new Date(iso).toLocaleString();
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
        <CardHeader>
          <CardTitle className="text-base">{t("integrity:statusTitle")}</CardTitle>
          <CardDescription>{t("integrity:statusHint")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          {status.isLoading && <p className="text-sm text-muted-foreground">{t("common:loading")}</p>}
          {st && (
            <dl className="grid gap-2 text-sm sm:grid-cols-2">
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.enabled")}</dt>
                <dd>
                  <Badge variant={st.enabled ? "default" : "secondary"}>
                    {st.enabled ? t("integrity:yes") : t("integrity:no")}
                  </Badge>
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.running")}</dt>
                <dd>{st.running ? t("integrity:yes") : t("integrity:no")}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.leader")}</dt>
                <dd>{st.leader ? t("integrity:yes") : t("integrity:no")}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.readVerify")}</dt>
                <dd>{st.read_verify ? t("integrity:yes") : t("integrity:no")}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.autoHeal")}</dt>
                <dd>{st.auto_heal ? t("integrity:yes") : t("integrity:no")}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.lastFinished")}</dt>
                <dd>{formatTime(st.last_finished_at)}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.lastObjects")}</dt>
                <dd>{st.last_objects ?? 0}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.lastCorruptions")}</dt>
                <dd>{st.last_corruptions ?? 0}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.lastHealed")}</dt>
                <dd>{st.last_healed ?? 0}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t("integrity:fields.lastQuarantined")}</dt>
                <dd>{st.last_quarantined ?? 0}</dd>
              </div>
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
