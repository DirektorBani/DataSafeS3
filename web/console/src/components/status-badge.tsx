import { Badge } from "@/components/ui/badge";
import { useTranslation } from "react-i18next";
import { cn } from "@/lib/utils";

type Status = "ok" | "warning" | "error" | "info" | "demo";

export function StatusBadge({ status, label }: { status: Status; label?: string }) {
  const { t } = useTranslation("common");
  const statusLabels: Record<Status, string> = {
    ok: t("status.healthy"),
    warning: t("status.warning"),
    error: t("status.error"),
    info: t("status.info"),
    demo: t("status.demo"),
  };
  const variants: Record<Status, "success" | "warning" | "destructive" | "secondary" | "outline"> = {
    ok: "success",
    warning: "warning",
    error: "destructive",
    info: "secondary",
    demo: "outline",
  };
  const dots: Record<Status, string> = {
    ok: "status-dot-ok",
    warning: "status-dot-warn",
    error: "status-dot-error",
    info: "bg-muted-foreground",
    demo: "bg-muted-foreground",
  };
  return (
    <Badge variant={variants[status]}>
      <span className={cn("status-dot", dots[status])} />
      {label ?? statusLabels[status]}
    </Badge>
  );
}
