**[Русский](../../ru/testing/oidc-e2e.md)** | English

# OIDC Keycloak E2E (nightly / optional)

A real browser SSO against a test Keycloak realm is not a pull-request gate. It runs on a schedule and by hand when Keycloak is up.

## When it runs

| Trigger | Workflow | Spec |
|---------|----------|------|
| PR / CI on `main` | [ci.yml](../../../.github/workflows/ci.yml) | regression specs, without OIDC Keycloak |
| Nightly (Monday 03:00 UTC) and manual | [e2e-oidc.yml](../../../.github/workflows/e2e-oidc.yml) | `e2e/security-oidc-keycloak.spec.ts` |

The workflow starts Keycloak, then starts the DataSafe stack with OIDC enabled. Compose defaults leave `STORAGE_OIDC_ENABLED=false`, so the job sets the lab values below. Without them the console never renders **Sign in with SSO**, and Playwright times out on `/login` before Keycloak is reached. The job also joins the Keycloak container to the Compose network and sets `STORAGE_OIDC_INTERNAL_ISSUER` to `http://datasafe-keycloak-ci:8080/realms/datasafe` so token exchange does not depend on host-gateway hairpin to published port 8180.

## Local run

1. Keycloak: `scripts\start-keycloak-test.cmd`.
2. Stack on `http://localhost:8080` with OIDC configured (same values as [LDAP and SSO for testing](../integrations/ldap-keycloak-standalone.md)):

```env
STORAGE_DEV=true
STORAGE_OIDC_ENABLED=true
STORAGE_OIDC_ISSUER=http://localhost:8180/realms/datasafe
STORAGE_OIDC_INTERNAL_ISSUER=http://host.docker.internal:8180/realms/datasafe
# CI joins Keycloak to the Compose network and uses:
# STORAGE_OIDC_INTERNAL_ISSUER=http://datasafe-keycloak-ci:8080/realms/datasafe
STORAGE_OIDC_CLIENT_ID=datasafe-console
STORAGE_OIDC_CLIENT_SECRET=datasafe-console-secret
STORAGE_OIDC_REDIRECT_URL=http://localhost:8080/api/v1/auth/oidc/callback
```

`GET /api/v1/auth/oidc/config` must return `"enabled": true` and `"issuer_reachable": true`. The Keycloak client allows `http://localhost:8080/*`, so open the console and Playwright as `localhost`, not `127.0.0.1`.

3. `E2E_OIDC_KEYCLOAK=1`, `KEYCLOAK_URL=http://127.0.0.1:8180`, `PLAYWRIGHT_BASE_URL=http://localhost:8080`, then `npx playwright test e2e/security-oidc-keycloak.spec.ts`.

A spec tagged `@nightly` is skipped unless `E2E_OIDC_KEYCLOAK=1`.

## Flakes

- It does not block a merge. Timing depends on Keycloak, the redirect, and cookies.
- Re-run the nightly job by hand. Do not add Keycloak to pull-request CI without a stable identity fixture.
- Investigate failures on the nightly run and fix them before a release. Do not revert an unrelated pull request only because this optional check is red.
