# Configure namespace auto balancing rules

A namespace can own logical databases of several physical databases, and the placement of each one is decided when the
database is created. A namespace rule fixes that decision for every new logical database of the namespace and of one
database type, so the project stops depending on the default physical database.

## Parameter format

Set `DBAAS_LODB_PER_NAMESPACE_AUTOBALANCE_RULES` among the deployment parameters of your project.

The value is a list of rules separated by `||`, in which each rule pairs a database type with a physical database ID.

**Pattern**:

```text
DBAAS_LODB_PER_NAMESPACE_AUTOBALANCE_RULES=<type1>=><phydbid1>||<type2>=><phydbid2>||<type3>=><phydbid3>...;
```

**Example**:

```text
DBAAS_LODB_PER_NAMESPACE_AUTOBALANCE_RULES=postgresql=>postgresql-sample||mongodb=>mongo-sample;
```

The example places new PostgreSQL logical databases in `postgresql-sample` and new MongoDB logical databases in
`mongo-sample`. To find the physical database ID, see
[List registered physical databases](../../api/rest-api.md#list-registered-physical-databases).

## Applying the parameter

DBaaS does not read this parameter. By default, it is read and applied by the **Cloud Core** application, which turns
each rule into a PUT request to the
[on namespace physDb balancing rule](../../api/rest-api.md#on-namespace-physdb-balancing-rule) endpoint. See the
[Cloud Core DBaaS script][core-impl] for the conversion.

[core-impl]: https://github.com/Netcracker/qubership-core-bootstrap/blob/main/core-bootstrap/scripts/dbaas/dbaas_scripts.go

## Create or change a rule

The parameter creates one rule per database type and gives it no `order`. To set an `order` or to change a rule of a
running namespace, call
the [on namespace physDb balancing rule](../../api/rest-api.md#on-namespace-physdb-balancing-rule)
endpoint. A request with the name of an existing rule changes that rule and leaves the other rules alone, so the last
value you send decides the placement. A clean installation resets the parameter, so a rule that Cloud Core or the
project created from it disappears unless it is sent again on the next deployment.

## Read and delete

The [on namespace physDb balancing rule](../../api/rest-api.md#on-namespace-physdb-balancing-rule) endpoint answers with
the rule it created or changed, and the
[delete on namespace physDb balancing rule](../../api/rest-api.md#delete-on-namespace-physdb-balancing-rule) endpoint
removes a rule by its name from its namespace.

## Which rule wins

A namespace rule takes the place of a permanent rule that an administrator set for the same namespace and type; a
permanent rule applies again only once no namespace rule exists for that namespace and type. An on microservice rule
outranks any namespace rule. See [which rule applies](../../FAQ/DbaaS%20Rules.md#which-rule-applies).
