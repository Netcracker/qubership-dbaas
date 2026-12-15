# DBaaS Adapters

## Overview

DBaaS Adapters is an abstraction layer between DBaaS Aggregator and specific database.

![DBaaS Adapters](../images/adapters/DBaaS%20Adapters.svg)

Source: [`DBaaS Adapters.drawio`](../diagrams/DBaaS%20Adapters.drawio)

## List of Adapters

| Type       | Adapter                                                                                                |
|------------|--------------------------------------------------------------------------------------------------------|
| mongodb    | [qubership-mongodb-operator](https://github.com/Netcracker/qubership-mongodb-operator)                 |
| postgresql | [pgskipper-operator](https://github.com/Netcracker/pgskipper-operator)                                 |
| cassandra  | [qubership-cassandra-operator](https://github.com/Netcracker/qubership-cassandra-operator)             |
| redis      | [qubership-redis](https://github.com/Netcracker/qubership-redis)                                       |
| opensearch | [qubership-opensearch](https://github.com/Netcracker/qubership-opensearch)                             |
| clickhouse | [qubership-clickhouse-operator-helm](https://github.com/Netcracker/qubership-clickhouse-operator-helm) |

## Contract between Aggregator and Adapter

The contract with list of endpoints is located in [adapter-contract.yaml](../api/adapter-contract.yaml) 