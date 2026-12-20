import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import enCommon from "@/locales/en/common.json";
import enNav from "@/locales/en/nav.json";
import enLogin from "@/locales/en/login.json";
import enSetup from "@/locales/en/setup.json";
import enProfile from "@/locales/en/profile.json";
import enDashboard from "@/locales/en/dashboard.json";
import enBuckets from "@/locales/en/buckets.json";
import enBucketDetail from "@/locales/en/bucketDetail.json";
import enUsers from "@/locales/en/users.json";
import enSettings from "@/locales/en/settings.json";
import enTenants from "@/locales/en/tenants.json";
import enTeams from "@/locales/en/teams.json";
import enPolicy from "@/locales/en/policy.json";
import enUsage from "@/locales/en/usage.json";
import enAccess from "@/locales/en/access.json";
import enFederation from "@/locales/en/federation.json";
import enPublicShare from "@/locales/en/publicShare.json";
import enCluster from "@/locales/en/cluster.json";
import enSiteRepl from "@/locales/en/siteRepl.json";
import enWebhooks from "@/locales/en/webhooks.json";
import enActivity from "@/locales/en/activity.json";
import enGateway from "@/locales/en/gateway.json";
import enComingSoon from "@/locales/en/comingSoon.json";
import enAdminSettings from "@/locales/en/adminSettings.json";
import enLayout from "@/locales/en/layout.json";
import enSearch from "@/locales/en/search.json";
import enPolicyBuilder from "@/locales/en/policyBuilder.json";
import enNotifications from "@/locales/en/notifications.json";
import enEncryption from "@/locales/en/encryption.json";
import enKms from "@/locales/en/kms.json";
import enMigrate from "@/locales/en/migrate.json";
import enIntegrity from "@/locales/en/integrity.json";
import ruCommon from "@/locales/ru/common.json";
import ruNav from "@/locales/ru/nav.json";
import ruLogin from "@/locales/ru/login.json";
import ruSetup from "@/locales/ru/setup.json";
import ruProfile from "@/locales/ru/profile.json";
import ruDashboard from "@/locales/ru/dashboard.json";
import ruBuckets from "@/locales/ru/buckets.json";
import ruBucketDetail from "@/locales/ru/bucketDetail.json";
import ruUsers from "@/locales/ru/users.json";
import ruSettings from "@/locales/ru/settings.json";
import ruTenants from "@/locales/ru/tenants.json";
import ruTeams from "@/locales/ru/teams.json";
import ruPolicy from "@/locales/ru/policy.json";
import ruUsage from "@/locales/ru/usage.json";
import ruAccess from "@/locales/ru/access.json";
import ruFederation from "@/locales/ru/federation.json";
import ruPublicShare from "@/locales/ru/publicShare.json";
import ruCluster from "@/locales/ru/cluster.json";
import ruSiteRepl from "@/locales/ru/siteRepl.json";
import ruWebhooks from "@/locales/ru/webhooks.json";
import ruActivity from "@/locales/ru/activity.json";
import ruGateway from "@/locales/ru/gateway.json";
import ruComingSoon from "@/locales/ru/comingSoon.json";
import ruAdminSettings from "@/locales/ru/adminSettings.json";
import ruLayout from "@/locales/ru/layout.json";
import ruSearch from "@/locales/ru/search.json";
import ruPolicyBuilder from "@/locales/ru/policyBuilder.json";
import ruNotifications from "@/locales/ru/notifications.json";
import ruEncryption from "@/locales/ru/encryption.json";
import ruKms from "@/locales/ru/kms.json";
import ruMigrate from "@/locales/ru/migrate.json";
import ruIntegrity from "@/locales/ru/integrity.json";
import { detectInitialLocale, SUPPORTED_LOCALES } from "./locale";

export {
  LOCALE_KEY,
  SUPPORTED_LOCALES,
  detectInitialLocale,
  getStoredLocale,
  normalizeLocale,
  setStoredLocale,
  supportedLocale,
  type AppLocale,
} from "./locale";

const namespaces = [
  "common",
  "nav",
  "login",
  "setup",
  "profile",
  "dashboard",
  "buckets",
  "bucketDetail",
  "users",
  "settings",
  "tenants",
  "teams",
  "policy",
  "usage",
  "access",
  "federation",
  "publicShare",
  "cluster",
  "siteRepl",
  "webhooks",
  "activity",
  "gateway",
  "comingSoon",
  "adminSettings",
  "layout",
  "search",
  "policyBuilder",
  "notifications",
  "encryption",
  "kms",
  "migrate",
  "integrity",
] as const;

const initialLocale = detectInitialLocale();
if (typeof document !== "undefined") {
  document.documentElement.lang = initialLocale;
}

const enResources = {
  common: enCommon,
  nav: enNav,
  login: enLogin,
  setup: enSetup,
  profile: enProfile,
  dashboard: enDashboard,
  buckets: enBuckets,
  bucketDetail: enBucketDetail,
  users: enUsers,
  settings: enSettings,
  tenants: enTenants,
  teams: enTeams,
  policy: enPolicy,
  usage: enUsage,
  access: enAccess,
  federation: enFederation,
  publicShare: enPublicShare,
  cluster: enCluster,
  siteRepl: enSiteRepl,
  webhooks: enWebhooks,
  activity: enActivity,
  gateway: enGateway,
  comingSoon: enComingSoon,
  adminSettings: enAdminSettings,
  layout: enLayout,
  search: enSearch,
  policyBuilder: enPolicyBuilder,
  notifications: enNotifications,
  encryption: enEncryption,
  kms: enKms,
  migrate: enMigrate,
  integrity: enIntegrity,
};

void i18n.use(initReactI18next).init({
  resources: {
    en: enResources,
    ru: {
      common: ruCommon,
      nav: ruNav,
      login: ruLogin,
      setup: ruSetup,
      profile: ruProfile,
      dashboard: ruDashboard,
      buckets: ruBuckets,
      bucketDetail: ruBucketDetail,
      users: ruUsers,
      settings: ruSettings,
      tenants: ruTenants,
      teams: ruTeams,
      policy: ruPolicy,
      usage: ruUsage,
      access: ruAccess,
      federation: ruFederation,
      publicShare: ruPublicShare,
      cluster: ruCluster,
      siteRepl: ruSiteRepl,
      webhooks: ruWebhooks,
      activity: ruActivity,
      gateway: ruGateway,
      comingSoon: ruComingSoon,
      adminSettings: ruAdminSettings,
      layout: ruLayout,
      search: ruSearch,
      policyBuilder: ruPolicyBuilder,
      notifications: ruNotifications,
      encryption: ruEncryption,
      kms: ruKms,
      migrate: ruMigrate,
      integrity: ruIntegrity,
    },
  },
  lng: initialLocale,
  fallbackLng: "en",
  supportedLngs: [...SUPPORTED_LOCALES],
  nonExplicitSupportedLngs: true,
  load: "languageOnly",
  returnEmptyString: false,
  defaultNS: "common",
  ns: [...namespaces],
  interpolation: { escapeValue: false },
});

export default i18n;
