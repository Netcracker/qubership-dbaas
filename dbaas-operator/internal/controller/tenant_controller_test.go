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

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	dbaasv1 "github.com/netcracker/qubership-dbaas/dbaas-operator/api/v1"
)

var _ = Describe("Tenant Controller", func() {
	const (
		tenantNS   = "default"
		externalID = "tenant-ext-1"
	)

	var (
		reconciler     *TenantReconciler
		fakeRecorder   *record.FakeRecorder
		cleanupObjects []client.Object
	)

	createTenant := func(name, namespace, operatorNamespace, tenantName, externalID string) *dbaasv1.Tenant {
		GinkgoHelper()
		clusterTenant := &dbaasv1.Tenant{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: namespace,
			},
			Spec: dbaasv1.TenantSpec{
				OperatorNamespace: operatorNamespace,
				TenantName:        tenantName,
				ExternalID:        externalID,
			},
		}
		Expect(k8sClient.Create(ctx, clusterTenant)).To(Succeed())
		cleanupObjects = append(cleanupObjects, clusterTenant.DeepCopy())
		return clusterTenant
	}

	reconcileAndFetchTenant := func(key types.NamespacedName) (*dbaasv1.Tenant, reconcile.Result, error) {
		return reconcileAndFetchObject(reconciler, key, func() *dbaasv1.Tenant {
			return &dbaasv1.Tenant{}
		})
	}

	BeforeEach(func() {
		fakeRecorder = record.NewFakeRecorder(32)
		cleanupObjects = nil
		reconciler = &TenantReconciler{
			Client:      k8sClient,
			Scheme:      k8sClient.Scheme(),
			Recorder:    fakeRecorder,
			MyNamespace: testOperatorNamespace,
		}
	})

	AfterEach(func() {
		for _, obj := range cleanupObjects {
			deleteIfExists(obj)
		}
		cleanupObjects = nil
		drainRecordedEvents(fakeRecorder.Events)
	})

	It("reports Ready for a claimed Tenant without adding a finalizer", func() {
		clusterTenant := createTenant("test-tenant-ready", tenantNS,
			testOperatorNamespace, "acme", externalID)
		key := client.ObjectKeyFromObject(clusterTenant)

		stored, result, err := reconcileAndFetchTenant(key)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(BeZero())
		Expect(stored.Finalizers).To(BeEmpty())
		Expect(stored.Status.Phase).To(Equal(dbaasv1.PhaseSucceeded))
		Expect(stored.Status.ObservedGeneration).To(Equal(stored.Generation))
		Expect(stored.Status.RegisteredExternalID).To(BeEmpty())
		Expect(stored.Status.LastRequestID).NotTo(BeEmpty())

		readyCond := findCondition(stored.Status.Conditions, conditionTypeReady)
		Expect(readyCond).NotTo(BeNil())
		Expect(readyCond.Status).To(Equal(metav1.ConditionTrue))
		Expect(readyCond.Reason).To(Equal(EventReasonTenantRegistered))
		Expect(readyCond.ObservedGeneration).To(Equal(stored.Generation))
		stalledCond := findCondition(stored.Status.Conditions, conditionTypeStalled)
		Expect(stalledCond).NotTo(BeNil())
		Expect(stalledCond.Status).To(Equal(metav1.ConditionFalse))

		expectRecordedEvent(fakeRecorder.Events, "Normal", EventReasonTenantRegistered)
	})

	It("skips a Tenant assigned to another operator without mutating it", func() {
		foreignTenant := createTenant("test-tenant-foreign", tenantNS,
			testForeignOperatorNamespace, "acme", externalID)
		key := client.ObjectKeyFromObject(foreignTenant)

		stored, result, err := reconcileAndFetchTenant(key)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(BeZero())
		Expect(stored.Finalizers).To(BeEmpty())
		Expect(stored.Status.Phase).To(BeEmpty())
		expectNoRecordedEvent(fakeRecorder.Events)
	})

	It("converges Ready again after tenantName and externalId updates", func() {
		clusterTenant := createTenant("test-tenant-update", tenantNS,
			testOperatorNamespace, "acme", externalID)
		key := client.ObjectKeyFromObject(clusterTenant)

		stored, _, err := reconcileAndFetchTenant(key)
		Expect(err).NotTo(HaveOccurred())
		Expect(stored.Status.Phase).To(Equal(dbaasv1.PhaseSucceeded))
		previousGeneration := stored.Generation

		stored.Spec.TenantName = "renamed"
		stored.Spec.ExternalID = "tenant-ext-updated"
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())

		updated, _, err := reconcileAndFetchTenant(key)
		Expect(err).NotTo(HaveOccurred())
		Expect(updated.Finalizers).To(BeEmpty())
		Expect(updated.Generation).To(BeNumerically(">", previousGeneration))
		Expect(updated.Status.Phase).To(Equal(dbaasv1.PhaseSucceeded))
		Expect(updated.Status.ObservedGeneration).To(Equal(updated.Generation))
		readyCond := findCondition(updated.Status.Conditions, conditionTypeReady)
		Expect(readyCond).NotTo(BeNil())
		Expect(readyCond.Status).To(Equal(metav1.ConditionTrue))
		Expect(readyCond.Reason).To(Equal(EventReasonTenantRegistered))
	})

	It("deletes a Tenant without finalizer cleanup", func() {
		clusterTenant := createTenant("test-tenant-delete", tenantNS,
			testOperatorNamespace, "acme", externalID)
		key := client.ObjectKeyFromObject(clusterTenant)

		stored, _, err := reconcileAndFetchTenant(key)
		Expect(err).NotTo(HaveOccurred())
		Expect(stored.Finalizers).To(BeEmpty())
		drainRecordedEvents(fakeRecorder.Events)
		Expect(k8sClient.Delete(ctx, stored)).To(Succeed())

		Eventually(func() bool {
			current := &dbaasv1.Tenant{}
			err := k8sClient.Get(ctx, key, current)
			return apierrors.IsNotFound(err)
		}, time.Second*5).Should(BeTrue())
		expectNoRecordedEvent(fakeRecorder.Events)
	})
})
