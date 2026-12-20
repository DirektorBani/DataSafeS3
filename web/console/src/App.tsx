import { lazy, Suspense } from "react";
import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { useAuth } from "@/hooks/use-auth";
import { AppLayout } from "@/layouts/app-layout";
import { LoginPage } from "@/pages/login";
import { PageSkeleton } from "@/components/page-skeleton";
import { api, isMfaSetupRequired } from "@/lib/api";

const SetupPage = lazy(() => import("@/pages/setup").then((m) => ({ default: m.SetupPage })));
const DashboardPage = lazy(() => import("@/pages/dashboard").then((m) => ({ default: m.DashboardPage })));
const BucketsPage = lazy(() => import("@/pages/buckets").then((m) => ({ default: m.BucketsPage })));
const BucketDetailPage = lazy(() => import("@/pages/bucket-detail").then((m) => ({ default: m.BucketDetailPage })));
const AccessKeysPage = lazy(() => import("@/pages/access-keys").then((m) => ({ default: m.AccessKeysPage })));
const PolicyPage = lazy(() => import("@/pages/policy").then((m) => ({ default: m.PolicyPage })));
const ActivityPage = lazy(() => import("@/pages/activity").then((m) => ({ default: m.ActivityPage })));
const UsagePage = lazy(() => import("@/pages/usage").then((m) => ({ default: m.UsagePage })));
const UsersPage = lazy(() => import("@/pages/users").then((m) => ({ default: m.UsersPage })));
const WebhooksPage = lazy(() => import("@/pages/webhooks").then((m) => ({ default: m.WebhooksPage })));
const SettingsLayout = lazy(() => import("@/components/settings/SettingsLayout").then((m) => ({ default: m.SettingsLayout })));
const BucketSettingsPage = lazy(() => import("@/pages/settings-buckets").then((m) => ({ default: m.BucketSettingsPage })));
const AdministratorSettingsPage = lazy(() => import("@/pages/settings-system").then((m) => ({ default: m.AdministratorSettingsPage })));
const SecuritySettingsPage = lazy(() => import("@/pages/settings-security").then((m) => ({ default: m.SecuritySettingsPage })));
const EventDeliveryPage = lazy(() => import("@/pages/settings-events").then((m) => ({ default: m.EventDeliveryPage })));
const KMSSettingsPage = lazy(() => import("@/pages/settings-kms").then((m) => ({ default: m.KMSSettingsPage })));
const MigrateSettingsPage = lazy(() => import("@/pages/settings-migrate").then((m) => ({ default: m.MigrateSettingsPage })));
const IntegritySettingsPage = lazy(() => import("@/pages/settings-integrity").then((m) => ({ default: m.IntegritySettingsPage })));
const ProfilePage = lazy(() => import("@/pages/profile").then((m) => ({ default: m.ProfilePage })));
const GatewayPage = lazy(() => import("@/pages/gateway").then((m) => ({ default: m.GatewayPage })));
const FederationPage = lazy(() => import("@/pages/federation").then((m) => ({ default: m.FederationPage })));
const ClusterPage = lazy(() => import("@/pages/cluster").then((m) => ({ default: m.ClusterPage })));
const SiteReplicationPage = lazy(() => import("@/pages/site-replication").then((m) => ({ default: m.SiteReplicationPage })));
const TenantsPage = lazy(() => import("@/pages/tenants").then((m) => ({ default: m.TenantsPage })));
const TeamsPage = lazy(() => import("@/pages/teams").then((m) => ({ default: m.TeamsPage })));
const PublicSharePage = lazy(() => import("@/pages/public-share").then((m) => ({ default: m.PublicSharePage })));

function AdminRoute({ children }: { children: React.ReactNode }) {
  const { isAdmin } = useAuth();
  if (!isAdmin) return <Navigate to="/" replace />;
  return <>{children}</>;
}

function TenantAdminRoute({ children }: { children: React.ReactNode }) {
  const { isAdmin, isTenantAdmin } = useAuth();
  if (!isAdmin && !isTenantAdmin) return <Navigate to="/" replace />;
  return <>{children}</>;
}

function ProtectedRoute({ children }: { children: React.ReactNode }) {
  const { authed } = useAuth();
  if (!authed) return <Navigate to="/login" replace />;
  return <>{children}</>;
}

function useSetupStatus() {
  return useQuery({
    queryKey: ["setup-status"],
    queryFn: () => api.getSetupStatus(),
    staleTime: 10_000,
  });
}

function RequireMfaSetup({ children }: { children: React.ReactNode }) {
  const location = useLocation();
  const { data: me, isLoading } = useQuery({
    queryKey: ["me"],
    queryFn: () => api.getMe(),
    staleTime: 15_000,
  });
  if (isLoading) return <PageSkeleton />;
  const required = isMfaSetupRequired() || me?.mfa_setup_required;
  if (required && !me?.mfa_enabled && location.pathname !== "/profile") {
    return <Navigate to="/profile" replace />;
  }
  return <>{children}</>;
}

function RequireSetupComplete({ children }: { children: React.ReactNode }) {
  const { isAdmin } = useAuth();
  const { data, isLoading } = useSetupStatus();
  if (isLoading) return <PageSkeleton />;
  if (isAdmin && data?.needs_setup) {
    return <Navigate to="/setup" replace />;
  }
  return <>{children}</>;
}

function PostLoginRedirect() {
  const { isAdmin } = useAuth();
  const { data, isLoading } = useSetupStatus();
  if (isLoading) return <PageSkeleton />;
  if (isAdmin && data?.needs_setup) {
    return <Navigate to="/setup" replace />;
  }
  return <Navigate to="/" replace />;
}

function SetupRoute() {
  const { data, isLoading } = useSetupStatus();
  if (isLoading) return <PageSkeleton />;
  if (!data?.needs_setup && !data?.needs_password_change) {
    return <Navigate to="/" replace />;
  }
  return <SetupPage />;
}

function LazyPage({ children }: { children: React.ReactNode }) {
  return <Suspense fallback={<PageSkeleton />}>{children}</Suspense>;
}

export function App() {
  const { authed } = useAuth();

  return (
    <Routes>
      <Route
        path="/login"
        element={authed ? <PostLoginRedirect /> : <LoginPage />}
      />
      <Route
        path="/setup"
        element={
          <ProtectedRoute>
            <LazyPage>
              <SetupRoute />
            </LazyPage>
          </ProtectedRoute>
        }
      />
      <Route
        path="/share/:token"
        element={
          <LazyPage>
            <PublicSharePage />
          </LazyPage>
        }
      />
      <Route
        element={
          <ProtectedRoute>
            <RequireSetupComplete>
              <RequireMfaSetup>
                <AppLayout />
              </RequireMfaSetup>
            </RequireSetupComplete>
          </ProtectedRoute>
        }
      >
        <Route index element={<LazyPage><DashboardPage /></LazyPage>} />
        <Route path="buckets" element={<LazyPage><BucketsPage /></LazyPage>} />
        <Route path="buckets/:bucketName" element={<LazyPage><BucketDetailPage /></LazyPage>} />
        <Route path="keys" element={<LazyPage><AccessKeysPage /></LazyPage>} />
        <Route path="usage" element={<LazyPage><UsagePage /></LazyPage>} />
        <Route path="profile" element={<LazyPage><ProfilePage /></LazyPage>} />
        <Route path="federation" element={<AdminRoute><LazyPage><FederationPage /></LazyPage></AdminRoute>} />
        <Route path="cluster" element={<AdminRoute><LazyPage><ClusterPage /></LazyPage></AdminRoute>} />
        <Route
          path="site-replication"
          element={
            <AdminRoute>
              <LazyPage>
                <SiteReplicationPage />
              </LazyPage>
            </AdminRoute>
          }
        />
        <Route
          path="admin/policy"
          element={
            <AdminRoute>
              <LazyPage>
                <PolicyPage />
              </LazyPage>
            </AdminRoute>
          }
        />
        <Route
          path="admin/activity"
          element={
            <AdminRoute>
              <LazyPage>
                <ActivityPage />
              </LazyPage>
            </AdminRoute>
          }
        />
        <Route path="policy" element={<Navigate to="/admin/policy" replace />} />
        <Route path="activity" element={<Navigate to="/admin/activity" replace />} />
        <Route
          path="admin/users"
          element={
            <AdminRoute>
              <LazyPage>
                <UsersPage />
              </LazyPage>
            </AdminRoute>
          }
        />
        <Route
          path="admin/webhooks"
          element={
            <AdminRoute>
              <LazyPage>
                <WebhooksPage />
              </LazyPage>
            </AdminRoute>
          }
        />
        <Route
          path="admin/teams"
          element={
            <AdminRoute>
              <LazyPage>
                <TeamsPage />
              </LazyPage>
            </AdminRoute>
          }
        />
        <Route
          path="admin/tenants"
          element={
            <TenantAdminRoute>
              <LazyPage>
                <TenantsPage />
              </LazyPage>
            </TenantAdminRoute>
          }
        />
        <Route
          path="gateway"
          element={
            <AdminRoute>
              <LazyPage>
                <GatewayPage />
              </LazyPage>
            </AdminRoute>
          }
        />
        <Route
          path="admin/gateway"
          element={<Navigate to="/gateway" replace />}
        />
        <Route
          path="admin/settings"
          element={
            <AdminRoute>
              <LazyPage>
                <SettingsLayout />
              </LazyPage>
            </AdminRoute>
          }
        >
          <Route index element={<Navigate to="buckets" replace />} />
          <Route path="buckets" element={<LazyPage><BucketSettingsPage /></LazyPage>} />
          <Route path="system" element={<LazyPage><AdministratorSettingsPage /></LazyPage>} />
          <Route path="security" element={<LazyPage><SecuritySettingsPage /></LazyPage>} />
          <Route path="events" element={<LazyPage><EventDeliveryPage /></LazyPage>} />
          <Route path="kms" element={<LazyPage><KMSSettingsPage /></LazyPage>} />
          <Route path="migrate" element={<LazyPage><MigrateSettingsPage /></LazyPage>} />
          <Route path="integrity" element={<LazyPage><IntegritySettingsPage /></LazyPage>} />
        </Route>
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
