/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

// Event reason constants shared across all controllers.
//
// Each constant is used both as a Kubernetes Event reason (what appears in
// `kubectl describe` and `kubectl get events`) and as a Condition reason in
// the CR status. Keeping them in one place prevents the two from drifting.
//
// Naming conventions (https://github.com/kubernetes/community/blob/master/contributors/devel/sig-architecture/api-conventions.md#events):
//   - CamelCase, no spaces
//   - Tense: past for one-off successes ("DatabaseRegistered", "PolicyApplied"), present
//     participle for ongoing problems that repeat on each reconcile ("Unauthorized")
const (
	// EventReasonDatabaseRegistered is emitted when an ExternalDatabase is
	// successfully registered with dbaas-aggregator. Type: Normal.
	EventReasonDatabaseRegistered = "DatabaseRegistered"

	// EventReasonPolicyApplied is emitted when a DatabaseAccessPolicy is successfully
	// applied via dbaas-aggregator POST /api/declarations/v1/apply. Type: Normal.
	EventReasonPolicyApplied = "PolicyApplied"

	// EventReasonProvisioningStarted is emitted when dbaas-aggregator returns HTTP 202
	// for a InternalDatabase, meaning the async operation has been accepted.
	// Type: Normal (informational — not yet complete).
	EventReasonProvisioningStarted = "ProvisioningStarted"

	// EventReasonDatabaseProvisioned is emitted when a InternalDatabase is
	// successfully provisioned by dbaas-aggregator (either via HTTP 200 sync or
	// after polling completes with COMPLETED). Type: Normal.
	EventReasonDatabaseProvisioned = "DatabaseProvisioned"

	// EventReasonTenantRegistered is emitted when a DBaaSTenant is reported Ready.
	// Type: Normal.
	EventReasonTenantRegistered = "TenantRegistered"

	// EventReasonBalancingRuleApplied is emitted when a balancing rule CR is
	// successfully applied to dbaas-aggregator. Type: Normal.
	EventReasonBalancingRuleApplied = "BalancingRuleApplied"

	// EventReasonInvalidSpec is emitted when the CR spec fails pre-flight
	// validation before the aggregator is even contacted. Type: Warning.
	EventReasonInvalidSpec = "InvalidSpec"

	// EventReasonInvalidRequestContext is emitted when the operator cannot
	// propagate its required X-Request-Id to dbaas-aggregator. This is a local
	// wiring error, not an aggregator or network failure. Type: Warning.
	EventReasonInvalidRequestContext = "InvalidRequestContext"

	// EventReasonSecretError is emitted when a Secret referenced by
	// ConnectionProperties.credentialsSecretRef cannot be read. Type: Warning.
	EventReasonSecretError = "SecretError"

	// EventReasonUnauthorized is emitted when dbaas-aggregator or a dbaas adapter
	// returns HTTP 401. From the aggregator it means the operator's credentials or
	// role binding are misconfigured; from an adapter, that the credentials in the
	// Secret referenced by a PhysicalDatabase are wrong. The controller
	// retries, so a fixed Secret is picked up without a spec change. Type: Warning.
	EventReasonUnauthorized = "Unauthorized"

	// EventReasonAggregatorRejected is emitted when dbaas-aggregator returns a
	// 4xx error other than 401 (e.g. 400, 403, 409). Indicates a permanent
	// spec error — retrying the same request will not help. Type: Warning.
	EventReasonAggregatorRejected = "AggregatorRejected"

	// EventReasonAggregatorError is emitted on 5xx or network errors from
	// dbaas-aggregator. Indicates a transient failure; the controller will
	// retry with exponential backoff. Type: Warning.
	EventReasonAggregatorError = "AggregatorError"

	// EventReasonOperationTerminated is emitted when dbaas-aggregator reports
	// status=TERMINATED for a polling operation. This occurs when the aggregator
	// pod is restarted mid-operation or when an admin explicitly cancels the
	// operation via the terminate API. It is NOT a spec error — the controller
	// clears the stale trackingID and resubmits automatically. Type: Warning.
	EventReasonOperationTerminated = "OperationTerminated"

	// ReasonSucceeded is used as the Stalled condition reason on successful
	// reconcile. It signals that the controller is not stalled because the
	// last operation completed successfully.
	ReasonSucceeded = "Succeeded"

	// EventReasonSecretCreated is emitted when a DatabaseSecretClaim successfully
	// creates the target Kubernetes Secret with connection properties for the
	// first time. Subsequent content changes (e.g. rotation) use SecretRotated.
	// Type: Normal.
	EventReasonSecretCreated = "SecretCreated"

	// EventReasonSecretRotated is emitted when a DatabaseSecretClaim reconcile detects
	// that the connectionProperties returned by dbaas-aggregator differ from what
	// is currently stored in the target Kubernetes Secret, and writes the new
	// content. Triggered both by rotation events from the aggregator and by
	// safety-net polls that detect drift. The initial Secret creation uses
	// SecretCreated instead. Type: Normal.
	EventReasonSecretRotated = "SecretRotated"

	// EventReasonSecretConflict is emitted when the target Kubernetes Secret
	// already exists but its ownerReference points to a different resource or
	// has no ownerReference at all. Type: Warning.
	EventReasonSecretConflict = "SecretConflict"

	// ReasonSecretUpToDate is the Ready condition reason when the target Secret
	// already matches the desired content, or when only metadata/labels changed.
	// It is condition-only; no Kubernetes event is emitted.
	ReasonSecretUpToDate = "SecretUpToDate"

	// EventReasonDatabaseNotFound is emitted when dbaas-aggregator returns HTTP 404
	// for a get-by-classifier request, meaning the database is not yet registered and
	// the operator retries until it appears. The controller retries with exponential backoff. Type: Warning.
	EventReasonDatabaseNotFound = "DatabaseNotFound"

	// EventReasonEmptyConnectionProperties is emitted when dbaas-aggregator returns HTTP 200
	// but the connectionProperties map is empty for the requested userRole. This is treated
	// as a transient state (the aggregator/adapter is expected to populate it on a subsequent
	// reconcile) and the controller retries with backoff rather than failing permanently.
	// Type: Warning.
	EventReasonEmptyConnectionProperties = "EmptyConnectionProperties"

	// EventReasonDatabaseNotFoundTimeout is emitted once when a DatabaseSecretClaim has been
	// waiting on a DatabaseNotFound (HTTP 404) response from dbaas-aggregator for longer
	// than databaseNotFoundTimeout. The controller continues polling (Phase remains
	// BackingOff, Stalled remains False — the CR may still self-heal once the database
	// appears) but stops emitting per-cycle DatabaseNotFound Warnings to avoid event spam.
	// Surfaces a single alertable signal that an operator's classifier may be wrong.
	// Type: Warning.
	EventReasonDatabaseNotFoundTimeout = "DatabaseNotFoundTimeout"

	// EventReasonPhysicalDatabaseRegistered is emitted when dbaas-aggregator
	// answers 200 or 201 to a PhysicalDatabase: it holds what the adapter reported.
	// Type: Normal.
	EventReasonPhysicalDatabaseRegistered = "PhysicalDatabaseRegistered"

	// EventReasonAdapterRejected is emitted when a dbaas adapter answers the probe
	// with 400, 403, 409, 410, or 422 — the adapter counterpart of
	// AggregatorRejected. Retrying the same request will not help. Type: Warning.
	EventReasonAdapterRejected = "AdapterRejected"

	// EventReasonAdapterError is emitted when the adapter probe fails with a 5xx,
	// another non-rejection status, an answer without a required field, or a
	// network error — the adapter counterpart of AggregatorError. The controller
	// retries with backoff. Type: Warning.
	EventReasonAdapterError = "AdapterError"

	// EventReasonRegistrationConflict is emitted when an older PhysicalDatabase
	// of the same operator claims the same spec.adapterAddress or reports the
	// same status.physicalDatabaseId. Type: Warning.
	EventReasonRegistrationConflict = "RegistrationConflict"

	// EventReasonPhysicalDatabaseIDConflict is emitted when dbaas-aggregator answers a
	// PhysicalDatabase registration with 409 and TMF code CORE-DBAAS-4011: the
	// adapter address is registered with another physical database id, or the
	// adapter reports an id different from the registered one. The id comes from
	// the adapter and can return to the registered value without any change to the
	// resource, so the controller keeps polling (Phase BackingOff, Stalled False).
	// Type: Warning.
	EventReasonPhysicalDatabaseIDConflict = "PhysicalDatabaseIdConflict"

	// EventReasonPhysicalDatabaseIDConflictTimeout is emitted once when a PhysicalDatabase
	// has received the CORE-DBAAS-4011 conflict for longer than
	// physicalDatabaseIDConflictTimeout. A conflict that lasts needs a change outside
	// the resource: the adapter's physical database id or the registration in
	// dbaas-aggregator. The controller keeps retrying at ResyncInterval (Phase
	// remains BackingOff, Stalled remains False) and stops the per-poll
	// PhysicalDatabaseIdConflict events. Type: Warning.
	EventReasonPhysicalDatabaseIDConflictTimeout = "PhysicalDatabaseIdConflictTimeout"

	// ReasonRoleMigrationStarted is the Ready condition reason when dbaas-aggregator
	// answers 202 to a PhysicalDatabase: the new supported roles need a role
	// migration of existing logical databases, and the registration request is
	// parked until the migration completes. Condition-only; no event is emitted.
	ReasonRoleMigrationStarted = "RoleMigrationStarted"

	// EventReasonNamespaceNotInComposite is emitted when a DatabaseSecretClaim names a
	// classifier namespace outside its own composite structure. The controller keeps
	// polling (Phase remains BackingOff, Stalled remains False) because the composite
	// may be registered after the claim is applied.
	// Type: Warning.
	EventReasonNamespaceNotInComposite = "NamespaceNotInComposite"

	// EventReasonCompositeLookupFailed is emitted when a DatabaseSecretClaim
	// cannot retrieve or decode the aggregator's composite topology. The
	// controller fails closed for new credential issuance, preserves any existing
	// Secret, and retries because the claim spec is not known to be invalid.
	// Type: Warning.
	EventReasonCompositeLookupFailed = "CompositeLookupFailed"

	// EventReasonAccessPolicyNotReady is emitted when a cross-namespace
	// DatabaseSecretClaim reaches the aggregator before its DatabaseAccessPolicy
	// grant is available. The controller keeps polling so declarative resources
	// applied together can converge regardless of reconcile order.
	// Type: Warning.
	EventReasonAccessPolicyNotReady = "AccessPolicyNotReady"
)
