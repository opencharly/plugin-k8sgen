package k8sgen

import "github.com/opencharly/spec/spec"

// clusterspec.go — the plugin's OWN view of the `kubernetes:` cluster template.
//
// opencharly/spec#304 unit 5 moves the authored `#Kubernetes` body (and the Go type generated
// from it) into the plugin that SERVES the kind, so this plugin can no longer borrow
// `spec.Kubernetes` to read the cluster policy it generates against. The kernel already ships
// the body OPAQUELY (Cutover K: `#KubernetesGenInput.cluster_raw`), and the contract's own note
// says the decoder is this plugin — "the full cluster model rides opaquely in Raw and is
// decoded by candy/plugin-k8sgen, never the kernel".
//
// So this file carries exactly the fields the generator READS, with the authored JSON tags.
// It is deliberately not a mirror of the whole body: a plugin that grows a field here is a
// plugin that reads it, and anything else stays in the body, untyped by anybody.

// clusterSpec is the cluster policy the Kustomize tree is generated against: the fields of
// DESIGN.cue's #KubernetesFields this generator reads (plugin-substrate's #ClusterPolicy).
type clusterSpec struct {
	// AdmissionPolicy is the list of policy names the cluster enforces on admission.
	AdmissionPolicy []string `json:"admission_policy"`
	// Default is the cluster's `default:` (#NodeDefault): the placement its workloads take where
	// they name none (D-DEP-1).
	Default clusterDefault `json:"default"`
	// Ingress is the ingress provisioner and its cert issuer; naming the provisioner is what
	// makes the cluster generate an Ingress.
	Ingress clusterIngress `json:"ingress"`
	// Storage is the storage provisioner a claim gets when it names none.
	Storage clusterStorage `json:"storage"`
	// Label and Annotation are added to every object the cluster applies.
	Label      map[string]string `json:"label"`
	Annotation map[string]string `json:"annotation"`
}

// clusterDefault is the part of the cluster's #NodeDefault this generator reads.
type clusterDefault struct {
	Placement spec.Placement `json:"placement"`
}

// clusterIngress is #ClusterIngress.
type clusterIngress struct {
	Name   string `json:"name"`
	Issuer string `json:"issuer"`
}

// clusterStorage is #ClusterStorage.
type clusterStorage struct {
	Name string `json:"name"`
}

// genInput is the plugin's own view of the generation request: the contract wire
// (spec.KubernetesGenInput, embedded so the JSON decodes exactly as it always has) plus the
// cluster body decoded into clusterSpec. The kernel sends the cluster OPAQUELY in
// `cluster_raw` (Cutover K); this plugin owns the decode, so no contract type is needed for it.
type genInput struct {
	spec.KubernetesGenInput
	cluster clusterSpec
}
