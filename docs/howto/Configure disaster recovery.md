# Configure Namespace in Disaster Recovery

**Note** : This step is required only when DBaaS is installed in Disaster Recovery mode with two independent
Kubernetes clusters to environment where `Replicator` is working. If you don't use DR tools and your environment is not
support DR mode - skip this step.

Disaster recovery deployment scheme means two independent but equivalent Kubernetes clusters.
To give replicator opportunity to work with namespace you should create Role and RoleBinding in a namespace you are
using.

At first, you have to figure out which namespaces replicator is deployed, there should be two of them. For instance,
namespaces can be the following: `replicator-dc1` and `replicator-dc2`.
Then you should create the following Role and RoleBinding on the first datacenter and the second:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: namespace-admin
  labels:
    managedBy: cluster-replicator
rules:
  - apiGroups: [ "*" ]
    resources: [ "*" ]
    verbs: [ "get", "list", "watch", "patch", "update", "create", "delete", "bind" ]
```

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: replicator-namespace-admin
  labels:
    managedBy: cluster-replicator
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: namespace-admin
subjects:
  - kind: ServiceAccount
    name: cluster-replicator
    namespace: { { replicator.namespace.dc1 } }
  - kind: ServiceAccount
    name: cluster-replicator
    namespace: { { replicator.namespace.dc2 } }
```

For example. We have two datacenters (k8s clusters) `dc1` and `dc2`. On `dc1` replicator is deployed in
namespace `replicator-dc1` and on `dc2` replicator is deployed in namespace `replicator-dc2`.
And we want to install DBaaS to `dbaas` namespace. Then `{{ replicator.namespace.dc1 }}` will be replaced
to `replicator-dc1` and `{{ replicator.namespace.dc2 }}` will be replaced to `replicator-dc2`

## Enable DR mode

Set `DR_MANAGEABLE` to `true` in the DBaaS deployment parameters. Without this parameter, together with the Role and
RoleBinding above, DBaaS is not replicated to the second cluster.
See [DR_MANAGEABLE](../installation/parameters.md#dr_manageable) for details.
