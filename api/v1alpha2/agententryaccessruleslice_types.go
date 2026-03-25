package v1alpha2

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,shortName=aears
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type AgentEntryAccessRuleSlice struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentEntryAccessRuleSliceSpec   `json:"spec"`
	Status AgentEntryAccessRuleSliceStatus `json:"status,omitempty"`
}

type AgentEntryAccessRuleSliceSpec struct {
	ExportTo []string `json:"exportTo,omitempty"`
	// +kubebuilder:validation:MinItems=1
	Rules []AccessRule `json:"rules"`
}

type AccessRule struct {
	AgentEntry AccessRuleAgentEntry `json:"agentEntry"`
	// +kubebuilder:validation:MinItems=1
	AccessList []string `json:"accessList"`
}

type AccessRuleAgentEntry struct {
	// +kubebuilder:validation:MinLength=1
	AgentId      string `json:"agentId"`
	AgentVersion string `json:"agentVersion,omitempty"`
	// +kubebuilder:validation:Enum=A2A;ACP;LAP
	Protocol string `json:"protocol,omitempty"`
}

// +kubebuilder:validation:Enum=Processed;Failed
type AccessRuleSlicePhase string

const (
	AccessRuleSlicePhaseProcessed AccessRuleSlicePhase = "Processed"
	AccessRuleSlicePhaseFailed    AccessRuleSlicePhase = "Failed"
)

type AgentEntryAccessRuleSliceStatus struct {
	Phase              AccessRuleSlicePhase `json:"phase,omitempty"`
	Message            string               `json:"message,omitempty"`
	ObservedGeneration int64                `json:"observedGeneration,omitempty"`
}

// +kubebuilder:object:root=true
type AgentEntryAccessRuleSliceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentEntryAccessRuleSlice `json:"items"`
}
