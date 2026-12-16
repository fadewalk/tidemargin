# Identity and access

TideMargin enables authentication by default. Only an embedded use that explicitly skips `WithAuth` runs in demo mode without auth; the normal binary does not.

## Authentication paths

### Local accounts

- With an empty user table, `/api/auth/status` returns `setupRequired: true` and `setupTokenRequired: true`.
- The first admin is created through `/api/auth/setup`, which only works while the table is empty and requires `setupToken` in the request body.
- Token source: `TIDEMARGIN_SETUP_TOKEN` / `-setup-token`. When unset, the binary generates a random token on first start while no account exists and prints it to the log (`setup token: ...`). Missing or wrong tokens return `403 setup_token_invalid`; the endpoint closes after setup completes.
- Passwords are bcrypt hashes (cost 12), minimum 10 characters.
- Local accounts **never** fall back to LDAP. If a local username exists, a wrong password is a failure; TideMargin does not retry the same password against the directory.

### LDAP / AD

- Optional service bind, unique user search, then a user bind to verify the password.
- First login creates a local mapping with `viewer`; users listed in `TIDEMARGIN_LDAP_ADMIN_USERS` map to `admin` on first login.
- Bind passwords are read from environment variables only; they are not stored in SQLite, the image or the API.
- `TIDEMARGIN_LDAP_INSECURE_SKIP_VERIFY` is for labs only. Production must validate the directory certificate.

### Sessions

| Item | Behavior |
|---|---|
| Cookie | `tidemargin_session`, HttpOnly, SameSite=Lax |
| Default lifetime | 12 hours |
| Remember me | 7 days |
| Secure | set when HTTPS or `X-Forwarded-Proto: https` |
| Revocation | disable user, reset password or logout |
| Storage | only the SHA-256 of the token is stored |

## RBAC

| Capability | admin | editor | viewer |
|---|:---:|:---:|:---:|
| View overview / resources / reviews / reports | ✓ | ✓ | ✓ |
| Manage sources | ✓ | ✓ | — |
| Manage resources | ✓ | ✓ | — |
| Change instance settings | ✓ | — | — |
| Create, edit, submit, execute reviews | ✓ | ✓ | — |
| Approve / reject reviews | ✓ | — | — |
| Manage users | ✓ | — | — |
| Read audit log | ✓ | — | — |

Permissions: `view`, `sources:manage`, `resources:manage`, `settings:manage`, `users:manage`, `reviews:write`, `reviews:approve`, `audit:read`.

The last enabled admin cannot be demoted, disabled or deleted. The server enforces this, not the UI.

## Request protections

- Every write validates the same-origin `Origin`.
- CORS is not opened to `*` by default.
- Login failures do not disclose whether the account exists.
- Login throttling: five failures for the same account + connecting peer within five minutes return `429` with `Retry-After`. The peer comes from `RemoteAddr`, never the spoofable `X-Forwarded-For`. A successful login clears only that account's counter. Counters are in memory and reset on restart; behind a reverse proxy this becomes a per-account limit.
- The audit table is append-only; there is no delete endpoint.
- Review transitions append to the timeline; draft edits also append an “updated draft” event instead of silently rewriting history.

## Audit events

`audit_events` records setup, login success/failure, logout, user changes, source/resource/settings changes, and every review transition.

Admins can read it in **Users & permissions → Audit**, or via `GET /api/audit?limit=`.

## Secrets

| Secret | Storage |
|---|---|
| Local password | bcrypt hash in SQLite |
| Session token | SHA-256 in SQLite |
| LDAP bind password | environment / Secret |
| Prometheus credentials | environment variable; database stores only the variable name |
| Future Kubernetes / cloud credentials | environment or workload identity, never the database |

## Deployment boundaries

- **Single tenant**: no multi-tenancy in the current model.
- **Read-only by default**: TideMargin does not write to monitored systems; executing a review does not call a scaling API.
- **Least privilege**: read-only Prometheus account, read-only Kubernetes ClusterRole, read-only LDAP search account.
- **First-run setup**: guarded by a one-time setup token; still complete it on a trusted network and keep reverse-proxy access control in front.
- **HTTPS**: terminate TLS at the proxy and pass `X-Forwarded-Proto`.

Report vulnerabilities privately following [SECURITY.md](https://github.com/fadewalk/tidemargin/blob/main/SECURITY.md). Do not open a public issue.
