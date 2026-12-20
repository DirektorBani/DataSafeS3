import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { AlertTriangle, CheckCircle2, Lock, Unlock } from "lucide-react";
import { api } from "@/lib/api";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";

export function SecurityStatusPanel() {
  const { t } = useTranslation("settings");
  const { data, isLoading, isError } = useQuery({
    queryKey: ["security-status"],
    queryFn: () => api.getSecurityStatus(),
    staleTime: 60_000,
  });

  const weak = data?.weak_secrets ?? [];
  const hasWeak = weak.length > 0;
  const tls = data?.tls;

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">{t("security.title")}</CardTitle>
        <CardDescription>{t("security.description")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {isLoading && <p className="text-sm text-muted-foreground">{t("security.loading")}</p>}
        {isError && <p className="text-sm text-destructive">{t("security.loadError")}</p>}
        {!isLoading && !isError && data && (
          <>
            {hasWeak ? (
              <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm text-amber-950 dark:text-amber-100">
                <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" aria-hidden />
                <div className="space-y-2">
                  <p>{t("security.weakSecrets", { vars: weak.join(", ") })}</p>
                  <ul className="list-disc space-y-1 pl-4 text-muted-foreground">
                    <li>{t("security.recommendations.rotate")}</li>
                    <li>{t("security.recommendations.strict")}</li>
                  </ul>
                </div>
              </div>
            ) : (
              <div className="flex items-center gap-2 text-sm text-muted-foreground">
                <CheckCircle2 className="h-4 w-4 text-green-600 dark:text-green-400" aria-hidden />
                <span>{t("security.ok")}</span>
              </div>
            )}
            {tls && (
              <div className="rounded-md border px-3 py-2 text-sm">
                <div className="flex items-center gap-2 font-medium">
                  {tls.enabled ? (
                    <Lock className="h-4 w-4 text-green-600 dark:text-green-400" aria-hidden />
                  ) : (
                    <Unlock className="h-4 w-4 text-muted-foreground" aria-hidden />
                  )}
                  <span>{t("security.tls.title")}</span>
                </div>
                <dl className="mt-2 grid gap-1 text-muted-foreground">
                  <div>
                    {tls.enabled ? t("security.tls.enabled") : t("security.tls.disabled")}
                  </div>
                  <div>
                    {t("security.tls.mode")}: {tls.mode || "off"}
                  </div>
                  {tls.min_version && (
                    <div>
                      {t("security.tls.minVersion")}: TLS {tls.min_version}
                    </div>
                  )}
                  {tls.client_auth && tls.client_auth !== "none" && (
                    <div>
                      {t("security.tls.clientAuth")}: {tls.client_auth}
                    </div>
                  )}
                  {tls.subject && (
                    <div>
                      {t("security.tls.subject")}: {tls.subject}
                    </div>
                  )}
                  {tls.not_after && (
                    <div>
                      {t("security.tls.notAfter")}: {tls.not_after}
                    </div>
                  )}
                  {tls.hot_reload && <div>{t("security.tls.hotReload")}</div>}
                  {tls.console_tls && <div>{t("security.tls.consoleTls")}</div>}
                  <div>{t("security.tls.native")}</div>
                  <div>{t("security.tls.gost")}</div>
                  {tls.reload_error && (
                    <div className="text-destructive">
                      {t("security.tls.reloadError")}: {tls.reload_error}
                    </div>
                  )}
                </dl>
              </div>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
