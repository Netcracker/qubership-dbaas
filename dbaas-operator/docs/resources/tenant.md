# Tenant

`Tenant` registers an active platform tenant in a deployment namespace. The current MVP only reports it ready: it does
not create, change or delete any database.

```yaml
apiVersion: dbaas.netcracker.com/v1
kind: Tenant
metadata:
  name: tenant-default
  namespace: my-namespace
spec:
  operatorNamespace: dbaas-system
  tenantName: default
  externalId: 11111111-2222-4333-8444-555555555555
```

## Fields

| Field               | Mutable | Description                                                           |
|---------------------|:-------:|-----------------------------------------------------------------------|
| `operatorNamespace` |   No    | Operator namespace that owns this resource. Immutable after creation. |
| `tenantName`        |   Yes   | Tenant name in the platform tenant registry.                          |
| `externalId`        |   Yes   | Opaque non-empty tenant identifier.                                   |

All three fields are required, and the CRD schema rejects blank values.

## Behavior

- A `Tenant` whose `spec.operatorNamespace` matches this operator's `CLOUD_NAMESPACE` is claimed. Other `Tenant`
  resources are ignored.
- The operator reports `Ready=True` with reason `TenantRegistered` and the current `status.observedGeneration`, and
  does so again after `tenantName` or `externalId` changes.
- The operator performs no validation of its own and makes no dbaas-aggregator calls.
- The operator adds no finalizer, so deleting a `Tenant` removes it immediately.

`status.phase` and `status.conditions` follow the shared conventions in
[Status and Troubleshooting](../status-and-troubleshooting.md).
