# Tenant

`Tenant` registers an active platform tenant in a deployment namespace. The current MVP only reports `Ready=True`; it
adds no finalizer and performs no spec validation. Database materialization and cleanup are desired design for future
DBaaS work.

```yaml
apiVersion: dbaas.netcracker.com/v1
kind: Tenant
metadata:
  name: tenant-default
  namespace: cloud-core
spec:
  operatorNamespace: dbaas
  tenantName: default
  externalId: 11111111-2222-4333-8444-555555555555
```

## Fields

| Field                 | Mutable | Description                                                                                                                    |
|-----------------------|:-------:|--------------------------------------------------------------------------------------------------------------------------------|
| `operatorNamespace`   |   No    | Operator namespace that owns this resource. Immutable after creation.                                                         |
| `tenantName`          |   Yes   | Tenant name in the platform tenant registry. Recorded for observability; not used as a database classifier value.             |
| `externalId`          |   Yes   | Opaque non-empty tenant identifier intended for `classifier.tenantId` on tenant-scoped databases.                              |

`status.registeredExternalId` is reserved for the future database lifecycle and is not populated by the MVP.

## Current MVP behavior

- A `Tenant` whose `spec.operatorNamespace` matches this operator's `CLOUD_NAMESPACE` is claimed. Other `Tenant`
  resources are ignored without status changes.
- The operator reports `Ready=True` with reason `TenantRegistered` and the current `status.observedGeneration`.
- The operator adds no finalizer, so deleting a `Tenant` removes it immediately without cleanup.
- The controller performs no spec validation; standard CRD admission still enforces the declared field schema.
- `spec.tenantName` and `spec.externalId` can be updated; the MVP reconciles the resource back to `Ready=True`.

The operator creates no `InternalDatabase` resources and makes no database lifecycle calls in the MVP. Tenant
database provisioning and cleanup are intended to be implemented by the DBaaS team on top of this contract; the
sections below describe that desired design.

`status.phase` and `status.conditions` follow the shared conventions in
[Status and Troubleshooting](../status-and-troubleshooting.md). Besides the shared reasons, the MVP reports:

| Reason                 | Condition     | Meaning                                                                                       |
|------------------------|---------------|-----------------------------------------------------------------------------------------------|
| `TenantRegistered`     | `Ready=True`  | The Tenant was accepted and reported ready.                                                   |

## Desired design: database lifecycle (future DBaaS work)

The following behavior is not implemented by the MVP and is kept here as the desired design.

For a reconciled `Tenant`, the operator resolves the tenant's composite structure from dbaas-aggregator (the
namespace itself when no composite structure contains it). It then finds every non-lazy `InternalDatabase` with
`scope: tenant` in those namespaces whose pinned `tenantId`, when present, equals `spec.externalId`. For each template,
the operator calls the database get-or-create API with the template's classifier and `tenantId: externalId`.

- A template without a pinned `tenantId` would be materialized for every registered `Tenant`.
- A template with a pinned `tenantId` would be materialized only by the `Tenant` with that `externalId`.
- A `lazy` template is left for the first runtime connection.
- Adding or changing a tenant-scoped `InternalDatabase` would trigger reconciliation of registered `Tenant` resources.
- Asynchronous get-or-create responses (`202`) would set the phase to `WaitingForDependency`; the operator would retry
  with exponential poll backoff until the database exists.
- When `spec.externalId` changes, the operator would first remove every database whose classifier has `scope: tenant`
  and the previous `tenantId` across the tenant's composite structure, then materialize databases for the new
  `externalId`. `status.registeredExternalId` would record the last materialized identity.

On deletion, the desired design lists databases in every namespace of the composite structure and drops every
database whose classifier has `scope: tenant` and `tenantId` equal to `spec.externalId` or to
`status.registeredExternalId`. The finalizer would be removed only after all matching databases are dropped. Database
deletion failures would keep the resource terminating and be retried; fix the reported problem or remove the blocking
finalizer manually if cleanup is intentionally skipped.

The operator does not create or update `InternalDatabase` definitions and would only call DBaaS REST APIs through the
aggregator endpoints listed in the [operator-to-aggregator contract](../dev/aggregator-contract.md).
