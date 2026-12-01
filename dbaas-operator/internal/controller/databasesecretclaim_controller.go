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

// +kubebuilder:rbac:groups=dbaas.netcracker.com,resources=databasesecretclaims,verbs=get;list;watch;patch
// The finalizers permission lets SetControllerReference create Secret owner references with
// blockOwnerDeletion=true when OwnerReferencesPermissionEnforcement is enabled.
// +kubebuilder:rbac:groups=dbaas.netcracker.com,resources=databasesecretclaims/finalizers,verbs=update
// +kubebuilder:rbac:groups=dbaas.netcracker.com,resources=databasesecretclaims/status,verbs=get;update;patch
//
// Secret access is granted by a namespaced Role + RoleBinding, so there is no
// cluster-wide secrets RBAC marker here.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	dbaasv1 "github.com/netcracker/qubership-dbaas/dbaas-operator/api/v1"
	aggregatorclient "github.com/netcracker/qubership-dbaas/dbaas-operator/internal/client"
)

// secretNameIndex is the field index key for DatabaseSecretClaim.Spec.SecretName,
// used to resolve sibling conflicts in O(1) instead of a full namespace scan.
const (
	secretNameIndex        = "spec.secretName"
	appNameLabel           = "app.kubernetes.io/name"
	bgOperatorExcludeLabel = "netcracker.cloud/bg-operator.exclude"
	compositeTopologyTTL   = 5 * time.Minute
)

// compositeTopologyCache maps each namespace to the aggregator's composite ID.
// Database identities are intentionally absent because composite membership is
// namespace-level topology and is shared by every database in that namespace.
// Known membership is reused for five minutes, then refreshed by the next
// cross-namespace reconcile so runtime topology adjustments are eventually seen.
// A lookup involving an unregistered namespace is not cached as final: the next
// reconcile refreshes the topology so claims applied before composite registration
// can still converge.
type compositeTopologyCache struct {
	mu                     sync.RWMutex
	refreshMu              sync.Mutex
	namespaceToCompositeID map[string]string
	refreshVersion         uint64
	refreshedAt            time.Time
	lastRefreshErr         error
}

type compositeLookupResult struct {
	sameComposite   bool
	namespacesKnown bool
	refreshVersion  uint64
	refreshedAt     time.Time
	refreshErr      error
}

func (r compositeLookupResult) isFresh(now time.Time) bool {
	return r.namespacesKnown && now.Sub(r.refreshedAt) < compositeTopologyTTL
}

func (c *compositeTopologyCache) lookup(databaseNamespace, claimNamespace string) compositeLookupResult {
	c.mu.RLock()
	defer c.mu.RUnlock()
	databaseCompositeID, databaseKnown := c.namespaceToCompositeID[databaseNamespace]
	claimCompositeID, claimKnown := c.namespaceToCompositeID[claimNamespace]
	result := compositeLookupResult{
		namespacesKnown: databaseKnown && claimKnown,
		refreshVersion:  c.refreshVersion,
		refreshedAt:     c.refreshedAt,
		refreshErr:      c.lastRefreshErr,
	}
	result.sameComposite = result.namespacesKnown && databaseCompositeID == claimCompositeID
	return result
}

func (c *compositeTopologyCache) replace(structures []aggregatorclient.CompositeStructure) error {
	namespaceToCompositeID := make(map[string]string)
	for structureIndex := range structures {
		compositeID := strings.TrimSpace(structures[structureIndex].ID)
		if compositeID == "" {
			return fmt.Errorf("composite structure at index %d has an empty id", structureIndex)
		}
		for _, namespace := range structures[structureIndex].Namespaces {
			if strings.TrimSpace(namespace) == "" {
				return fmt.Errorf("composite structure %q contains an empty namespace", compositeID)
			}
			if existingID, exists := namespaceToCompositeID[namespace]; exists && existingID != compositeID {
				return fmt.Errorf("namespace %q belongs to multiple composite structures %q and %q",
					namespace, existingID, compositeID)
			}
			namespaceToCompositeID[namespace] = compositeID
		}
	}
	c.mu.Lock()
	c.namespaceToCompositeID = namespaceToCompositeID
	c.refreshVersion++
	c.refreshedAt = time.Now()
	c.lastRefreshErr = nil
	c.mu.Unlock()
	return nil
}

func (c *compositeTopologyCache) recordRefreshFailure(err error) {
	c.mu.Lock()
	c.refreshVersion++
	c.lastRefreshErr = err
	c.mu.Unlock()
}

// DatabaseSecretClaimReconciler reconciles DatabaseSecretClaim objects.
//
// On every reconcile it:
//  1. Runs a pre-flight uniqueness check on the target Secret name.
//  2. Calls POST /api/v3/dbaas/{ns}/databases/get-by-classifier/{type} on the aggregator.
//  3. Re-checks the target Secret for ownership conflicts (race guard).
//  4. Creates or updates the core v1.Secret with the returned connectionProperties.
type DatabaseSecretClaimReconciler struct {
	client.Client
	Scheme      *runtime.Scheme
	Aggregator  *aggregatorclient.AggregatorClient
	Recorder    record.EventRecorder
	MyNamespace string

	triggerMu             sync.Mutex
	siblingTriggerStamps  map[string]struct{}
	rotationTriggerValues map[string]string
	pollBackoff           pollBackoffTracker
	compositeTopology     compositeTopologyCache
}

func (r *DatabaseSecretClaimReconciler) Reconcile(ctx context.Context, req ctrl.Request) (result ctrl.Result, retErr error) {
	ctx, requestID := initReconcileContext(ctx)

	s := &dbaasv1.DatabaseSecretClaim{}
	if err := r.Get(ctx, req.NamespacedName, s); err != nil {
		if apierrors.IsNotFound(err) {
			key := req.Namespace + "/" + req.Name
			r.clearSiblingTrigger(key)
			r.clearRotationTrigger(key)
			r.pollBackoff.forget(req.NamespacedName)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	key := s.Namespace + "/" + s.Name

	if !isEligibleForOperator(ctx, s.Spec.OperatorNamespace, r.MyNamespace,
		s.Namespace, s.Name, "DatabaseSecretClaim") {
		r.clearSiblingTrigger(key)
		r.clearRotationTrigger(key)
		r.pollBackoff.forget(req.NamespacedName)
		return ctrl.Result{}, nil
	}
	trigger := r.triggerForSecretClaim(key, s)
	recordReconcileTrigger(controllerDSC, trigger)

	original := s.DeepCopy()
	defer func() {
		// Stamp observedGeneration on terminal states only. Successful
		// reconciles now carry a safety-net RequeueAfter, so the result's
		// requeue delay can no longer distinguish "done" from "retrying";
		// gate on the conditions instead. Ready=True and Stalled=True are
		// terminal (the generation has been fully processed); a transient
		// error leaves both false (still polling).
		patchStatusOnExit(ctx, r.Status(), s, original, &retErr,
			func(obj *dbaasv1.DatabaseSecretClaim, retErr error) bool {
				return retErr == nil && isTerminal(obj.Status.Conditions, obj.Generation)
			},
			"DatabaseSecretClaim")
	}()

	s.Status.Phase = dbaasv1.PhaseProcessing

	if res, stop, err := r.preflightValidate(ctx, s); stop {
		return res, err
	}

	if res, stop, err := r.validateCrossNamespaceAccess(ctx, s); stop {
		return res, err
	}

	aggReq := &aggregatorclient.GetByClassifierRequest{
		Classifier:    dbaasv1.ClassifierFlatMap(dbaasv1.EffectiveClassifier(s.Spec.Classifier, s.Namespace)),
		OriginService: s.Labels[appNameLabel],
		UserRole:      s.Spec.UserRole,
	}
	aggStart := time.Now()
	dbResp, err := r.Aggregator.GetDatabaseByClassifier(ctx, s.Namespace, s.Spec.Type, aggReq)
	recordAggregatorCall(controllerDSC, operationGetDatabase, aggStart, err)
	if err != nil {
		return r.handleAggregatorErr(ctx, s, err, requestID)
	}
	// Success clears any DatabaseNotFound wait marker.
	s.Status.FirstNotFoundAt = nil

	// An empty connectionProperties map on HTTP 200 is not expected from a healthy
	// aggregator+adapter pair (the aggregator throws on missing role rather than
	// returning an empty payload). Treat it as transient — a momentary inconsistency
	// in the adapter or role registry — and requeue. The user's spec is still valid.
	if len(dbResp.ConnectionProperties) == 0 {
		msg := fmt.Sprintf("aggregator returned empty connectionProperties for type=%s", s.Spec.Type)
		log.InfoC(ctx, "empty connectionProperties name=%s type=%s requestId=%s", s.Name, s.Spec.Type, requestID)
		markTransientFailure(&s.Status.Phase, &s.Status.Conditions, s.Generation,
			EventReasonEmptyConnectionProperties, msg)
		r.Recorder.Eventf(s, corev1.EventTypeWarning, EventReasonEmptyConnectionProperties,
			"%s (requestId=%s)", msg, requestID)
		return r.pollBackoff.schedule(s), nil
	}

	// Non-empty connectionProperties is a genuine success — clear the backoff so
	// a future not-found/empty-response streak starts fresh at the initial interval.
	r.pollBackoff.forgetObject(s)

	secretData, err := buildSecretData(s, dbResp)
	if err != nil {
		return ctrl.Result{}, err
	}
	secretKey := types.NamespacedName{Namespace: s.Namespace, Name: s.Spec.SecretName}
	return r.writeSecret(ctx, s, secretData, secretKey, requestID)
}

// preflightValidate runs all spec-level and pre-aggregator validations:
// the required app.kubernetes.io/name label, ownership of any pre-existing
// target Secret, and the sibling-CR tiebreak that resolves spec.secretName
// collisions deterministically (older claimant wins).
// It returns stop=true when the CR's state has been set and the caller must
// return res/err immediately; stop=false means validation passed and the
// reconcile may proceed to cross-namespace authorization.
func (r *DatabaseSecretClaimReconciler) preflightValidate(
	ctx context.Context,
	s *dbaasv1.DatabaseSecretClaim,
) (ctrl.Result, bool, error) {
	// extraKeys must not shadow the typed classifier fields — a collision is a
	// spec mistake (the typed field would win and the extraKey be dropped).
	if reserved := dbaasv1.ReservedExtraKeys(s.Spec.Classifier); len(reserved) > 0 {
		r.pollBackoff.forgetObject(s)
		res, err := invalidSpec(ctx, &s.Status.Phase, &s.Status.Conditions, s.Generation,
			r.Recorder, s,
			fmt.Sprintf("spec.classifier.extraKeys must not contain the reserved keys %v — they are owned by the typed classifier fields", reserved))
		return res, true, err
	}

	if s.Labels[appNameLabel] == "" {
		r.pollBackoff.forgetObject(s)
		res, err := invalidSpec(ctx, &s.Status.Phase, &s.Status.Conditions, s.Generation,
			r.Recorder, s,
			"label app.kubernetes.io/name is required — its value is used as originService in the get-by-classifier request")
		return res, true, err
	}

	// Check whether the target Secret already exists and is owned by another CR.
	existingSecret := &corev1.Secret{}
	secretKey := types.NamespacedName{Namespace: s.Namespace, Name: s.Spec.SecretName}
	if err := r.Get(ctx, secretKey, existingSecret); err == nil {
		if conflict, msg := r.ownerConflict(s, existingSecret); conflict {
			res, err := r.markSecretConflict(ctx, s, msg)
			return res, true, err
		}
	} else if client.IgnoreNotFound(err) != nil {
		return ctrl.Result{}, true, err
	}

	// Sibling-CR tiebreak: the older claimant (by creationTimestamp, UID on tie)
	// wins. Only the younger CR(s) move to SecretConflict. Avoids the symmetric
	// deadlock where both CRs would fail and neither could recover when one is
	// deleted.
	var siblings dbaasv1.DatabaseSecretClaimList
	if err := r.List(ctx, &siblings,
		client.InNamespace(s.Namespace),
		client.MatchingFields{secretNameIndex: s.Spec.SecretName},
	); err != nil {
		return ctrl.Result{}, true, err
	}
	for i := range siblings.Items {
		sib := &siblings.Items[i]
		if sib.UID == s.UID {
			continue
		}
		// A sibling assigned to a different operator is never reconciled here and
		// never creates the Secret, so it cannot be the real owner. Skip it, or an
		// older foreign claim would park this one in SecretConflict indefinitely.
		if sib.Spec.OperatorNamespace != s.Spec.OperatorNamespace {
			continue
		}
		if isOlderClaimant(sib, s) {
			res, err := r.markSecretConflict(ctx, s,
				fmt.Sprintf("another DatabaseSecretClaim %q in namespace %q already claims secretName %q (older claimant wins)",
					sib.Name, s.Namespace, s.Spec.SecretName))
			return res, true, err
		}
	}

	return ctrl.Result{}, false, nil
}

// validateCrossNamespaceAccess stops a claim from reading a database outside its
// composite structure. The aggregator skips this check for the operator's identity,
// so nothing else enforces it. It gates credential retrieval only: composite
// membership is deployment-time topology, so a denial never touches an existing
// Secret. Same return contract as preflightValidate.
func (r *DatabaseSecretClaimReconciler) validateCrossNamespaceAccess(
	ctx context.Context,
	s *dbaasv1.DatabaseSecretClaim,
) (ctrl.Result, bool, error) {
	databaseNamespace := s.Spec.Classifier.Namespace
	claimNamespace := s.Namespace
	if databaseNamespace == "" || databaseNamespace == claimNamespace {
		return ctrl.Result{}, false, nil
	}

	// The aggregator treats originService == classifier.microserviceName as the
	// database owner and evaluates owner roles instead of requiring a matching
	// DatabaseAccessPolicy service grant. Because the operator supplies
	// originService from this label, a cross-namespace consumer must not identify
	// itself as the database-owning service.
	if s.Labels[appNameLabel] == s.Spec.Classifier.MicroserviceName {
		r.pollBackoff.forgetObject(s)
		res, err := invalidSpec(ctx, &s.Status.Phase, &s.Status.Conditions, s.Generation,
			r.Recorder, s,
			fmt.Sprintf("label app.kubernetes.io/name %q identifies the database-owning service and cannot be used by a cross-namespace claim; set it to the consuming service name",
				s.Spec.Classifier.MicroserviceName))
		return res, true, err
	}

	sameComposite, err := r.inSameComposite(ctx, databaseNamespace, claimNamespace)
	if err != nil {
		res, err := r.handleCompositeLookupErr(ctx, s, err)
		return res, true, err
	}
	if sameComposite {
		return ctrl.Result{}, false, nil
	}

	// Keep polling: the composite may be registered after the claim is applied.
	msg := fmt.Sprintf("spec.classifier.namespace %q and metadata.namespace %q are not in the same composite structure; register both in one composite or recreate the claim with the correct spec.classifier.namespace",
		databaseNamespace, claimNamespace)
	log.InfoC(ctx, "DatabaseSecretClaim namespaces are not in the same composite name=%s databaseNamespace=%s claimNamespace=%s",
		s.Name, databaseNamespace, claimNamespace)
	// A composite denial is a different wait condition from DatabaseNotFound.
	// Reset that timer so re-authorization cannot resume an old not-found streak.
	s.Status.FirstNotFoundAt = nil
	markTransientFailure(&s.Status.Phase, &s.Status.Conditions, s.Generation,
		EventReasonNamespaceNotInComposite, msg)
	r.Recorder.Event(s, corev1.EventTypeWarning, EventReasonNamespaceNotInComposite, msg)
	return r.pollBackoff.schedule(s), true, nil
}

// inSameComposite reports whether one composite structure contains both namespaces.
// Known membership is served from the process-local topology cache. When either
// namespace is not registered, the topology is fetched again so an initially
// missing composite can still appear during deployment ordering.
func (r *DatabaseSecretClaimReconciler) inSameComposite(
	ctx context.Context,
	databaseNamespace, claimNamespace string,
) (bool, error) {
	cached := r.compositeTopology.lookup(databaseNamespace, claimNamespace)
	if cached.isFresh(time.Now()) {
		return cached.sameComposite, nil
	}
	observedRefreshVersion := cached.refreshVersion

	// Serialize cache misses and check again after acquiring the refresh lock so
	// concurrent reconciles for known topology do not duplicate the aggregator call.
	r.compositeTopology.refreshMu.Lock()
	defer r.compositeTopology.refreshMu.Unlock()
	cached = r.compositeTopology.lookup(databaseNamespace, claimNamespace)
	if cached.isFresh(time.Now()) {
		return cached.sameComposite, nil
	}
	if cached.refreshVersion != observedRefreshVersion {
		// A concurrent reconcile already refreshed the full topology while this
		// call waited. Reuse its missing-membership result or error rather than
		// immediately sending the same list request again.
		return false, cached.refreshErr
	}

	aggStart := time.Now()
	structures, err := r.Aggregator.ListCompositeStructures(ctx)
	if err == nil {
		err = r.compositeTopology.replace(structures)
	}
	recordAggregatorCall(controllerDSC, operationListComposites, aggStart, err)
	if err != nil {
		r.compositeTopology.recordRefreshFailure(err)
		return false, err
	}
	cached = r.compositeTopology.lookup(databaseNamespace, claimNamespace)
	if cached.namespacesKnown {
		return cached.sameComposite, nil
	}
	return false, nil
}

// handleCompositeLookupErr fails closed for credential issuance while keeping
// the failure retryable. A 4xx from the topology endpoint describes the
// operator-to-aggregator call, not an invalid DatabaseSecretClaim spec, so it
// must not flow through handleAggregatorErr's permanent 400/403 mapping.
// Existing Secrets are intentionally preserved: the operator has no Secret
// delete permission, and composite membership is treated as deployment-time
// topology rather than a runtime revocation mechanism.
func (r *DatabaseSecretClaimReconciler) handleCompositeLookupErr(
	ctx context.Context,
	s *dbaasv1.DatabaseSecretClaim,
	err error,
) (ctrl.Result, error) {
	s.Status.FirstNotFoundAt = nil
	msg := fmt.Sprintf("failed to verify composite membership: %v", err)
	log.ErrorC(ctx, "Failed to verify composite membership DatabaseSecretClaim name=%s err=%v", s.Name, err)
	markTransientFailure(&s.Status.Phase, &s.Status.Conditions, s.Generation,
		EventReasonCompositeLookupFailed, msg)
	r.Recorder.Event(s, corev1.EventTypeWarning, EventReasonCompositeLookupFailed,
		"failed to verify composite membership; see the Ready condition and operator logs for details")
	return ctrl.Result{}, err
}

// writeSecret converges the target Secret in four steps:
//  1. Try Create.
//  2. On AlreadyExists, re-fetch and retry Create after a deletion race.
//  3. Reject an existing Secret owned by another resource.
//  4. Otherwise update idempotently, recreating after a garbage-collection race.
func (r *DatabaseSecretClaimReconciler) writeSecret(
	ctx context.Context,
	s *dbaasv1.DatabaseSecretClaim,
	secretData map[string][]byte,
	secretKey types.NamespacedName,
	requestID string,
) (ctrl.Result, error) {
	newSecret, err := r.buildOwnedSecret(s, secretData)
	if err != nil {
		return ctrl.Result{}, err
	}

	err = r.Create(ctx, newSecret)
	if err == nil {
		r.markSecretSucceeded(s, requestID, EventReasonSecretCreated,
			"Secret %q created with connection properties (requestId=%s)")
		return ctrl.Result{RequeueAfter: secretRotationSafetyNetInterval}, nil
	}
	if !apierrors.IsAlreadyExists(err) {
		return ctrl.Result{}, err
	}

	existing := &corev1.Secret{}
	if err := r.Get(ctx, secretKey, existing); err != nil {
		if apierrors.IsNotFound(err) {
			// Race: Secret deleted between AlreadyExists and this Get.
			// newSecret is still valid; retry Create directly so the next
			// reconcile does not need another aggregator round-trip.
			retryErr := r.Create(ctx, newSecret)
			if retryErr == nil {
				r.markSecretSucceeded(s, requestID, EventReasonSecretCreated,
					"Secret %q created after deletion race (requestId=%s)")
				return ctrl.Result{RequeueAfter: secretRotationSafetyNetInterval}, nil
			}
			if !apierrors.IsAlreadyExists(retryErr) {
				return ctrl.Result{}, retryErr
			}
			// Double race — let next reconcile reconverge.
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, err
	}

	if conflict, msg := r.ownerConflict(s, existing); conflict {
		return r.markSecretConflict(ctx, s, msg)
	}

	return r.updateOwnedSecret(ctx, s, existing, secretData, requestID)
}

// updateOwnedSecret updates a Secret already confirmed to be owned by s. It
// recreates the Secret if the Update races with garbage collection.
//
// When the existing Secret already carries exactly the credentials and managed
// labels we would write, the Update is skipped entirely: a rotation-triggered
// reconcile that finds unchanged content must not churn the Secret, since every
// rewrite wakes mounting pods via the kubelet's secret sync.
//
// Only a change to connectionProperties.json is treated as a rotation — it
// stamps Status.LastRotatedAt and emits SecretRotated. A metadata.json or label
// backfill (credentials unchanged) still rewrites the Secret but reports plain
// success (SecretCreated reason, no LastRotatedAt, no SecretRotated event), so
// the rotation timestamp stays faithful to its connection-properties contract.
func (r *DatabaseSecretClaimReconciler) updateOwnedSecret(
	ctx context.Context,
	s *dbaasv1.DatabaseSecretClaim,
	existing *corev1.Secret,
	secretData map[string][]byte,
	requestID string,
) (ctrl.Result, error) {
	if secretUpToDate(s, existing, secretData) {
		log.InfoC(ctx, "DatabaseSecretClaim already up-to-date, skipping Secret write name=%s secretName=%s", s.Name, s.Spec.SecretName)
		// Steady state: report the SecretUpToDate Ready reason, emit no event, and
		// do not advance LastRotatedAt — nothing actually changed. Using a neutral
		// reason (rather than reusing SecretCreated) keeps the Ready reason accurate
		// and avoids clobbering a prior SecretRotated reason on the next safety-net poll.
		markSucceeded(&s.Status.Phase, &s.Status.Conditions, s.Generation, ReasonSecretUpToDate)
		return ctrl.Result{RequeueAfter: secretRotationSafetyNetInterval}, nil
	}

	// Only credential changes advance LastRotatedAt and emit SecretRotated;
	// metadata.json or label backfills do not.
	// existing.Data is the pre-update content; secretData is the desired content.
	credentialsChanged := !bytes.Equal(
		existing.Data[secretKeyConnectionProperties],
		secretData[secretKeyConnectionProperties])

	updated := existing.DeepCopy()
	updated.Data = secretData
	if updated.Labels == nil {
		updated.Labels = make(map[string]string)
	}
	updated.Labels["app.kubernetes.io/managed-by"] = "dbaas-operator"
	updated.Labels[appNameLabel] = s.Labels[appNameLabel]
	updated.Labels[bgOperatorExcludeLabel] = "true"

	if !metav1.IsControlledBy(updated, s) {
		if err := ctrl.SetControllerReference(s, updated, r.Scheme); err != nil {
			return ctrl.Result{}, err
		}
	}

	if err := r.Update(ctx, updated); err != nil {
		switch {
		case apierrors.IsConflict(err):
			return ctrl.Result{}, err
		case apierrors.IsNotFound(err):
			// GC deleted the Secret between re-fetch and Update; recreate it.
			recreated, buildErr := r.buildOwnedSecret(s, secretData)
			if buildErr != nil {
				return ctrl.Result{}, buildErr
			}
			createErr := r.Create(ctx, recreated)
			if createErr == nil {
				r.markSecretSucceeded(s, requestID, EventReasonSecretCreated,
					"Secret %q recreated after deletion (requestId=%s)")
				return ctrl.Result{RequeueAfter: secretRotationSafetyNetInterval}, nil
			}
			if !apierrors.IsAlreadyExists(createErr) {
				return ctrl.Result{}, createErr
			}
			// AlreadyExists — another actor beat us with unknown content; let
			// the next reconcile re-fetch and reconverge.
			return ctrl.Result{RequeueAfter: time.Second}, nil
		default:
			return ctrl.Result{}, err
		}
	}
	// The Secret was written. Only stamp LastRotatedAt and emit SecretRotated
	// when the credentials actually changed. A metadata.json or label backfill
	// rewrites the Secret once but is not a rotation, so it must not advance the
	// rotation timestamp nor report SecretRotated.
	if !credentialsChanged {
		log.InfoC(ctx, "DatabaseSecretClaim Secret updated without credential change (metadata/label backfill) name=%s secretName=%s",
			s.Name, s.Spec.SecretName)
		markSucceeded(&s.Status.Phase, &s.Status.Conditions, s.Generation, ReasonSecretUpToDate)
		return ctrl.Result{RequeueAfter: secretRotationSafetyNetInterval}, nil
	}
	now := metav1.Now()
	s.Status.LastRotatedAt = &now
	r.markSecretSucceeded(s, requestID, EventReasonSecretRotated,
		"Secret %q updated with rotated connection properties (requestId=%s)")
	return ctrl.Result{RequeueAfter: secretRotationSafetyNetInterval}, nil
}

// secretUpToDate reports whether the existing Secret already carries exactly
// the connection-properties data and operator-managed labels that a write would set.
// Ownership is checked before this helper is called.
func secretUpToDate(s *dbaasv1.DatabaseSecretClaim, existing *corev1.Secret, desired map[string][]byte) bool {
	if !maps.EqualFunc(existing.Data, desired, bytes.Equal) {
		return false
	}
	if existing.Labels["app.kubernetes.io/managed-by"] != "dbaas-operator" {
		return false
	}
	if existing.Labels[appNameLabel] != s.Labels[appNameLabel] {
		return false
	}
	if existing.Labels[bgOperatorExcludeLabel] != "true" {
		return false
	}
	return true
}

// markSecretSucceeded marks the CR Succeeded with the given Ready reason, emits
// a Normal event under that reason, and logs a confirmation line. reason is one
// of EventReasonSecretCreated (creation / recreation) or EventReasonSecretRotated
// (content changed). eventFormat must be a printf-style format string with two
// placeholders: the secret name and the request ID.
func (r *DatabaseSecretClaimReconciler) markSecretSucceeded(s *dbaasv1.DatabaseSecretClaim, requestID, reason, eventFormat string) {
	log.Infof("DatabaseSecretClaim reconciled successfully name=%s secretName=%s reason=%s", s.Name, s.Spec.SecretName, reason)
	markSucceeded(&s.Status.Phase, &s.Status.Conditions, s.Generation, reason)
	r.Recorder.Eventf(s, corev1.EventTypeNormal, reason, eventFormat, s.Spec.SecretName, requestID)
}

// ownerConflict returns true when the existing Secret is owned by a resource other than s,
// or has no owner at all. msg describes the conflict.
func (r *DatabaseSecretClaimReconciler) ownerConflict(s *dbaasv1.DatabaseSecretClaim, existing *corev1.Secret) (bool, string) {
	refs := existing.GetOwnerReferences()
	if len(refs) == 0 {
		return true, fmt.Sprintf("Secret %q exists with no ownerReference", existing.Name)
	}
	for _, ref := range refs {
		if ref.Controller != nil && *ref.Controller && ref.UID == s.UID {
			return false, ""
		}
	}
	return true, fmt.Sprintf("Secret %q is already owned by another resource", existing.Name)
}

// markSecretConflict sets InvalidConfiguration/SecretConflict and stops reconciliation.
func (r *DatabaseSecretClaimReconciler) markSecretConflict(ctx context.Context, s *dbaasv1.DatabaseSecretClaim, msg string) (ctrl.Result, error) {
	log.InfoC(ctx, "SecretConflict name=%s reason=%s", s.Name, msg)
	r.pollBackoff.forgetObject(s)
	markPermanentFailure(&s.Status.Phase, &s.Status.Conditions, s.Generation, EventReasonSecretConflict, msg)
	r.Recorder.Eventf(s, corev1.EventTypeWarning, EventReasonSecretConflict, "%s", msg)
	return ctrl.Result{}, nil
}

// handleAggregatorErr maps aggregator errors to phase/conditions/events for DatabaseSecretClaim.
// It injects the DatabaseNotFound case before delegating to the shared handler:
//   - 404 + CORE-DBAAS-4006  → BackingOff / DatabaseNotFound  (transient, DB not yet registered)
//   - cross-namespace 403 + CORE-DBAAS-4023 → BackingOff / AccessPolicyNotReady (transient)
//   - 404 without TMF body   → AggregatorError / BackingOff    (BG edge: no active namespace)
//   - 401                    → BackingOff / Unauthorized        (transient)
//   - other 400 / 403        → InvalidConfiguration / AggregatorRejected (permanent)
//   - 5xx / network          → BackingOff / AggregatorError     (transient)
//
// On a continuous DatabaseNotFound streak longer than databaseNotFoundTimeout
// the Ready reason switches to DatabaseNotFoundTimeout and per-cycle Warning
// events stop, but the controller keeps polling so the CR can self-heal if
// the database eventually appears.
func (r *DatabaseSecretClaimReconciler) handleAggregatorErr(
	ctx context.Context,
	s *dbaasv1.DatabaseSecretClaim,
	err error,
	requestID string,
) (ctrl.Result, error) {
	var aggErr *aggregatorclient.AggregatorError
	if errors.As(err, &aggErr) &&
		s.Spec.Classifier.Namespace != "" && s.Spec.Classifier.Namespace != s.Namespace &&
		aggErr.TmfCode == "CORE-DBAAS-4023" {
		// A cross-namespace claim depends on a DatabaseAccessPolicy that may be
		// applied after the claim. Keep this declarative dependency retryable;
		// same-namespace 403 handling remains the existing permanent rejection.
		s.Status.FirstNotFoundAt = nil
		msg := fmt.Sprintf("database access policy does not yet grant service %q the requested role for the database in namespace %q: %s",
			s.Labels[appNameLabel], s.Spec.Classifier.Namespace, aggErr.UserMessage())
		log.InfoC(ctx, "DatabaseAccessPolicy is not ready DatabaseSecretClaim name=%s service=%s databaseNamespace=%s",
			s.Name, s.Labels[appNameLabel], s.Spec.Classifier.Namespace)
		markTransientFailure(&s.Status.Phase, &s.Status.Conditions, s.Generation,
			EventReasonAccessPolicyNotReady, msg)
		r.Recorder.Eventf(s, corev1.EventTypeWarning, EventReasonAccessPolicyNotReady,
			"database access policy does not grant service %q the requested role for the database in namespace %q",
			s.Labels[appNameLabel], s.Spec.Classifier.Namespace)
		return r.pollBackoff.schedule(s), nil
	}
	if errors.As(err, &aggErr) && aggErr.IsDatabaseNotFound() {
		now := metav1.Now()
		if s.Status.FirstNotFoundAt == nil {
			s.Status.FirstNotFoundAt = &now
		}
		elapsed := now.Sub(s.Status.FirstNotFoundAt.Time)

		if elapsed < databaseNotFoundTimeout {
			markTransientFailure(&s.Status.Phase, &s.Status.Conditions, s.Generation,
				EventReasonDatabaseNotFound, aggErr.UserMessage())
			r.Recorder.Eventf(s, corev1.EventTypeWarning, EventReasonDatabaseNotFound,
				"database not found in dbaas-aggregator, waiting for provisioning (requestId=%s)", requestID)
			return r.pollBackoff.schedule(s), nil
		}

		// Past the timeout: emit the one-shot DatabaseNotFoundTimeout Warning
		// only on the reconcile that first crosses the threshold. The Ready
		// reason itself is the marker — once it is DatabaseNotFoundTimeout, no
		// further events are emitted, but polling continues so a late-arriving
		// database can still unstick the CR.
		ready := meta.FindStatusCondition(s.Status.Conditions, conditionTypeReady)
		if ready == nil || ready.Reason != EventReasonDatabaseNotFoundTimeout {
			log.InfoC(ctx, "DatabaseNotFound timeout exceeded name=%s elapsed=%s requestId=%s",
				s.Name, elapsed.Round(time.Second), requestID)
			r.Recorder.Eventf(s, corev1.EventTypeWarning, EventReasonDatabaseNotFoundTimeout,
				"database not found in dbaas-aggregator for %s; polling continues but operator action may be required (requestId=%s)",
				elapsed.Round(time.Second), requestID)
		}
		markTransientFailure(&s.Status.Phase, &s.Status.Conditions, s.Generation,
			EventReasonDatabaseNotFoundTimeout,
			fmt.Sprintf("database not found in dbaas-aggregator for %s — operator action may be required",
				elapsed.Round(time.Second)))
		return r.pollBackoff.schedule(s), nil
	}
	// Non-NotFound failure path — drop the wait marker so a future 404 starts a fresh streak.
	s.Status.FirstNotFoundAt = nil
	result, callErr := handleAggregatorError(&s.Status.Phase, &s.Status.Conditions, s.Generation,
		r.Recorder, s, err, requestID)
	if callErr == nil {
		// A nil error means handleAggregatorError classified this as a permanent
		// failure (no requeue) rather than a transient one left for the rate
		// limiter — clear the backoff so a future retry starts fresh.
		r.pollBackoff.forgetObject(s)
	}
	return result, callErr
}

// Secret data keys written by the operator and consumed by dbaas-client.
const (
	// secretKeyConnectionProperties holds the connectionProperties map returned
	// by dbaas-aggregator (dynamic shape, dictated by the adapter).
	secretKeyConnectionProperties = "connectionProperties.json"
	// secretKeyMetadata holds the self-describing descriptor (classifier, type,
	// userRole) that lets dbaas-client match a mounted Secret to a request.
	secretKeyMetadata = "metadata.json"
)

// secretMetadata is the self-describing descriptor stored under
// secretKeyMetadata. dbaas-client matches a mounted Secret to a request by
// (classifier, type, userRole). The classifier is the same canonical flat map
// the operator sends to dbaas-aggregator — namespace defaulted to
// metadata.namespace, empty optional fields omitted — so both sides agree on
// the key. UserRole is the requested role (DatabaseSecretClaim.spec.userRole), not
// the role the aggregator resolved at runtime; it is omitted when empty.
//
// Id, Name, Namespace, and Settings mirror the aggregator's
// DatabaseResponseV3SingleCP so dbaas-client can reconstruct a full LogicalDb
// from a mounted Secret without a REST call. They are descriptive only (not
// part of the match key) and are omitted when empty; Id in particular may be
// empty because the aggregator returns it best-effort on a by-classifier lookup.
type secretMetadata struct {
	Classifier map[string]any `json:"classifier"`
	Type       string         `json:"type"`
	UserRole   string         `json:"userRole,omitempty"`
	ID         string         `json:"id,omitempty"`
	Name       string         `json:"name,omitempty"`
	Namespace  string         `json:"namespace,omitempty"`
	Settings   map[string]any `json:"settings,omitempty"`
}

// buildSecretData serializes the connectionProperties and the self-describing
// metadata descriptor into the two keys of the managed Secret. The descriptor
// classifier is canonicalized identically to the aggregator request (see
// ClassifierFlatMap / EffectiveClassifier) so dbaas-client can match it, and the
// id/name/namespace/settings fields mirror the aggregator response so the client
// can reconstruct a full LogicalDb from the mounted Secret.
func buildSecretData(s *dbaasv1.DatabaseSecretClaim, dbResp *aggregatorclient.DatabaseResponseSingleCP) (map[string][]byte, error) {
	connRaw, err := json.Marshal(dbResp.ConnectionProperties)
	if err != nil {
		return nil, fmt.Errorf("marshal connectionProperties: %w", err)
	}
	metaRaw, err := json.Marshal(secretMetadata{
		Classifier: dbaasv1.ClassifierFlatMap(dbaasv1.EffectiveClassifier(s.Spec.Classifier, s.Namespace)),
		Type:       s.Spec.Type,
		UserRole:   s.Spec.UserRole,
		ID:         dbResp.ID,
		Name:       dbResp.Name,
		Namespace:  dbResp.Namespace,
		Settings:   dbResp.Settings,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal metadata: %w", err)
	}
	return map[string][]byte{
		secretKeyConnectionProperties: connRaw,
		secretKeyMetadata:             metaRaw,
	}, nil
}

// specOrRotationTriggerPredicate fires a reconcile on (a) a spec change
// (generation bump), (b) a change to app.kubernetes.io/name, or (c) a change
// to the rotation-trigger annotation that
// the rotation poller patches when dbaas-aggregator reports a credentials
// rotation. Plain GenerationChangedPredicate is not enough here: the poller
// only mutates an annotation, which does not bump generation, so a rotation
// would otherwise be filtered out and never reconciled.
//
// Only Update is customized; Create and Delete use predicate.Funcs defaults.
type specOrRotationTriggerPredicate struct{ predicate.Funcs }

func (specOrRotationTriggerPredicate) Update(e event.UpdateEvent) bool {
	if e.ObjectOld == nil || e.ObjectNew == nil {
		return false
	}
	if e.ObjectOld.GetGeneration() != e.ObjectNew.GetGeneration() {
		return true
	}
	if e.ObjectOld.GetLabels()[appNameLabel] != e.ObjectNew.GetLabels()[appNameLabel] {
		return true
	}
	return e.ObjectOld.GetAnnotations()[dbaasv1.AnnotationRotationTrigger] !=
		e.ObjectNew.GetAnnotations()[dbaasv1.AnnotationRotationTrigger]
}

// SetupWithManager registers indexes and watches for DatabaseSecretClaim reconciliation.
func (r *DatabaseSecretClaimReconciler) SetupWithManager(mgr ctrl.Manager, config RateLimiterConfig) error {
	if err := mgr.GetFieldIndexer().IndexField(
		context.Background(),
		&dbaasv1.DatabaseSecretClaim{},
		secretNameIndex,
		func(obj client.Object) []string {
			return []string{obj.(*dbaasv1.DatabaseSecretClaim).Spec.SecretName}
		},
	); err != nil {
		return err
	}

	if err := mgr.GetFieldIndexer().IndexField(
		context.Background(),
		&dbaasv1.DatabaseSecretClaim{},
		dbaasv1.ClassifierTypeIndex,
		func(obj client.Object) []string {
			ds := obj.(*dbaasv1.DatabaseSecretClaim)
			// Default the classifier namespace to metadata.namespace so the index
			// key matches the always-namespaced classifier carried in the rotation
			// poller's changed-databases feed (see EffectiveClassifier).
			c := dbaasv1.EffectiveClassifier(ds.Spec.Classifier, ds.Namespace)
			return []string{dbaasv1.ClassifierIndexKey(c, ds.Spec.Type)}
		},
	); err != nil {
		return err
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&dbaasv1.DatabaseSecretClaim{},
			builder.WithPredicates(specOrRotationTriggerPredicate{})).
		// Re-enqueue siblings that share spec.secretName when any DatabaseSecretClaim
		// in the namespace is created, deleted, or has a spec change. This lets
		// a loser CR recover automatically once the older claimant is removed or
		// rebinds to a different secret name; without this watch, a CR stuck in
		// SecretConflict would never be re-reconciled (its own spec hasn't changed).
		// GenerationChangedPredicate filters out status-only updates so the
		// fan-out doesn't run on every status patch.
		Watches(&dbaasv1.DatabaseSecretClaim{},
			handler.EnqueueRequestsFromMapFunc(r.enqueueSiblingsBySecretName),
			builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		WithOptions(config.controllerOptions()).
		Named("databasesecretclaim").
		Complete(r)
}

// enqueueSiblingsBySecretName re-enqueues every DatabaseSecretClaim in the same
// namespace that shares spec.secretName with the given object, excluding the
// object itself. It fires on create/update/delete of any DatabaseSecretClaim so that
// CRs sitting in SecretConflict can recover automatically once the older
// claimant is removed or rebinds.
func (r *DatabaseSecretClaimReconciler) enqueueSiblingsBySecretName(ctx context.Context, obj client.Object) []reconcile.Request {
	ds, ok := obj.(*dbaasv1.DatabaseSecretClaim)
	if !ok || ds.Spec.SecretName == "" {
		return nil
	}
	list := &dbaasv1.DatabaseSecretClaimList{}
	if err := r.List(ctx, list,
		client.InNamespace(ds.Namespace),
		client.MatchingFields{secretNameIndex: ds.Spec.SecretName},
	); err != nil {
		log.ErrorC(ctx, "enqueueSiblingsBySecretName: list DatabaseSecretClaims in %s: %v", ds.Namespace, err)
		return nil
	}
	reqs := make([]reconcile.Request, 0, len(list.Items))
	for i := range list.Items {
		if list.Items[i].UID == ds.UID {
			continue
		}
		r.stampSiblingTrigger(list.Items[i].Namespace + "/" + list.Items[i].Name)
		reqs = append(reqs, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&list.Items[i])})
	}
	return reqs
}

func (r *DatabaseSecretClaimReconciler) triggerForSecretClaim(key string, s *dbaasv1.DatabaseSecretClaim) string {
	switch {
	case r.consumeRotationTrigger(key, s.Annotations[dbaasv1.AnnotationRotationTrigger]):
		return triggerRotation
	case r.consumeSiblingTrigger(key):
		return triggerSiblingSecretClaim
	case isReadyForGeneration(s.Status.Conditions, s.Generation):
		return triggerSafetyNet
	default:
		return triggerSpecChange
	}
}

func (r *DatabaseSecretClaimReconciler) stampSiblingTrigger(key string) {
	r.triggerMu.Lock()
	defer r.triggerMu.Unlock()
	if r.siblingTriggerStamps == nil {
		r.siblingTriggerStamps = make(map[string]struct{})
	}
	r.siblingTriggerStamps[key] = struct{}{}
}

func (r *DatabaseSecretClaimReconciler) consumeSiblingTrigger(key string) bool {
	r.triggerMu.Lock()
	defer r.triggerMu.Unlock()
	if _, ok := r.siblingTriggerStamps[key]; !ok {
		return false
	}
	delete(r.siblingTriggerStamps, key)
	return true
}

func (r *DatabaseSecretClaimReconciler) clearSiblingTrigger(key string) {
	r.triggerMu.Lock()
	defer r.triggerMu.Unlock()
	delete(r.siblingTriggerStamps, key)
}

func (r *DatabaseSecretClaimReconciler) consumeRotationTrigger(key, current string) bool {
	r.triggerMu.Lock()
	defer r.triggerMu.Unlock()
	if r.rotationTriggerValues == nil {
		r.rotationTriggerValues = make(map[string]string)
	}
	previous, seen := r.rotationTriggerValues[key]
	r.rotationTriggerValues[key] = current
	return seen && current != "" && current != previous
}

func (r *DatabaseSecretClaimReconciler) clearRotationTrigger(key string) {
	r.triggerMu.Lock()
	defer r.triggerMu.Unlock()
	delete(r.rotationTriggerValues, key)
}

func (r *DatabaseSecretClaimReconciler) buildOwnedSecret(
	owner *dbaasv1.DatabaseSecretClaim,
	data map[string][]byte,
) (*corev1.Secret, error) {
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      owner.Spec.SecretName,
			Namespace: owner.Namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "dbaas-operator",
				appNameLabel:                   owner.Labels[appNameLabel],
				bgOperatorExcludeLabel:         "true",
			},
		},
		Type: corev1.SecretTypeOpaque,
		Data: data,
	}

	if err := ctrl.SetControllerReference(owner, sec, r.Scheme); err != nil {
		return nil, err
	}

	return sec, nil
}
