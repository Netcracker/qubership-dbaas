# DBaaS database classifier

Classifier is a complex database identifier. From DBaaS Aggregator point of view classifier is just a JSON object.
Different projects could have different schema of classifier. Supported DBaaS clients must provide you builtin support
of default classifier.

## Classifier structure

Starting from v3 API DBaaS version, classifier has specific structure

### Pattern

```json
"classifier":{
  "tenantId": "id",                 // mandatory if you use tenant scope
  "microserviceName": "name",       // mandatory
  "scope": "tenant" or "service",   // mandatory
  "namespace": "namespace"          // mandatory
  "customKeys": {                   // optional
    "<key>": "<value>"
  }
}
```

``custom keys`` - it's arbitrary keys that can be specified by users.

### Example

```json
"classifier":{
  "tenantId": "111-222-333-444"
  "microserviceName": "tenant-manager",
  "scope": "tenant",
  "namespace": "cloud-core-ci"
  "customKeys": {
    "logicalDbId": "shard-1"
  }
}
```

``microserviceName`` must be the same as in your application config.xml.

Above representation is updated and recommended classifier view. But dbaas continues to support old classifier v3
representation where ``customKeys`` are not a structure but placeholder for custom keys. For example:

```json
"classifier":{
  "tenantId": "111-222-333-444"
  "microserviceName": "tenant-manager",
  "scope": "tenant",
  "namespace": "cloud-core-ci"
  "logicalDbId": "shard-1"
}
```
