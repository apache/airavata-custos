# Apache Airavata Custos — Security Audit Report

**Audit Type:** Read-Only Static & Configuration Security Audit  
**Target Repository:** `airavata-custos`  
**Date:** 2026-12-30  

---

## Executive Summary

A read-only security audit was performed across the Go core API and connectors, the Next.js (`web/`) portal, the C/C++ `CILogon-SSH-PAM` extension, the `SSH-Certificate-Signer` service, and Terraform/Docker Compose infrastructure configurations.

Overall, the core Go API demonstrates strong defensive architecture—including centralized route policy enforcement, OIDC JWT verification with issuer/audience pinning, parameterized SQL queries, and `404`-masked scoped authorization checks to prevent IDOR enumeration. However, **two High-severity** and **four Medium-severity** issues were identified that should be addressed prior to production deployment:

1. **OIDC `email_verified` gate disabled** in `matchPendingByEmail`, allowing unverified email claims to hijack `PENDING` user accounts.
2. **Unescaped LDAP filter interpolation** in `CILogon-SSH-PAM`, creating an LDAP injection vector.
3. **Missing upstream origin validation** in the Next.js BFF proxy (`/api/v1/[...path]`).
4. **Missing explicit LDAP TLS verification and uninitialized pointer/secret-zeroing issues** in `ldapquery.c`.
5. **Weak minimum length (`8` chars)** for `NEXTAUTH_SECRET`.
6. **EOL HashiCorp Vault (`1.11.0`) and permissive Terraform defaults**.

---

## Prioritized Findings

| Severity | File:Line | Issue | Impact | Concrete Fix |
| :--- | :--- | :--- | :--- | :--- |
| **High** | [identity_resolver.go:162-167](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/pkg/service/identity_resolver.go#L162-L167) | **OIDC `email_verified` check commented out** | Account takeover of `PENDING` users (including pre-provisioned admins/PIs) via unverified email claims. | Restore `if !claims.EmailVerified \|\| claims.Email == ""` in `matchPendingByEmail`. |
| **High** | [pam_oauth2_device.cpp:481-487](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/extensions/CILogon-SSH-PAM/src/pam_oauth2_device.cpp#L481-L487), [654-668](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/extensions/CILogon-SSH-PAM/src/pam_oauth2_device.cpp#L654-L668) | **Unescaped LDAP filter interpolation (LDAP Injection)** | Attackers supplying LDAP metacharacters in `username_remote` or `local_user` can alter LDAP search filters to bypass authorization/preauth. | RFC 4515-escape `username_remote` and `local_user` before formatting into `ldap_filter` and `ldap_preauth`. |
| **Medium** | [route.ts:30-33](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/web/src/app/api/v1/%5B...path%5D/route.ts#L30-L33) | **Missing upstream origin validation in BFF proxy** | If `path` resolves to a protocol-relative URL (`//attacker.example/...`), `new URL` targets the external host and leaks the `Authorization: Bearer` token. | Assert `upstreamUrl.origin === new URL(serverEnv.CUSTOS_CORE_API_BASE_URL).origin` and reject empty/traversal segments. |
| **Medium** | [ldapquery.c:42-99](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/extensions/CILogon-SSH-PAM/src/include/ldapquery.c#L42-L99), [143-193](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/extensions/CILogon-SSH-PAM/src/include/ldapquery.c#L143-L193) | **No explicit LDAP TLS cert verification, uninitialized `res`, unzeroed bind password** | Relies on OS OpenLDAP defaults for TLS; `ldap_msgfree(res)` on failed search can free an uninitialized pointer; bind password lingers in freed heap memory. | Initialize `LDAPMessage *res = NULL`, set `LDAP_OPT_X_TLS_REQUIRE_CERT` to `LDAP_OPT_X_TLS_DEMAND` for `ldaps://`, and `explicit_bzero` `passwd_local` before `free`. |
| **Medium** | [env.ts:21](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/web/src/lib/env.ts#L21) | **Weak minimum length for `NEXTAUTH_SECRET`** | Allows startup with an 8-character JWE session encryption/signing secret. | Enforce `z.string().min(32)` in `serverSchema`. |
| **Medium** | [terraform.tfvars:53](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/dev-ops/terraform/aws/terraform.tfvars#L53), [variables.tf:157-218](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/dev-ops/terraform/aws/variables.tf#L157-L218) | **EOL Vault version & permissive Terraform defaults** | `vault_version = "1.11.0"` is EOL with known CVEs; `deletion_protection = false` and `alb_destroy_log_bucket = true` risk accidental data/log loss. | Upgrade `vault_version`, enable `deletion_protection`, set `alb_destroy_log_bucket = false`, and restrict ingress CIDRs. |
| **Low** | [package.json:33](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/web/package.json#L33), [requirements.txt:1](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/connectors/ACCESS/AMIE-Processor/mock-server/requirements.txt#L1) | **Pre-release auth dependency & unpinned Python mock dependency** | `next-auth` v5 beta (`5.0.0-beta.32`) may ship breaking/security updates; unpinned `flask` in mock server is non-reproducible. | Track `next-auth` v5 updates and pin `flask==<version>` in `requirements.txt`. |
| **Low** | [federated-sign-in/route.ts:24-26](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/web/src/app/api/auth/federated-sign-in/route.ts#L24-L26) | **GET-triggered OIDC sign-in** | Enables login CSRF by forcing a victim's browser to start an OIDC login via a cross-site `GET` request. | Prefer `POST` with CSRF protection or explicitly validate `callbackUrl` as a relative path. |
| **Info** | [docker-compose.yml:29-178](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/dev-ops/compose/docker-compose.yml#L29-L178), [signer/config.yaml:29-37](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/dev-ops/compose/signer/config.yaml#L29-L37), [openbao-init.sh:26](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/dev-ops/compose/openbao/init/openbao-init.sh#L26) | **Dev-only hardcoded/default credentials** | `admin` passwords, `00000000-0000-0000-0000-000000000000` OpenBao root token, and `sslmode: disable` bound to `127.0.0.1`. | Keep strictly isolated to local development; override all secrets and enforce TLS in production. |

---

## Detailed Findings & Remediation

### 1. [HIGH] OIDC `email_verified` Gate Disabled
- **Location:** [identity_resolver.go:162-167](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/pkg/service/identity_resolver.go#L162-L167)
- **Detail:** In `matchPendingByEmail`, the check requiring `claims.EmailVerified` is commented out due to a test issuer/LDAP provisioner workaround:
  ```go
  // TODO: restore the email_verified gate once the CILogon test issuer +
  // COmanage LDAP provisioner start returning email_verified=true.
  // if !claims.EmailVerified || claims.Email == "" {
  if claims.Email == "" {
      return nil, identity.ErrEmailNotVerified
  }
  ```
- **Risk:** Any authenticated OIDC user whose unverified `email` claim matches a `PENDING` user's email can complete onboarding and bind their `oidc_sub` to that account.
- **Remediation:** Restore `if !claims.EmailVerified || claims.Email == ""` immediately. If test environments require unverified claims, gate that behavior behind an explicit, non-default development-only config flag that is rejected in production.

### 2. [HIGH] LDAP Filter Injection in `CILogon-SSH-PAM`
- **Location:** [pam_oauth2_device.cpp:481-487](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/extensions/CILogon-SSH-PAM/src/pam_oauth2_device.cpp#L481-L487), [654-668](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/extensions/CILogon-SSH-PAM/src/pam_oauth2_device.cpp#L654-L668)
- **Detail:** Both `username_remote` (from OIDC userinfo) and `local_user` are formatted directly into `config.ldap_filter` and `config.ldap_preauth` using `snprintf` without LDAP filter escaping.
- **Risk:** Malicious characters (`*`, `(`, `)`, `\`, NUL) can alter filter logic, potentially bypassing LDAP authorization or preauth checks.
- **Remediation:** Implement an RFC 4515 LDAP filter escaping helper and apply it to `username_remote` and `local_user` before `snprintf` (and recompute buffer length after escaping).

### 3. [MEDIUM] Missing Upstream Origin Validation in Next.js BFF Proxy
- **Location:** [route.ts:30-33](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/web/src/app/api/v1/%5B...path%5D/route.ts#L30-L33)
- **Detail:** `new URL(upstreamPath, serverEnv.CUSTOS_CORE_API_BASE_URL)` is called without checking that `upstreamUrl.origin` matches the configured backend origin.
- **Remediation:**
  ```ts
  const baseUrl = new URL(serverEnv.CUSTOS_CORE_API_BASE_URL);
  if (upstreamUrl.origin !== baseUrl.origin) {
    return NextResponse.json({ code: "invalid_path", message: "Invalid upstream path" }, { status: 400 });
  }
  ```

### 4. [MEDIUM] LDAP TLS Verification, Uninitialized `res`, and Password Memory Hygiene
- **Location:** [ldapquery.c:42-99](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/extensions/CILogon-SSH-PAM/src/include/ldapquery.c#L42-L99), [143-193](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/extensions/CILogon-SSH-PAM/src/include/ldapquery.c#L143-L193)
- **Remediation:**
  - Initialize `LDAPMessage *res = NULL;` in both `ldap_check_attr` and `ldap_bool_query`, and guard `if (res) ldap_msgfree(res);`.
  - Explicitly set `LDAP_OPT_X_TLS_REQUIRE_CERT` to `LDAP_OPT_X_TLS_DEMAND` when using `ldaps://`.
  - Scrub `passwd_local` with `explicit_bzero(passwd_local, cred.bv_len)` before `free(passwd_local)`.

### 5. [MEDIUM] Weak Minimum Length for `NEXTAUTH_SECRET`
- **Location:** [env.ts:21](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/web/src/lib/env.ts#L21)
- **Remediation:** Change `NEXTAUTH_SECRET: z.string().min(8)` to `z.string().min(32)`.

### 6. [MEDIUM] EOL Vault Version & Permissive Terraform Defaults
- **Location:** [terraform.tfvars:53](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/dev-ops/terraform/aws/terraform.tfvars#L53), [variables.tf:157-218](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/dev-ops/terraform/aws/variables.tf#L157-L218)
- **Remediation:** Update `vault_version` to a supported release, set `deletion_protection = true` and `alb_destroy_log_bucket = false` as defaults for production environments, and narrow `http_ingress_cidr_blocks` / `https_ingress_cidr_blocks` where appropriate.

---

## Positive Security Controls Observed

- **Centralized Authorization & Anti-Enumeration:** `identity.Router` ([middleware.go](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/pkg/identity/middleware.go)) enforces OIDC JWT verification (`go-oidc/v3`), blocks service accounts from user-scoped routes (`refuseServiceAccounts`), and uses `RequireScoped` policies ([route_policy.go](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/internal/server/route_policy.go)) that return `404` on unauthorized access.
- **SQL & XSS Hygiene:** Core stores and connectors use parameterized queries (`$1`, `$2`, `Rebind`). No `dangerouslySetInnerHTML`, `innerHTML`, or `eval` sinks were found in `web/src`.
- **Session Cookie Hardening:** NextAuth session cookies ([auth.ts](file:///c:/Users/krsan/Desktop/Apache%20Airavata%20Custos%20Security/airavata-custos/web/src/shared/auth/auth.ts)) use `httpOnly: true`, `sameSite: "lax"`, and `secure: true` in production, keeping OIDC tokens server-side.
- **SSH Signer Controls:** `SSH-Certificate-Signer` validates principal regexes, blocks reserved usernames (e.g., `root`), enforces constant-time service token comparison (`subtle.ConstantTimeCompare`), sets security headers, and caps request body sizes.

---

## Scanners Not Run

The following tools were unavailable or could not be executed in this environment:
- `semgrep` (not installed)
- `gitleaks` (not installed)
- `govulncheck` / `go` toolchain (not installed)
- `pip-audit` (not installed)
- `trivy` (not installed)
- `npm audit` / `pnpm audit` (network disabled in sandbox; `web/` uses `pnpm-lock.yaml`)
