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

// +kubebuilder:rbac:groups=dbaas.netcracker.com,resources=dbaastenants,verbs=get;list;watch
// +kubebuilder:rbac:groups=dbaas.netcracker.com,resources=dbaastenants/status,verbs=get;update;patch

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"

	dbaasv1 "github.com/netcracker/qubership-dbaas/dbaas-operator/api/v1"
)

// DBaaSTenantReconciler reconciles DBaaSTenant objects.
//
// MVP scope: a DBaaSTenant assigned to this operator is reported Ready=True. It
// adds no finalizer, performs no spec validation, and makes no DBaaS calls.
type DBaaSTenantReconciler struct {
	client.Client
	Scheme      *runtime.Scheme
	Recorder    record.EventRecorder
	MyNamespace string
}

func (r *DBaaSTenantReconciler) Reconcile(ctx context.Context, req ctrl.Request) (result ctrl.Result, retErr error) {
	ctx, requestID := initReconcileContext(ctx)

	tenant := &dbaasv1.DBaaSTenant{}
	if err := r.Get(ctx, req.NamespacedName, tenant); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !isEligibleForOperator(ctx, tenant.Spec.OperatorNamespace, r.MyNamespace,
		tenant.Namespace, tenant.Name, "DBaaSTenant") {
		return ctrl.Result{}, nil
	}
	recordReconcileTrigger(controllerDBT, triggerSpecChange)

	original := tenant.DeepCopy()
	defer func() {
		patchStatusOnExit(ctx, r.Status(), tenant, original, &retErr,
			func(tenant *dbaasv1.DBaaSTenant, _ error) bool {
				return isTerminal(tenant.Status.Conditions, tenant.Generation)
			},
			"DBaaSTenant")
	}()

	tenant.Status.Phase = dbaasv1.PhaseProcessing
	tenant.Status.LastRequestID = requestID

	markSucceeded(&tenant.Status.Phase, &tenant.Status.Conditions, tenant.Generation, EventReasonTenantRegistered)
	log.InfoC(ctx, "DBaaSTenant registered namespace=%s name=%s externalId=%s requestId=%s",
		tenant.Namespace, tenant.Name, tenant.Spec.ExternalID, requestID)
	r.Recorder.Eventf(tenant, corev1.EventTypeNormal, EventReasonTenantRegistered,
		"DBaaSTenant registered (externalId=%s, requestId=%s)",
		tenant.Spec.ExternalID, requestID)
	return ctrl.Result{}, nil
}

func (r *DBaaSTenantReconciler) SetupWithManager(mgr ctrl.Manager, config RateLimiterConfig) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&dbaasv1.DBaaSTenant{},
			builder.WithPredicates(generationOrLifecycleChangedPredicate())).
		WithOptions(config.controllerOptions()).
		Named("dbaastenant").
		Complete(r)
}
