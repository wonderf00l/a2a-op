package v1alpha2

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,shortName=ae
// +kubebuilder:printcolumn:name="AgentId",type=string,JSONPath=`.spec.agentId`
// +kubebuilder:printcolumn:name="Version",type=string,JSONPath=`.spec.agentVersion`
// +kubebuilder:printcolumn:name="Protocol",type=string,JSONPath=`.spec.protocol`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type AgentEntry struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentEntrySpec   `json:"spec"`
	Status AgentEntryStatus `json:"status,omitempty"`
}

type AgentEntrySpec struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	Description string `json:"description"`

	// +kubebuilder:validation:MinLength=1
	AgentId string `json:"agentId"`

	// +kubebuilder:validation:MinLength=1
	AgentVersion string `json:"agentVersion"`

	// +kubebuilder:validation:Enum=A2A;ACP;LAP
	Protocol string `json:"protocol"`

	Transport AgentEntryTransport `json:"transport"`

	ExportTo []string `json:"exportTo,omitempty"`

	// +kubebuilder:validation:MinLength=1
	AgentCard string `json:"agentCard"`
}

type AgentEntryTransport struct {
	// +kubebuilder:validation:Enum=REST;JSONRPC;gRPC
	Type string `json:"type"`

	// +kubebuilder:validation:MinLength=1
	Host string `json:"host"`

	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	Port int32 `json:"port"`

	BasePath string `json:"basePath,omitempty"`
}

// +kubebuilder:validation:Enum=Processed;Failed
type AgentEntryPhase string

const (
	AgentEntryPhaseProcessed AgentEntryPhase = "Processed"
	AgentEntryPhaseFailed    AgentEntryPhase = "Failed"
)

type AgentEntryStatus struct {
	Phase              AgentEntryPhase `json:"phase,omitempty"`
	Message            string          `json:"message,omitempty"`
	ObservedGeneration int64           `json:"observedGeneration,omitempty"`
}

// +kubebuilder:object:root=true
type AgentEntryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentEntry `json:"items"`
}
