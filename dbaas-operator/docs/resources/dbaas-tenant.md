# DBaaSTenant

`DBaaSTenant` registers an active platform tenant in a deployment namespace. The current MVP only reports it ready: it
does not create, change or delete any database.

```yaml
apiVersion: dbaas.netcracker.com/v1
kind: DBaaSTenant
metadata:
  name: default
  namespace: my-namespace
  labels:
    app.kubernetes.io/name: tenant-manager
    app.kubernetes.io/part-of: Cloud-Core
    app.kubernetes.io/managed-by: operator
    app.kubernetes.io/managed-by-operator: tenant-manager-operator
    app.kubernetes.io/processed-by-operator: dbaas-operator
    deployment.netcracker.com/sessionId: deployment-session-id
    deployer.cleanup/allow: "true"
spec:
  operatorNamespace: dbaas-system
  tenantName: default
  externalId: 11111111-2222-4333-8444-555555555555
```

The metadata labels shown are the BASS labels set by `tenant-manager-operator`; the DBaaS operator neither requires
nor modifies them.

## Fields

| Field               | Mutable | Description                                                           |
|---------------------|:-------:|-----------------------------------------------------------------------|
| `operatorNamespace` |   No    | Operator namespace that owns this resource. Immutable after creation. |
| `tenantName`        |   Yes   | Tenant name in the platform tenant registry.                          |
| `externalId`        |   Yes   | Opaque non-empty tenant identifier.                                   |

All three fields are required, and the CRD schema rejects blank values.

## Behavior

- A `DBaaSTenant` whose `spec.operatorNamespace` matches this operator's `CLOUD_NAMESPACE` is claimed. Other
  `DBaaSTenant` resources are ignored.
- The operator reports `Ready=True` with reason `TenantRegistered` and the current `status.observedGeneration`, and
  does so again after `tenantName` or `externalId` changes.
- The operator performs no validation of its own and makes no dbaas-aggregator calls.
- The operator adds no finalizer, so deleting a `DBaaSTenant` removes it immediately.

`status.phase` and `status.conditions` follow the shared conventions in
[Status and Troubleshooting](../status-and-troubleshooting.md).
