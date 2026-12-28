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

package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// TenantSpec defines the desired state of Tenant.
//
// A Tenant registers an active tenant in a deployment namespace. The current
// MVP only reports it Ready.
type TenantSpec struct {
	// operatorNamespace is the namespace where the dbaas-operator instance
	// responsible for this resource is deployed. It must match that operator's
	// CLOUD_NAMESPACE and is immutable after creation.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// The Pattern requires an RFC-1123 label, so a value that cannot name a
	// namespace (whitespace, uppercase, a slash, a leading or trailing hyphen)
	// is rejected at admission instead of silently never matching a CLOUD_NAMESPACE.
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.operatorNamespace is immutable after creation"
	OperatorNamespace string `json:"operatorNamespace"`

	// tenantName is the tenant's name in the platform tenant registry.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:Pattern=`\S`
	TenantName string `json:"tenantName"`

	// externalId is the tenant identifier, an opaque non-empty string.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:Pattern=`\S`
	ExternalID string `json:"externalId"`
}

// TenantStatus defines the observed state of Tenant.
type TenantStatus struct {
	OperatorStatus `json:",inline"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:selectablefield:JSONPath=".spec.operatorNamespace"
// +kubebuilder:resource:scope=Namespaced,path=tenants,singular=tenant,shortName=dbten,categories=dbaas
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="TenantName",type="string",JSONPath=".spec.tenantName"
// +kubebuilder:printcolumn:name="ExternalId",type="string",JSONPath=".spec.externalId"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Tenant registers an active tenant in a deployment namespace. The current MVP
// only reports it Ready.
type Tenant struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec defines the desired state of Tenant.
	Spec TenantSpec `json:"spec"`

	// status defines the observed state of Tenant.
	// +optional
	Status TenantStatus `json:"status,omitempty"`
}

func (t *Tenant) SetObservedGeneration(generation int64) {
	t.Status.ObservedGeneration = generation
}

// +kubebuilder:object:root=true

// TenantList contains a list of Tenant.
type TenantList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Tenant `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Tenant{}, &TenantList{})
}
