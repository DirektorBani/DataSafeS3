**[English](../../en/testing/oidc-e2e.md)** | Русский

# OIDC Keycloak E2E (nightly / опционально)

Реальный browser SSO с тестовым realm Keycloak **не** является PR gate. Запуск по расписанию и вручную при доступном Keycloak.

## Когда запускается

| Триггер | Workflow | Spec |
|---------|----------|------|
| PR / CI `main` | [ci.yml](../../../.github/workflows/ci.yml) | 7 regression specs — **без** OIDC Keycloak |
| Nightly (пн 03:00 UTC) + manual | [e2e-oidc.yml](../../../.github/workflows/e2e-oidc.yml) | `e2e/security-oidc-keycloak.spec.ts` |

Workflow поднимает Keycloak и стек DataSafe с включённым OIDC. В Compose по умолчанию `STORAGE_OIDC_ENABLED=false`, поэтому job задаёт лабораторные значения ниже. Без них консоль не показывает **Войти через SSO**, и Playwright ждёт кнопку на `/login`, так и не доходя до Keycloak. Job также подключает контейнер Keycloak к сети Compose и задаёт `STORAGE_OIDC_INTERNAL_ISSUER=http://datasafe-keycloak-ci:8080/realms/datasafe`, чтобы обмен кода не зависел от hairpin на опубликованный порт 8180.

## Локальный запуск

1. Keycloak: `scripts\start-keycloak-test.cmd`.
2. Stack на `http://localhost:8080` с настроенным OIDC (те же значения, что в [LDAP и SSO для тестирования](../integrations/ldap-keycloak-standalone.md)):

```env
STORAGE_DEV=true
STORAGE_OIDC_ENABLED=true
STORAGE_OIDC_ISSUER=http://localhost:8180/realms/datasafe
STORAGE_OIDC_INTERNAL_ISSUER=http://host.docker.internal:8180/realms/datasafe
# CI подключает Keycloak к сети Compose и использует:
# STORAGE_OIDC_INTERNAL_ISSUER=http://datasafe-keycloak-ci:8080/realms/datasafe
STORAGE_OIDC_CLIENT_ID=datasafe-console
STORAGE_OIDC_CLIENT_SECRET=datasafe-console-secret
STORAGE_OIDC_REDIRECT_URL=http://localhost:8080/api/v1/auth/oidc/callback
```

`GET /api/v1/auth/oidc/config` должен вернуть `"enabled": true` и `"issuer_reachable": true`. Клиент Keycloak разрешает `http://localhost:8080/*`, поэтому консоль и Playwright открывайте как `localhost`, не `127.0.0.1`.

3. `E2E_OIDC_KEYCLOAK=1`, `KEYCLOAK_URL=http://127.0.0.1:8180`, `PLAYWRIGHT_BASE_URL=http://localhost:8080`, затем `npx playwright test e2e/security-oidc-keycloak.spec.ts`.

Spec с тегом `@nightly` **пропускается** без `E2E_OIDC_KEYCLOAK=1`.

## Политика по флейкам

- **Не блокирует merge** — зависимость от тайминга Keycloak, redirect и cookies.
- **Повторы:** re-run nightly вручную; не добавлять Keycloak в PR CI без стабильного IdP fixture.
- **Падения:** разбор в nightly; исправлять до релиза, но не откатывать несвязанные PR только из‑за optional OIDC red.
