# Configure microservice balancing rules

A namespace can own logical databases of several physical databases, and the placement of each one is decided when the
database is created. A microservice rule fixes that decision for the new logical databases of the listed
microservices, whatever the namespace rules or the default physical database.

## Before you start

A microservice rule selects a physical database only for databases whose classifier contains `microserviceName`, which
is mandatory; see [Classifier](../../api/rest-api.md#classifier).

The rule names a label, and the physical database has to carry that label before you create the rule. To add it, follow
the installation notes of the database cluster that provides the physical database, and then find the label among the
registered physical databases with
[List registered physical databases](../../api/rest-api.md#list-registered-physical-databases).

## Parameter format

Set `DBAAS_ON_MICROSERVICES_PHYSDB_RULE` among the deployment parameters of your project.

The value is a JSON array with one object per database type.

**Pattern**:

```json
[
  {
    "type": "<type>",
    "rules": [
      {
        "label": "<key>=<value>"
      }
    ],
    "microservices": [
      "<microservice>"
    ]
  }
]
```

**Example**:

```json
[
  {
    "type": "postgresql",
    "rules": [
      {
        "label": "zone=fast"
      }
    ],
    "microservices": [
      "microservice-a",
      "microservice-b"
    ]
  }
]
```

The example places the new PostgreSQL logical databases of `microservice-a` and `microservice-b` in the physical
database labelled `zone=fast`. DBaaS accepts a rule only if exactly one physical database of that `type` carries the
label. A label that no physical database carries, or that several of them carry, leaves DBaaS unable to choose, and the
request is rejected.

## Applying the parameter

DBaaS does not read this parameter. By default, it is read and applied by the **Cloud Core** application, which sends
the value to the [on microservice physDb balancing rule](../../api/rest-api.md#on-microservice-physdb-balancing-rule)
endpoint. See the [Cloud Core DBaaS script][core-impl] for the conversion.

A project that does not run Cloud Core must send the same request itself. Without such an implementation the parameter
has no effect.

[core-impl]: https://github.com/Netcracker/qubership-core-bootstrap/blob/main/core-bootstrap/scripts/dbaas/dbaas_scripts.go

## Create or change a rule

The parameter creates the rules of the listed microservices. To change a rule of a running namespace, call the
[on microservice physDb balancing rule](../../api/rest-api.md#on-microservice-physdb-balancing-rule) endpoint.

A request replaces the previous one, so the last value you send decides the placement. A microservice that the last
request no longer lists gets its new logical databases from the physical database that the namespace rule or the
global flag gives it. The databases already created stay where they are.

## Read and delete

The [get on microservice physical database balancing rules](../../api/rest-api.md#get-on-microservice-physical-database-balancing-rules)
endpoint lists the rules of a namespace. To remove microservices from a rule, send a request without them: the rules
of the remaining microservices stay, and the ones you left out stop applying.

## Which rule wins

An on microservice rule outranks the on namespace and permanent rules of the namespace, whatever their `order`. See
[which rule applies](../../FAQ/DbaaS%20Rules.md#which-rule-applies).
