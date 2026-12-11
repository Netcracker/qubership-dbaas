# DBaaS balancing rules

A balancing rule decides which physical database receives a **new** logical database. DBaaS supports three kinds,
and a namespace can be covered by all three at once.

## Kinds of rules

| Kind            | Scope                                   | Stored in                | Create rules with                                                                                                                                                                                                                                                                                                                                                     |
|-----------------|-----------------------------------------|--------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| On microservice | Databases of the listed microservices   | The business namespace   | [On microservice physDb balancing rule](../api/rest-api.md#on-microservice-physdb-balancing-rule), [`MicroserviceBalancingRule`](../../dbaas-operator/docs/resources/balancing-rules.md#microservicebalancingrule), or [configure microservice balancing rules](../howto/configure-balancing-rules/Configure%20microservice%20balancing%20rules.md) during deployment |
| On namespace    | Every database of the namespace         | The business namespace   | [On namespace physDb balancing rule](../api/rest-api.md#on-namespace-physdb-balancing-rule), [`NamespaceBalancingRule`](../../dbaas-operator/docs/resources/balancing-rules.md#namespacebalancingrule), or [configure namespace balancing rules](../howto/configure-balancing-rules/Configure%20namespace%20balancing%20rules.md) during deployment                   |
| Permanent       | Every database of the listed namespaces | Shared by all namespaces | [Add permanent namespace balancing rule](../api/rest-api.md#add-permanent-namespace-balancing-rule), [`PermanentBalancingRule`](../../dbaas-operator/docs/resources/balancing-rules.md#permanentbalancingrule), or [configure permanent balancing rules](../howto/configure-balancing-rules/Configure%20permanent%20balancing%20rules.md)                             |

## Which rule applies

The first kind that matches the database type wins:

1. On microservice rule for that microservice.
2. On namespace rule with the highest `order`.
3. Permanent rule for that namespace.
4. The default physical database of the type.

If none of them matches and the default physical databases are disabled, DBaaS rejects the creation of the database
with an error. `order` compares namespace rules only: an on microservice rule beats every on namespace rule whatever
its `order`, and any on namespace rule beats a permanent rule whatever its `order`.

## When a rule takes effect

A rule applies only when a logical database is created. An existing logical database stays in its physical database
when you add or change a rule; to move one, follow
[Migrate logical DBs between physical DBs](../howto/Migrate%20logical%20DBs%20between%20physical%20DBs.md).

## Target of a rule

A rule picks its physical database in one of two ways:

- an on microservice rule names a label in `key=value` form, and the physical database that carries that label receives
  the databases; DBaaS rejects the rule unless exactly one physical database of that type carries the label; see
  [`MicroserviceBalancingRule`](../../dbaas-operator/docs/resources/balancing-rules.md#microservicebalancingrule);
- an on namespace or permanent rule names a physical database ID; see
  [`NamespaceBalancingRule`](../../dbaas-operator/docs/resources/balancing-rules.md#namespacebalancingrule) and
  [`PermanentBalancingRule`](../../dbaas-operator/docs/resources/balancing-rules.md#permanentbalancingrule).

To read the IDs of the registered physical databases, see
[List registered physical databases](../api/rest-api.md#list-registered-physical-databases).
