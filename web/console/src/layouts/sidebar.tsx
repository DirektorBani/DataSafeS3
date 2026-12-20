import type { ComponentType } from "react";
import { useQuery } from "@tanstack/react-query";
import { NavLink } from "react-router-dom";
import { useTranslation } from "react-i18next";
import {
  Activity,
  BarChart3,
  Building2,
  Database,
  FolderOpen,
  Globe,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Moon,
  Monitor,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Server,
  Settings,
  Shield,
  ShieldCheck,
  Sun,
  Users,
  Webhook,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useAuth } from "@/hooks/use-auth";
import { api } from "@/lib/api";
import { useTheme } from "@/hooks/use-theme";
import { cn } from "@/lib/utils";

type NavEntry = {
  to: string;
  label: string;
  icon: ComponentType<{ className?: string }>;
  end?: boolean;
};

function NavItem({
  to,
  label,
  icon: Icon,
  end,
  collapsed,
  onNavigate,
}: NavEntry & { collapsed?: boolean; onNavigate?: () => void }) {
  return (
    <NavLink
      to={to}
      end={end}
      title={collapsed ? label : undefined}
      onClick={onNavigate}
      className={({ isActive }) =>
        cn(
          "flex items-center gap-3 rounded-lg px-3 py-1.5 text-sm font-medium transition-colors",
          collapsed && "justify-center px-2",
          isActive
            ? "bg-primary/12 text-primary shadow-[inset_0_0_0_1px_hsl(var(--primary)/0.12)]"
            : "text-muted-foreground hover:bg-accent hover:text-accent-foreground"
        )
      }
    >
      <Icon className="h-4 w-4 shrink-0" />
      {!collapsed && <span className="truncate">{label}</span>}
    </NavLink>
  );
}

function ServerVersion({ collapsed }: { collapsed?: boolean }) {
  const { t } = useTranslation("common");
  const health = useQuery({
    queryKey: ["server-version"],
    queryFn: () => api.health(),
    staleTime: 60_000,
    retry: false,
  });
  const version = health.data?.version;
  if (!version || collapsed) return null;
  const commit = health.data?.commit;
  const short = commit && commit !== "unknown" ? commit.slice(0, 12) : "";
  return (
    <p className="px-1 text-xs text-muted-foreground">
      {t("common:version", { version })}
      {short ? <span className="font-mono"> {short}</span> : null}
    </p>
  );
}

export function Sidebar({
  collapsed = false,
  onToggle,
  onNavigate,
  mobile = false,
}: {
  collapsed?: boolean;
  onToggle?: () => void;
  onNavigate?: () => void;
  mobile?: boolean;
}) {
  const { t } = useTranslation(["nav", "common", "layout"]);
  const { logout, isAdmin, isTenantAdmin, role } = useAuth();
  const { theme, setTheme } = useTheme();
  const showTenants = isAdmin || isTenantAdmin;
  const compact = collapsed && !mobile;

  const userNav: NavEntry[] = [
    { to: "/", label: t("nav:dashboard"), icon: LayoutDashboard, end: true },
    {
      to: "/buckets",
      label: role === "user" ? t("nav:files") : t("nav:buckets"),
      icon: FolderOpen,
    },
    { to: "/keys", label: t("nav:access"), icon: KeyRound },
    { to: "/usage", label: t("nav:usage"), icon: BarChart3 },
    { to: "/profile", label: t("nav:profile"), icon: ShieldCheck },
  ];

  const opsNav: NavEntry[] = [
    { to: "/gateway", label: t("nav:gateway"), icon: Network },
    { to: "/cluster", label: t("nav:cluster"), icon: Server },
    { to: "/federation", label: t("nav:federation"), icon: Globe },
    { to: "/site-replication", label: t("nav:siteReplication"), icon: Network },
  ];

  const adminNav: NavEntry[] = [
    { to: "/admin/users", label: t("nav:users"), icon: Users },
    { to: "/admin/tenants", label: t("nav:tenants"), icon: Building2 },
    { to: "/admin/teams", label: t("nav:teams"), icon: Users },
    { to: "/admin/policy", label: t("nav:policies"), icon: Shield },
    { to: "/admin/activity", label: t("nav:activity"), icon: Activity },
    { to: "/admin/webhooks", label: t("nav:webhooks"), icon: Webhook },
    { to: "/admin/settings", label: t("nav:settings"), icon: Settings },
  ];

  return (
    <aside
      className={cn(
        "app-sidebar flex h-full flex-col border-r",
        compact ? "w-[4.5rem]" : "w-64"
      )}
    >
      <div className={cn("flex h-14 items-center gap-2 border-b px-3", compact && "justify-center px-2")}>
        <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-primary/12 text-primary">
          <Database className="h-4 w-4" />
        </div>
        {!compact && (
          <div className="min-w-0">
            <p className="truncate text-sm font-semibold leading-none">{t("common:brand")}</p>
            <p className="truncate text-xs text-muted-foreground">{t("common:tagline")}</p>
          </div>
        )}
        {!mobile && onToggle && (
          <Button
            variant="ghost"
            size="icon"
            className={cn("ml-auto h-8 w-8", compact && "ml-0")}
            onClick={onToggle}
            aria-label={compact ? t("layout:nav.expand") : t("layout:nav.collapse")}
          >
            {compact ? <PanelLeftOpen className="h-4 w-4" /> : <PanelLeftClose className="h-4 w-4" />}
          </Button>
        )}
      </div>

      <nav className="flex-1 space-y-0.5 overflow-y-auto p-2.5">
        {!compact && (
          <p className="px-3 pb-1 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
            {t("nav:section.console")}
          </p>
        )}
        {userNav.map((item) => (
          <NavItem key={item.to} {...item} collapsed={compact} onNavigate={onNavigate} />
        ))}

        {isAdmin && (
          <>
            <Separator className="my-2" />
            {!compact && (
              <p className="px-3 pb-1 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                {t("nav:section.operations")}
              </p>
            )}
            {opsNav.map((item) => (
              <NavItem key={item.to} {...item} collapsed={compact} onNavigate={onNavigate} />
            ))}
            <Separator className="my-2" />
            {!compact && (
              <p className="px-3 pb-1 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                {t("nav:section.administration")}
              </p>
            )}
            {adminNav.map((item) => (
              <NavItem key={item.to} {...item} collapsed={compact} onNavigate={onNavigate} />
            ))}
          </>
        )}
        {!isAdmin && showTenants && (
          <>
            <Separator className="my-3" />
            {!compact && (
              <p className="px-3 pb-1 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                {t("nav:section.tenantAdmin")}
              </p>
            )}
            <NavItem to="/admin/tenants" label={t("nav:tenants")} icon={Building2} collapsed={compact} onNavigate={onNavigate} />
          </>
        )}
      </nav>

      <div className="space-y-2 border-t p-3">
        <ServerVersion collapsed={compact} />
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="sm" className={cn("w-full justify-start gap-2", compact && "justify-center px-0")}>
              {theme === "dark" ? <Moon className="h-4 w-4" /> : theme === "light" ? <Sun className="h-4 w-4" /> : <Monitor className="h-4 w-4" />}
              {!compact && t("common:theme.label", { theme: t(`common:theme.${theme}`) })}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-48">
            <DropdownMenuLabel>{t("common:theme.appearance")}</DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={() => setTheme("dark")}>
              <Moon className="mr-2 h-4 w-4" /> {t("common:theme.dark")}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => setTheme("light")}>
              <Sun className="mr-2 h-4 w-4" /> {t("common:theme.light")}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => setTheme("system")}>
              <Monitor className="mr-2 h-4 w-4" /> {t("common:theme.system")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>

        <Button variant="ghost" size="sm" className={cn("w-full justify-start gap-2", compact && "justify-center px-0")} onClick={logout}>
          <LogOut className="h-4 w-4" />
          {!compact && t("common:signOut")}
        </Button>
      </div>
    </aside>
  );
}
