# Configure permanent balancing rules

An administrator can pin the physical database that serves whole namespaces, independently of the projects that own
them. A permanent rule covers every logical database of the listed namespaces for one database type.

## Before you start

Reading and changing permanent rules requires an account with the `DB_CLIENT` or `DB_EDITOR` role; both allow every
operation on this page.

## Request format

The rules go to the API as a JSON array with one object per database type and physical database, and the object lists
the namespaces it serves.

**Pattern**:

```json
[
  {
    "dbType": "<type>",
    "physicalDatabaseId": "<physical database ID>",
    "namespaces": [
      "<namespace>",
      "<namespace>"
    ]
  }
]
```

**Example**:

```json
[
  {
    "dbType": "postgresql",
    "physicalDatabaseId": "core-postgresql",
    "namespaces": [
      "business-namespace-a"
    ]
  },
  {
    "dbType": "postgresql",
    "physicalDatabaseId": "core-postgresql-11",
    "namespaces": [
      "business-namespace-b",
      "business-namespace-c"
    ]
  }
]
```

The example places the new PostgreSQL logical databases of the business namespace `business-namespace-a` in the
physical database `core-postgresql`, and those of `business-namespace-b` and `business-namespace-c` in the physical
database `core-postgresql-11`.

`dbType` is the type of the physical database, not a database product name that a project picks: it must read the same
as the type under which the physical database is registered. `physicalDatabaseId` is the ID of the physical database;
to find it, see [List registered physical databases](../../api/rest-api.md#list-registered-physical-databases).
`namespaces` are business namespaces that need no resources of their own.

## Create or change a rule

Send the array to the
[add permanent namespace balancing rule](../../api/rest-api.md#add-permanent-namespace-balancing-rule) endpoint. A
namespace may appear once per `dbType` in one request. A request that lists the same namespace twice for one `dbType`
is rejected as a whole, even when both objects name the same `physicalDatabaseId`. A later request with the same
namespace and `dbType` replaces the rule instead of adding another one, so the last value you send decides the
placement. Removing a namespace from the request does not delete its rule: use the delete endpoint for that.

## Read and delete

- The [get permanent namespace balancing rule](../../api/rest-api.md#get-permanent-namespace-balancing-rule) endpoint
  lists
  the applied rules grouped by physical database, so one object holds every namespace that the same physical database
  serves. To narrow the result to one namespace, pass its name in the `namespace` query parameter.
- The [delete permanent namespace balancing rule](../../api/rest-api.md#delete-permanent-namespace-balancing-rule)
  endpoint removes rules by namespace. With `dbType` it removes only the rules of that type; without `dbType` it removes
  every permanent rule of the listed namespaces, including those that a deployment parameter created for a project in
  them.

## When the physical database goes away

A permanent rule keeps naming its physical database after that database is deleted, so new logical databases of the
listed namespaces and type cannot be created anymore: DBaaS tries the permanent rule before the physical database that
carries the global flag and fails to find the one it names. Delete the rule, or point it to another physical database.

## Which rule wins

An on namespace rule and an on microservice rule each outrank a permanent rule, so a project can override the
administrator's placement from inside its own namespace. See
[which rule applies](../../FAQ/DbaaS%20Rules.md#which-rule-applies).
