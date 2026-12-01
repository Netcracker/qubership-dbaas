# Migrating Declarations from Core Operator to DBaaS Operator

> **This guide migrates an old declarations only.** It replaces the legacy database creation declarations
> (`DbPolicy`, `DatabaseDeclaration`) with native CRDs. A migrated service still needs its
> `DatabaseSecretClaim` resources, the mounted database Secrets, and the removal of its runtime
> aggregator calls. For the full migration, follow
> [Onboarding a Service to DBaaS Operator](onboarding.md).

This guide covers the two migrated kinds: `DbPolicy` (now `DatabaseAccessPolicy`) and
`DatabaseDeclaration` (now `InternalDatabase`).

The legacy **Core Operator** consumed DBaaS declarations as generic
`kind: DBaaS` resources (with a `subKind`) and forwarded them to
dbaas-aggregator's declarative API (`POST /api/declarations/v1/apply`).

The **DBaaS Operator** replaces those generic declarations with **native CRDs**
on the `dbaas.netcracker.com/v1` API group. The data sent to the aggregator is
the same — only the resource you author in Kubernetes changes.

This guide shows how to convert each declaration type. The aggregator-side
behavior (role grants, provisioning, cloning) is unchanged.

---

## Automated migration

The `migrate-core-operator-dbaas-declarations` agent skill performs the conversions this guide
describes. It writes the `InternalDatabase` and `DatabaseAccessPolicy` resources and lists every
generated `InternalDatabase` in the `internalDatabases` field of its writer result. It does not add
`DatabaseSecretClaim` resources or workload mounts, and it does not invoke the mounted-secret
migration.

To also mount the database Secrets into the workloads, ask for both migrations, for example:
"Migrate this service to DBaaS Operator resources and mounted database secrets. Run the core
operator declaration migration first, then run the mounted-secret migration using the generated
InternalDatabase resources." The agent then runs the declaration migration, reads
`internalDatabases`, and runs `dbaas-mounted-secret-migration` with `internalDatabase.mode: existing`
for entries whose `documentGuard` is null, so that no `InternalDatabase` is generated twice. A
client library that cannot read mounted Secrets, or an entry with a non-null `documentGuard`, blocks
the claims and mounts for its database, and the declaration migration's resources stay in place.
See [Running one skill or both](onboarding.md#running-one-skill-or-both) for every request and
[Automated migration](onboarding.md#automated-migration) for installation.

---

## What changes for every declaration

| Aspect | Core Operator (old) | DBaaS Operator (new) |
|---|---|---|
| `apiVersion` | `core.netcracker.com/v1` | `dbaas.netcracker.com/v1` |
| `kind` / `subKind` | `kind: DBaaS` + `subKind: DbPolicy\|DatabaseDeclaration` | `kind: DatabaseAccessPolicy` / `kind: InternalDatabase` (no `subKind`) |
| `spec.apiVersion: v1` | present (declaration version) | **removed** — not part of the CRD |
| Owning microservice | derived from label `app.kubernetes.io/name` (fallback `app.kubernetes.io/instance`) | **explicit field in `spec`** (see per-type sections) |
| Labels | `app.kubernetes.io/instance`, `app.kubernetes.io/managed-by: operator` | `app.kubernetes.io/name` recommended; `managed-by` no longer required |
| Operator assignment | implicit | `spec.operatorNamespace` (**required, immutable**) |

> **Why `microserviceName` moves into `spec`.** Core Operator read the owning
> service from the `app.kubernetes.io/name` label and injected it into the
> declaration's `metadata.microserviceName`. The new CRDs make it an explicit,
> validated, **immutable** spec field so the owner is unambiguous and auditable.

For Helm charts, use the latest CoreTPL release that provides `coretpl.dbaasNamespace` and derive
`spec.operatorNamespace` from `API_DBAAS_ADDRESS` with that helper, as shown below. A plain
`kubectl apply` manifest uses the literal namespace instead.

If the same chart must support clusters both with and without the DBaaS Operator CRDs, wrap each
native resource with a capability check:

```gotemplate
{{- if .Capabilities.APIVersions.Has "dbaas.netcracker.com/v1" }}
... native DBaaS resource ...
{{- end }}
```

Keep the legacy declaration under the inverse condition until every target cluster has migrated.

---

## DbPolicy → DatabaseAccessPolicy

The legacy `subKind: DbPolicy` becomes the native CRD `kind: DatabaseAccessPolicy`.

### DbPolicy field mapping

| Old (`subKind: DbPolicy`) | New (`kind: DatabaseAccessPolicy`) |
|---|---|
| label `app.kubernetes.io/name` / `app.kubernetes.io/instance` | `spec.microserviceName` (**required, immutable**) |
| `spec.services[].name` / `.roles[]` | `spec.services[].name` / `.roles[]` — unchanged |
| `spec.policy[].type` / `.defaultRole` / `.additionalRole[]` | `spec.policy[]` — unchanged |
| — | `spec.disableGlobalPermissions` (new, optional, default `false`) |

### DbPolicy before (Core Operator)

```yaml
apiVersion: core.netcracker.com/v1
kind: DBaaS
subKind: DbPolicy
metadata:
  name: {{ .Values.SERVICE_NAME }}-dbPolicy
  namespace: {{ .Values.NAMESPACE }}
  labels:
    app.kubernetes.io/instance: {{ .Values.SERVICE_NAME }}
    app.kubernetes.io/managed-by: operator
spec:
  apiVersion: v1
  services:
    - name: install-base-service
      roles:
        - admin
    - name: cdc-streaming-platform
      roles:
        - streaming
  policy:
    - type: postgresql
      defaultRole: admin
      additionalRole: []
    - type: opensearch
      defaultRole: admin
      additionalRole: []
```

### DbPolicy after (DBaaS Operator)

```yaml
apiVersion: dbaas.netcracker.com/v1
kind: DatabaseAccessPolicy
metadata:
  name: {{ .Values.SERVICE_NAME }}-databaseaccesspolicy
  namespace: {{ .Values.NAMESPACE }}
  labels:
    app.kubernetes.io/name: {{ .Values.SERVICE_NAME }}
spec:
  operatorNamespace: {{ include "coretpl.dbaasNamespace" $ | quote }}
  microserviceName: {{ .Values.SERVICE_NAME }}   # was the app.kubernetes.io/instance label
  services:
    - name: install-base-service
      roles:
        - admin
    - name: cdc-streaming-platform
      roles:
        - streaming
  policy:
    - type: postgresql
      defaultRole: admin
      additionalRole: []
    - type: opensearch
      defaultRole: admin
      additionalRole: []
```

---

## DatabaseDeclaration → InternalDatabase

The legacy `subKind: DatabaseDeclaration` becomes the native CRD `kind: InternalDatabase`.

The biggest structural change: the old `spec.declarations` is an **array**, so a
single legacy resource could declare several databases. The new CRD describes
**exactly one** database. **Split each entry of `spec.declarations[]` into its
own `InternalDatabase` CR.**

### DatabaseDeclaration field mapping

| Old (`subKind: DatabaseDeclaration`) | New (`kind: InternalDatabase`) |
|---|---|
| `spec.declarations[]` (array) | one CR **per array entry** |
| `declarations[].classifierConfig.classifier{...}` | `spec.classifier{...}` (the `classifierConfig` wrapper is dropped) |
| label `app.kubernetes.io/name` / `app.kubernetes.io/instance` | `spec.classifier.microserviceName` (**required, immutable**) |
| `classifier.scope` | `spec.classifier.scope` (**required**) |
| `classifier.customKeys{...}` | `spec.classifier.customKeys{...}` — unchanged (stays **nested**) |
| `classifier.tenantId` (scope=tenant only) | `spec.classifier.tenantId` — **optional**, even for `scope: tenant`. If set, the operator additionally materializes the concrete `{scope=tenant, tenantId}` database after the declarative apply |
| legacy **top-level** classifier identity keys (open classifier) | `spec.classifier.extraKeys{...}` — arbitrary top-level keys go here, **not** `customKeys`; reserved keys `microserviceName`/`scope`/`namespace`/`tenantId`/`customKeys` are not allowed |
| `declarations[].type` | `spec.type` (**required, immutable**) |
| `declarations[].versioningConfig.approach` | `spec.versioningConfig.approach` |
| `declarations[].initialInstantiation.approach` | `spec.initialInstantiation.approach` |
| `initialInstantiation.sourceClassifier{...}` | `spec.initialInstantiation.sourceClassifier{...}` — now a full `Classifier` (add `microserviceName`) |
| `declarations[].lazy` / `.settings` / `.namePrefix` | `spec.lazy` / `spec.settings` / `spec.namePrefix` |
| `declarations[].physicalDatabaseId` | `spec.physicalDatabaseId` — unchanged; omit to keep balancing-rule selection. Pins only new-creation databases; ignored for `initialInstantiation.approach: clone` and blue-green `versioningConfig.approach: clone`, which follow the source/backup adapter instead |

### DatabaseDeclaration before (Core Operator)

```yaml
apiVersion: core.netcracker.com/v1
kind: DBaaS
subKind: DatabaseDeclaration
metadata:
  name: {{ .Values.SERVICE_NAME }}-<dbConfigName>
  namespace: {{ .Values.NAMESPACE }}
  labels:
    app.kubernetes.io/instance: {{ .Values.SERVICE_NAME }}
    app.kubernetes.io/managed-by: operator
spec:
  apiVersion: v1
  declarations:
    - classifierConfig:
        classifier:
          scope: service
          customKeys:
            logicalDBName: configs
      type: postgresql
      versioningConfig:
        approach: clone
      initialInstantiation:
        approach: clone
        sourceClassifier:
          scope: service
```

### DatabaseDeclaration after (DBaaS Operator)

One CR per `declarations[]` entry:

```yaml
apiVersion: dbaas.netcracker.com/v1
kind: InternalDatabase
metadata:
  name: {{ .Values.SERVICE_NAME }}-configs   # one stable name per database
  namespace: {{ .Values.NAMESPACE }}
  labels:
    app.kubernetes.io/name: {{ .Values.SERVICE_NAME }}
spec:
  operatorNamespace: {{ include "coretpl.dbaasNamespace" $ | quote }}
  classifier:
    microserviceName: {{ .Values.SERVICE_NAME }}   # was the app.kubernetes.io/instance label
    scope: service
    customKeys:
      logicalDBName: configs
  type: postgresql
  versioningConfig:
    approach: clone
  initialInstantiation:
    approach: clone
    sourceClassifier:
      microserviceName: {{ .Values.SERVICE_NAME }} # must match classifier.microserviceName
      scope: service
```

> `initialInstantiation.sourceClassifier` is now a full `Classifier`. The legacy
> form often carried only `scope`; you must add `microserviceName`, and it must
> equal `spec.classifier.microserviceName`.

---

## Gotchas

- **Immutable fields.** `DatabaseAccessPolicy.spec.microserviceName` and
  `InternalDatabase.spec.classifier` + `spec.type` are immutable after
  creation (enforced by CEL validation). To repoint a CR at a different service
  or database, **delete and recreate** it rather than editing in place.
- **`classifier.namespace`.** Optional. If omitted, the **operator** defaults it to the CR's
  `metadata.namespace` before calling the aggregator, which requires a namespace in the classifier.
  If you set it, it **must equal** `metadata.namespace`, otherwise the controller reports phase
  `InvalidConfiguration` with reason `InvalidSpec`.
- **Open-classifier (top-level) keys → `extraKeys`.** A legacy declaration that
  placed arbitrary identity fields at the classifier's *top level* (the open-classifier
  model) maps them to `spec.classifier.extraKeys` — a flat map merged onto the top level
  on the wire, distinct from the nested `customKeys`. The reserved keys
  `microserviceName`, `scope`, `namespace`, `tenantId`, `customKeys` are rejected by the controller with
  phase `InvalidConfiguration` and reason `InvalidSpec`. See
  [Classifier → Aggregator Wire Mapping](../DBaaS%20Operator.md#classifier--aggregator-wire-mapping) for the
  full mapping. Because these fields are part of the database identity, **every
  consumer's dbaas-client must emit the same keys/values**, or the database (and its
  mounted Secret) won't be found.
- **No more `subKind` / `spec.apiVersion`.** Remove both; they have no place in
  the CRDs. The aggregator still receives them internally (the operator fills
  `kind: DBaaS` / `subKind` on the wire), so you don't need to.
- **One database per `InternalDatabase`.** There is no `declarations[]` array;
  fan a multi-entry legacy resource out into multiple CRs with distinct names.
- **Pinned `tenantId` triggers materialization.** The aggregator's declarative apply registers only
  a tenant-agnostic *template* for a `scope: tenant` InternalDatabase (it drops `tenantId`). When you
  pin `spec.classifier.tenantId`, the controller additionally get-or-creates the concrete
  `{scope=tenant, tenantId}` database so a `DatabaseSecretClaim` for that tenant resolves immediately.
  Omit `tenantId` to declare a template only.
- **`clone` requires a source.** When `initialInstantiation.approach: clone`,
  `sourceClassifier` is required and `spec.lazy: true` is prohibited.
- **DatabaseAccessPolicy needs `services`, `policy`, or `disableGlobalPermissions`.** At least one
  must be set; the CRD enforces this with a CEL cross-field rule, so the API server rejects a CR that
  omits all three with HTTP 422.
- **Status & lifecycle.** Each CR now carries its own `status.phase`, conditions, and
  `observedGeneration`; provisioning may be synchronous or asynchronous, and the controller polls the
  aggregator while an async operation is in flight. See
  [InternalDatabase Reasons](../resources/internal-database.md#reasons) and
  [Status](../status-and-troubleshooting.md#status) for the phase and condition reference.

---

## Migration checklist

For each legacy `kind: DBaaS` resource:

1. [ ] Note the owning service from the `app.kubernetes.io/name` /
       `app.kubernetes.io/instance` label.
2. [ ] Change `apiVersion` to `dbaas.netcracker.com/v1` and replace
       `kind: DBaaS` + `subKind: X` with `kind: X`.
3. [ ] Delete `spec.apiVersion`.
4. [ ] **DatabaseAccessPolicy:** add `spec.microserviceName` with the value from step 1.
5. [ ] **InternalDatabase:** split `spec.declarations[]` into one CR each;
       unwrap `classifierConfig.classifier` into `spec.classifier`; add
       `spec.classifier.microserviceName` from step 1; add
       `microserviceName` to every `sourceClassifier`.
6. [ ] Set the label `app.kubernetes.io/name` to the owning service; drop
       `app.kubernetes.io/managed-by: operator`.
7. [ ] Apply, then verify `status.phase: Succeeded` (and `Ready=True`) on each CR.
