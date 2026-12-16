# TideMargin Helm chart

```bash
helm repo add tidemargin ... # not published as a repo yet; install from a checkout:
helm install tidemargin ./deploy/helm/tidemargin \
  --namespace tidemargin --create-namespace
```

The default image is `ghcr.io/fadewalk/tidemargin:<chart appVersion>`. After
installation, read the release notes for the `port-forward` command and where
to find the first-run setup token. Full options and production notes live in
[docs/deployment.md](../../../docs/deployment.md).

Key values:

| Value | Default | Notes |
|---|---|---|
| `image.repository` / `image.tag` | `ghcr.io/fadewalk/tidemargin` / chart appVersion | use your own registry mirror if needed |
| `persistence.enabled` / `size` | `true` / `1Gi` | SQLite data at `/data`; set `existingClaim` to reuse a PVC |
| `env.TZ` | `Asia/Shanghai` | drives snapshot/report schedule |
| `env.TIDEMARGIN_SETUP_TOKEN` | unset | when unset, a random token is printed in the pod log while setup is pending |
| `extraEnv` / `extraEnvFrom` | `[]` | inject Prometheus/LDAP credentials from Secrets |
| `ingress.enabled` | `false` | optional Ingress with TLS |
