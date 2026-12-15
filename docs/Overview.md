# DBaaS Overview

DBaaS (Database as a Service) manages the lifecycle of logical databases in a cloud consisting of multiple microservices
and
several database types. This page explains the problem it solves, the components, and how a request travels from a
microservice to a database.

- [Problem statement](#problem-statement)
- [Solution](#solution)
- [Architecture](#architecture)
- [Adapters](#adapters)
- [Where to go next](#where-to-go-next)

## Problem statement

Every microservice in a microservice application should have its own database instances, and a single microservice can
use several database types (PostgreSQL, MongoDB) with several instances. Tenant data must be isolated between
tenants. A single microservice-based application can therefore own more than 100 databases, and a cloud, with its
development, staging and other project copies, can hold more than 1000.

These databases also have to follow the project lifecycle: a database is created when its project is created and
deleted when its project is deleted.

## Solution

Two terms are used throughout this documentation:

- **Physical database**: an instance of a database deployed in the cloud, similar to an Oracle SID. A cloud usually
  has fewer than 10 physical instances of one type.
- **Logical database**: a unit inside a physical database with its own login and password, holding tables, indexes and
  other data of one owner, similar to an Oracle schema. A physical database can hold more than 1000 logical databases
  at a time.

DBaaS provides an umbrella management API over all database instances installed in a cloud, with two roles:

- **Database registry**: the list of logical databases, their relation to microservices and tenants, their ownership
  and their encrypted credentials.
- **CRUD API**: creates a logical database in a physical database.

A microservice asks DBaaS to create a database, and DBaaS creates it and records it in the registry. The registry can
then answer which databases belong to one tenant or to one microservice and provide operations such as backup.

DBaaS is not a runtime proxy between a microservice and its database. It is used to create the database and get the
connection properties, and the microservice connects to the database directly.

## Architecture

![DBaaS architecture](images/DBaaS%20Architecture.svg)

Source: [`DBaaS Architecture.drawio`](./diagrams/DBaaS%20Architecture.drawio)

- Functional projects work with DBaaS either through the DBaaS Agent or through custom resources processed by
  the [DBaaS Operator](../dbaas-operator/docs/DBaaS%20Operator.md). Both approaches provide the same DBaaS
  functionality and can replace each other.
- The DBaaS Aggregator keeps the registry of logical databases in PostgreSQL and serves reads from an in-memory H2
  mirror.
- DBaaS Adapters, installed in the physical database projects next to the databases they manage, expose one API for
  database operations.
- The aggregator holds the registration of every adapter and routes create, drop, backup and restore requests to it.
- The [DBaaS dashboard](monitoring/dbaas-dashboard.md) shows metrics and health of the aggregator and the operator.
- A logical database is identified by a [classifier](installation/DBaaS%20database%20classifier.md).
- The DBaaS Aggregator stores connection properties with encrypted passwords. An adapter supplies the properties of its
  database type, for example MongoDB connection strings.
- The DBaaS Aggregator registers logical databases under a namespace.
- The DBaaS Agent restricts access to the DBaaS API to its own namespace, that is, the Kubernetes project it is
  installed
  in.

A DBaaS client does not know about the aggregator. With the agent, it calls the DBaaS Agent of its functional project,
and the agent applies its security checks and forwards the request to the aggregator. With CR, it reads the connection
details from the mounted volume of its functional service and connects to the logical database directly. The aggregator
distributes the request between adapters and records the result.

## Adapters

The aggregator works with more than one physical database of the same type and with several database types at once,
so a new type is added by deploying its adapter and registering it. The supported types and their adapters are listed in
[DBaaS Adapters](adapters/DBaaS%20Adapters.md).

## Where to go next

- [Start using DBaaS](howto/Start%20using%20DBaaS.md): client libraries in the agent mode and manual REST operations.
- [Onboarding a service to DBaaS Operator](../dbaas-operator/docs/howto/onboarding.md): declaring databases as custom
  resources, with the Service and Secret read from a mounted volume.
- [Installation](installation/installation.md) and [parameters](installation/parameters.md): Helm deployment of the
  aggregator.
- [Installing DBaaS Operator](../dbaas-operator/docs/installation/installation.md): the operator, installed next to the
  aggregator.
- [REST API](api/rest-api.md): endpoints of the aggregator.
- [DBaaS dashboard](monitoring/dbaas-dashboard.md): metrics and health of the aggregator and the operator.
- [Backup & Restore V2](howto/Backup%20and%20Restore%20V2.md): how to take and restore backups, and the
  [design](development/backup-and-restore-v2.md) behind it.
