// Package v1alpha2 содержит API типы версии v1alpha2 для группы ai.synapse.sber.
// +kubebuilder:object:generate=true
// +groupName=ai.synapse.sber
package v1alpha2

import (
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

var (
	GroupVersion = schema.GroupVersion{
		Group:   "ai.synapse.sber",
		Version: "v1alpha2",
	}

	SchemeBuilder = &scheme.Builder{GroupVersion: GroupVersion}
	AddToScheme   = SchemeBuilder.AddToScheme
)

func init() {
	SchemeBuilder.Register(
		&AgentEntry{},
		&AgentEntryList{},
		&AgentEntryAccessRuleSlice{},
		&AgentEntryAccessRuleSliceList{},
	)
}
