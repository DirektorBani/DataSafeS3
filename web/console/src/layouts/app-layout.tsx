import { useEffect, useMemo, useState } from "react";
import { Outlet, useLocation } from "react-router-dom";
import { useTranslation } from "react-i18next";
import { Menu, Monitor, Moon, Sun, X } from "lucide-react";
import { Sidebar } from "@/layouts/sidebar";
import { GlobalSearch } from "@/components/global-search";
import { NotificationBell } from "@/components/notification-bell";
import { LanguageSwitcher } from "@/components/language-switcher";
import { SecurityBanner } from "@/components/security-banner";
import { MfaSetupBanner } from "@/components/mfa-setup-banner";
import { MfaPolicyBanner } from "@/components/mfa-policy-banner";
import { StepUpDialog } from "@/components/step-up-dialog";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useTheme } from "@/hooks/use-theme";
import { cn } from "@/lib/utils";

const SIDEBAR_KEY = "datasafe.sidebar.collapsed";

function useBreadcrumbs() {
  const { t } = useTranslation(["nav", "layout"]);
  const { pathname } = useLocation();

  return useMemo(() => {
    const crumbs: { href: string; label: string }[] = [{ href: "/", label: t("nav:dashboard") }];
    if (pathname === "/") return crumbs;

    const map: Record<string, string> = {
      "/buckets": t("nav:buckets"),
      "/keys": t("nav:access"),
      "/usage": t("nav:usage"),
      "/profile": t("nav:profile"),
      "/gateway": t("nav:gateway"),
      "/cluster": t("nav:cluster"),
      "/federation": t("nav:federation"),
      "/site-replication": t("nav:siteReplication"),
      "/admin/users": t("nav:users"),
      "/admin/tenants": t("nav:tenants"),
      "/admin/teams": t("nav:teams"),
      "/admin/policy": t("nav:policies"),
      "/admin/activity": t("nav:activity"),
      "/admin/webhooks": t("nav:webhooks"),
      "/admin/settings": t("nav:settings"),
    };

    if (pathname.startsWith("/buckets/")) {
      crumbs.push({ href: "/buckets", label: t("nav:buckets") });
      crumbs.push({ href: pathname, label: decodeURIComponent(pathname.slice("/buckets/".length)) });
      return crumbs;
    }
    if (pathname.startsWith("/admin/settings")) {
      crumbs.push({ href: "/admin/settings", label: t("nav:settings") });
      return crumbs;
    }
    const label = map[pathname];
    if (label) crumbs.push({ href: pathname, label });
    return crumbs;
  }, [pathname, t]);
}

export function AppLayout() {
  const { t } = useTranslation(["common", "layout"]);
  const { theme, setTheme } = useTheme();
  const crumbs = useBreadcrumbs();
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem(SIDEBAR_KEY) === "1");
  const [mobileOpen, setMobileOpen] = useState(false);

  useEffect(() => {
    localStorage.setItem(SIDEBAR_KEY, collapsed ? "1" : "0");
  }, [collapsed]);

  useEffect(() => {
    const onResize = () => {
      if (window.innerWidth >= 1024) setMobileOpen(false);
    };
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);

  return (
    <div className="flex h-screen overflow-hidden">
      <div className="hidden lg:flex">
        <Sidebar collapsed={collapsed} onToggle={() => setCollapsed((v) => !v)} />
      </div>

      {mobileOpen && (
        <div className="fixed inset-0 z-40 lg:hidden">
          <button
            type="button"
            className="absolute inset-0 bg-black/40"
            aria-label={t("layout:nav.closeMenu")}
            onClick={() => setMobileOpen(false)}
          />
          <div className="relative z-10 h-full w-72 max-w-[85vw] shadow-xl">
            <Sidebar mobile onNavigate={() => setMobileOpen(false)} />
            <Button
              variant="ghost"
              size="icon"
              className="absolute right-2 top-3 h-8 w-8"
              onClick={() => setMobileOpen(false)}
              aria-label={t("layout:nav.closeMenu")}
            >
              <X className="h-4 w-4" />
            </Button>
          </div>
        </div>
      )}

      <main className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <SecurityBanner />
        <MfaSetupBanner />
        <MfaPolicyBanner />
        <StepUpDialog />
        <div className="app-topbar flex items-center justify-between gap-3 border-b px-4 py-3 lg:px-6">
          <div className="flex min-w-0 items-center gap-3">
            <Button
              variant="outline"
              size="icon"
              className="h-9 w-9 lg:hidden"
              onClick={() => setMobileOpen(true)}
              aria-label={t("layout:nav.openMenu")}
            >
              <Menu className="h-4 w-4" />
            </Button>
            <nav aria-label={t("layout:nav.breadcrumb")} className="hidden min-w-0 items-center gap-1 text-sm text-muted-foreground md:flex">
              {crumbs.map((crumb, index) => (
                <span key={crumb.href} className="flex min-w-0 items-center gap-1">
                  {index > 0 && <span className="text-border">/</span>}
                  <span className={cn("truncate", index === crumbs.length - 1 && "font-medium text-foreground")}>
                    {crumb.label}
                  </span>
                </span>
              ))}
            </nav>
            <div className="min-w-0 flex-1 md:max-w-md">
              <GlobalSearch />
            </div>
          </div>
          <div className="flex items-center gap-2">
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="outline" size="icon" className="h-9 w-9" aria-label={t("common:theme.appearance")}>
                  {theme === "dark" ? <Moon className="h-4 w-4" /> : theme === "light" ? <Sun className="h-4 w-4" /> : <Monitor className="h-4 w-4" />}
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-44">
                <DropdownMenuLabel>{t("common:theme.appearance")}</DropdownMenuLabel>
                <DropdownMenuSeparator />
                <DropdownMenuItem onClick={() => setTheme("light")}>
                  <Sun className="mr-2 h-4 w-4" /> {t("common:theme.light")}
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => setTheme("dark")}>
                  <Moon className="mr-2 h-4 w-4" /> {t("common:theme.dark")}
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => setTheme("system")}>
                  <Monitor className="mr-2 h-4 w-4" /> {t("common:theme.system")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
            <NotificationBell />
            <LanguageSwitcher />
          </div>
        </div>
        <div className="flex-1 overflow-y-auto">
          <div className="mx-auto max-w-7xl p-4 sm:p-6 lg:p-8">
            <Outlet />
          </div>
        </div>
      </main>
    </div>
  );
}
