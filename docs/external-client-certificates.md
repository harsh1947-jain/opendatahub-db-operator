---
description: Configure an External DatabaseProvider for DatabaseClaim client-certificate login.
audience: [human, ai]
load: When configuring External clientAuth or ClientCertificate claims against External providers
---

# External client-certificate login

Administrators configure PostgreSQL and a cert-manager Issuer so opted-in
`DatabaseClaim`s can authenticate with a client certificate instead of a
password. Claim API shape and Secret keys are in
[Installation and usage](installation-and-usage.md) and the
[credential contract](../ARCHITECTURE.md#credential-contract).

**Scope:** External providers only. Internal claims with
`auth.method: ClientCertificate` stay `Provisioned=False`
(`ClientCertificateNotSupported`). `SchemaClaim` is password-only.

## Configure the provider

1. Create a namespaced cert-manager **CA** `Issuer` in the **operator
   namespace**. Point `spec.ca.secretName` at a Secret with `tls.crt` /
   `tls.key` for a dedicated **client** CA (not the server CA).
2. On the External provider, set `spec.external.clientAuth.issuerRef` to that
   Issuer (`kind` omitted or `Issuer`; `ClusterIssuer` is rejected; `group`
   omitted or `cert-manager.io`).
3. Restrict `Certificate` / `CertificateRequest` creation in the operator
   namespace, and read access to the CA Secret, to the operator and cluster
   administrators. Tenants must not mint certs for another claim's login.

The admin connection Secret must include a parseable server `ca.crt` so the
claim can publish `sslmode=verify-full`.

## Two CAs

| Trust | Where | Purpose |
| --- | --- | --- |
| **Client** CA | PostgreSQL `ssl_ca_file` (certificate only) and the Issuer CA Secret | Postgres verifies the leaf the operator publishes |
| **Server** CA | Admin Secret `ca.crt` → claim Secret `ca.crt` | Client verifies the server (`verify-full`) |

Mixing these files is the usual misconfiguration: `ssl_ca_file` is not the
admin Secret's server `ca.crt`.

## Role mapping and HBA

For each ClientCertificate claim the operator:

- Creates a LOGIN with CN = role = `c_<claim UID with hyphens as _>` and
  `PASSWORD NULL`
- Ensures the NOLOGIN group `odh_client_certificate` and
  `GRANT`s the claim role into it

Administrators **prepend** these lines **above** the instance's existing
catch-all. Do not replace `pg_hba.conf` with a short file; stock images keep
`local` and `host all all all scram-sha-256` (IPv4 and IPv6) for password
clients and local access.

```text
hostssl all +odh_client_certificate 0.0.0.0/0 cert
hostssl all +odh_client_certificate ::0/0     cert
host    all +odh_client_certificate 0.0.0.0/0 reject
host    all +odh_client_certificate ::0/0     reject
# then existing local + host all all all scram-sha-256 (unchanged)
```

## Privileges

The admin role used by the provider must be able to create and drop LOGIN
roles, grant on the claim database, create the NOLOGIN group, grant
membership, and drop those roles on claim cleanup. Superuser is enough;
narrower grants are follow-up.

## Failures — two places to look

`Provisioned=True` means the operator published a Secret. It does **not**
mean PostgreSQL accepted a certificate login. Check the claim first; if it
is provisioned, use the **client connect error**.

### Operator (`Provisioned=False`)

| Situation | Reason |
| --- | --- |
| Provider has no `clientAuth` | `ClientCertificateNotSupported` |
| Issuer missing in operator namespace | `IssuerNotFound` |
| cert-manager CRDs absent | `CertManagerUnavailable` |
| Admin Secret missing `ca.crt` | `ClientCertificateTLSNotReady` |
| `ca.crt` not PEM | `ClientCertificateServerTrustInvalid` |
| Certificate not issued yet, or Issuer CA Secret (`spec.ca.secretName`) missing/empty | `CertificateNotReady` |
| Bad/expired pair, wrong CN, unparseable Issuer CA, or leaf not signed by that CA | `CertificateInvalid` |

### Connect-time (claim may be `Provisioned=True`)

| Backend gap | Client reports |
| --- | --- |
| HBA group lines missing, or user not in `odh_client_certificate` | `fe_sendauth: no password supplied` (scram catch-all; cert Secret has no password) |
| Group member, certificate CN is a different role | `FATAL: certificate authentication failed` |
| `ssl_ca_file` missing or not this Issuer's client CA | TLS `unknown ca` / `certificate verify failed` |
| Claim `ca.crt` does not match the **server** certificate | `verify-full` server-certificate failure |

Fix connect-time gaps with the [two CAs](#two-cas) table and the [HBA](#role-mapping-and-hba) snippet.
