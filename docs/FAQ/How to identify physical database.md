# How to identify physical database

DBaaS identifies each physical database by its **physical database ID**, which requests and rules take as
`physicalDatabaseId`. To find the required ID, you need one thing you already know about the physical database: its 
labels, its host, or that it is the default one.

1. Get the physical databases of your type with the
   [List registered physical databases](../api/rest-api.md#list-registered-physical-databases) API.
2. In the response, find the entry of your database [by labels](#identify-by-labels), [by host](#identify-by-host), or
   [by the default flag](#identify-by-the-default-flag).
3. Take the key of that entry. The key is the physical database ID.

The sections below use this shortened response for the type `all`. It contains two physical databases with the IDs
`core-mongodb` and `core-postgresql`:

```json
{
  "identified": {
    "core-mongodb": {                 // physical database id
      "type": "mongodb",
      "adapterAddress": "http://dbaas-mongo-adapter.mongo-cluster:8080",
      "global": true,
      "labels": {
        "type": "main"
      }
    },
    "core-postgresql": {              // physical database id
      "type": "postgresql",
      "adapterAddress": "http://dbaas-postgres-adapter.postgresql-dbaas:8080",
      "global": false,
      "labels": {
        "type": "reporting"
      }
    }
  }
}
```

## Identify by labels

Find the entry whose `labels` contain the labels of your database. Following the example above, for the label `"type": "reporting"`, the ID is
`core-postgresql`.

Labels are not guaranteed to be unique. If several entries match, compare the [host](#by-host) as well.

## Identify by host

The host of your database and the `adapterAddress` in the response belong to two different services: the database itself
and its DBaaS adapter. The service names differ, but both services usually run in the same namespace, so compare only
the namespace, which is the part after the first dot:

| Address                | Value                                                 | Service                  | Namespace          |
|------------------------|-------------------------------------------------------|--------------------------|--------------------|
| Host of your database  | `pg-patroni.postgresql-dbaas`                         | `pg-patroni`             | `postgresql-dbaas` |
| Matching adapter entry | `http://dbaas-postgres-adapter.postgresql-dbaas:8080` | `dbaas-postgres-adapter` | `postgresql-dbaas` |

The namespaces match, so the ID is the key of that entry, following the example above it is `core-postgresql` .

## Identify by the default flag

Find the entry of your database type with `"global": true`. It is the default physical database of that type. Following 
the example above, for the type `mongodb`, the ID is `core-mongodb`.
