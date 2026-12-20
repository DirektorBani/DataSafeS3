import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { PageHeader } from "@/components/page-header";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { api, type SIEMSettings } from "@/lib/api";

function statusVariant(status: string): "success" | "warning" | "secondary" {
  if (status === "connected") return "success";
  if (status === "degraded") return "warning";
  return "secondary";
}

export function EventDeliveryPage() {
  const { t } = useTranslation("settings");
  const queryClient = useQueryClient();
  const delivery = useQuery({
    queryKey: ["event-delivery"],
    queryFn: () => api.eventDelivery(),
    refetchInterval: 5000,
  });
  const sendTest = useMutation({
    mutationFn: () => api.sendTestEvent(),
    onSuccess: (res) => {
      toast.success(t("events.testSent", { id: res.event_id }));
      void queryClient.invalidateQueries({ queryKey: ["event-delivery"] });
    },
    onError: (err: Error) => {
      toast.error(err.message || t("events.testFailed"));
    },
  });

  const sinks = delivery.data?.sinks ?? [];
  const kafkaDisabled = sinks.some((sink) => sink.name === "kafka" && sink.status === "disabled");
  const siem = useQuery({ queryKey: ["siem-settings"], queryFn: () => api.getSIEMSettings() });
  const [siemDraft, setSiemDraft] = useState<SIEMSettings>({ enabled: false, protocol: "tcp", format: "cef" });
  useEffect(() => {
    if (siem.data) setSiemDraft({ protocol: "tcp", format: "cef", ...siem.data });
  }, [siem.data]);
  const saveSIEM = useMutation({
    mutationFn: () => api.putSIEMSettings(siemDraft),
    onSuccess: () => {
      toast.success(t("events.siem.saved"));
      void queryClient.invalidateQueries({ queryKey: ["siem-settings"] });
      void queryClient.invalidateQueries({ queryKey: ["event-delivery"] });
    },
    onError: (err: Error) => toast.error(err.message || t("events.siem.saveFailed")),
  });
  const testSIEM = useMutation({
    mutationFn: () => api.testSIEM(),
    onSuccess: () => toast.success(t("events.siem.testOk")),
    onError: (err: Error) => toast.error(err.message || t("events.siem.testFailed")),
  });

  return (
    <div className="space-y-4">
      <PageHeader title={t("events.title")} description={t("events.description")} />
      {kafkaDisabled && <p className="text-sm text-muted-foreground">{t("events.kafkaDisabled")}</p>}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("events.siem.title")}</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-3 md:grid-cols-2">
          <label className="flex items-center gap-2 text-sm md:col-span-2">
            <input
              type="checkbox"
              className="h-4 w-4"
              checked={siemDraft.enabled}
              disabled={siemDraft.env_locked}
              onChange={(e) => setSiemDraft({ ...siemDraft, enabled: e.target.checked })}
            />
            {t("events.siem.enable")}
          </label>
          <div className="space-y-1">
            <Label>{t("events.siem.address")}</Label>
            <Input
              value={siemDraft.address ?? ""}
              disabled={siemDraft.env_locked}
              onChange={(e) => setSiemDraft({ ...siemDraft, address: e.target.value })}
              placeholder="siem.example:6514"
            />
          </div>
          <div className="space-y-1">
            <Label>{t("events.siem.protocol")}</Label>
            <Select
              value={siemDraft.protocol || "tcp"}
              onValueChange={(v) => setSiemDraft({ ...siemDraft, protocol: v })}
              disabled={siemDraft.env_locked}
            >
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="tcp">TCP</SelectItem>
                <SelectItem value="tls">TLS</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label>{t("events.siem.format")}</Label>
            <Select
              value={siemDraft.format || "cef"}
              onValueChange={(v) => setSiemDraft({ ...siemDraft, format: v })}
            >
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="cef">CEF</SelectItem>
                <SelectItem value="leef">LEEF</SelectItem>
                <SelectItem value="rfc5424">RFC 5424</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label>{t("events.siem.ca")}</Label>
            <Input
              value={siemDraft.tls_ca_file ?? ""}
              onChange={(e) => setSiemDraft({ ...siemDraft, tls_ca_file: e.target.value })}
            />
          </div>
          <div className="space-y-1">
            <Label>{t("events.siem.cert")}</Label>
            <Input
              value={siemDraft.tls_cert_file ?? ""}
              onChange={(e) => setSiemDraft({ ...siemDraft, tls_cert_file: e.target.value })}
            />
          </div>
          <div className="space-y-1">
            <Label>{t("events.siem.key")}</Label>
            <Input
              value={siemDraft.tls_key_file ?? ""}
              onChange={(e) => setSiemDraft({ ...siemDraft, tls_key_file: e.target.value })}
            />
          </div>
          <p className="text-sm text-muted-foreground md:col-span-2">{t("events.siem.hint")}</p>
          <div className="flex gap-2 md:col-span-2">
            <Button type="button" onClick={() => saveSIEM.mutate()} disabled={saveSIEM.isPending}>
              {t("events.siem.save")}
            </Button>
            <Button type="button" variant="outline" onClick={() => testSIEM.mutate()} disabled={testSIEM.isPending}>
              {t("events.siem.test")}
            </Button>
          </div>
        </CardContent>
      </Card>
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">
          {t("events.queueDepth", { count: delivery.data?.queue_depth ?? 0 })}
        </p>
        <Button
          type="button"
          onClick={() => sendTest.mutate()}
          disabled={sendTest.isPending || delivery.isLoading}
        >
          {sendTest.isPending ? t("events.sending") : t("events.sendTest")}
        </Button>
      </div>
      {delivery.isLoading ? (
        <p className="text-muted-foreground">{t("events.loading")}</p>
      ) : delivery.isError ? (
        <p className="text-destructive">{t("events.loadError")}</p>
      ) : (
        <div className="grid gap-3">
          {sinks.map((sink) => (
            <Card key={sink.name}>
              <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                <CardTitle className="text-base">{t(`events.sinks.${sink.name}`, { defaultValue: sink.name })}</CardTitle>
                <Badge variant={statusVariant(sink.status)}>{t(`events.status.${sink.status}`, { defaultValue: sink.status })}</Badge>
              </CardHeader>
              <CardContent className="space-y-1 text-sm">
                <p>{t("events.sinkQueue", { count: sink.queue_depth })}</p>
                <p>{t("events.delivered", { count: sink.delivered ?? 0 })}</p>
                <p>{t("events.failed", { count: sink.failed ?? 0 })}</p>
                <p className="text-muted-foreground break-all">
                  {sink.last_error ? t("events.lastError", { error: sink.last_error }) : t("events.noError")}
                </p>
              </CardContent>
            </Card>
          ))}
        </div>
      )}
    </div>
  );
}
