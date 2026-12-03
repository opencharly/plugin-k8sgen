package k8sgen

import (
	"encoding/json"
	"testing"

	"github.com/opencharly/spec/spec"
)

// generateFromClusterBody decodes an authored cluster body exactly as Invoke does (cluster_raw →
// clusterSpec) and generates the tree, returning each generated doc by its relative path.
func generateFromClusterBody(t *testing.T, body string, deploy spec.Deploy) map[string]map[string]any {
	t.Helper()
	var cluster clusterSpec
	if err := json.Unmarshal([]byte(body), &cluster); err != nil {
		t.Fatalf("decode cluster body: %v", err)
	}
	reply, err := GenerateTree(genInput{
		KubernetesGenInput: spec.KubernetesGenInput{DeploymentName: "web", ImageRef: "registry/web:1", Ports: []string{"8080"}, Deploy: deploy},
		cluster:            cluster,
	})
	if err != nil {
		t.Fatalf("GenerateTree: %v", err)
	}
	out := map[string]map[string]any{}
	for _, f := range reply.Files {
		var doc map[string]any
		if err := json.Unmarshal(f.Doc, &doc); err != nil {
			t.Fatalf("decode %s: %v", f.RelPath, err)
		}
		out[f.RelPath] = doc
	}
	return out
}

func dig(m map[string]any, path ...string) any {
	var cur any = m
	for _, k := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[k]
	}
	return cur
}

// TestGenerateTree_ClusterPolicy pins every #KubernetesFields policy field the generator reads,
// decoded from the authored body: the cluster's `default.placement` (namespace, pull policy and
// secrets, priority, tolerations, node selector, storage), `admission_policy` as a list,
// `storage.name`, `ingress.{name, issuer}`, and `label` / `annotation`.
func TestGenerateTree_ClusterPolicy(t *testing.T) {
	body := `{
		"box": "",
		"admission_policy": ["restricted"],
		"storage": {"name": "local-path"},
		"ingress": {"name": "traefik", "issuer": "letsencrypt"},
		"default": {"placement": {
			"namespace": "demo", "pull_policy": "IfNotPresent", "pull_secret": ["lab-registry"],
			"priority": "batch", "node_selector": {"os": "linux"},
			"toleration": [{"key": "dedicated", "operator": "Equal", "value": "lab", "effect": "NoSchedule"}]
		}},
		"label": {"team": "lab"},
		"annotation": {"owner": "charly"}
	}`
	docs := generateFromClusterBody(t, body, spec.Deploy{
		Deploy:  &spec.KubernetesDeploy{Workload: "Deployment"},
		Storage: []spec.DeployStorage{{Name: "data", Size: "1Gi", Path: "/data"}},
		Expose:  &spec.DeployExpose{Host: "web.example.com", Port: "8080", TLS: true},
	})

	if got := dig(docs["overlays/default/kustomization.yaml"], "namespace"); got != "demo" {
		t.Errorf("overlay namespace = %v, want demo (default.placement.namespace)", got)
	}
	pod, _ := dig(docs["base/deployment.yaml"], "spec", "template", "spec").(map[string]any)
	if pod == nil {
		t.Fatalf("no pod spec in base/deployment.yaml: %v", docs["base/deployment.yaml"])
	}
	c0, _ := pod["containers"].([]any)[0].(map[string]any)
	if c0["imagePullPolicy"] != "IfNotPresent" {
		t.Errorf("imagePullPolicy = %v, want IfNotPresent", c0["imagePullPolicy"])
	}
	if s, _ := pod["imagePullSecrets"].([]any); len(s) != 1 || dig(s[0].(map[string]any), "name") != "lab-registry" {
		t.Errorf("imagePullSecrets = %v, want [lab-registry]", pod["imagePullSecrets"])
	}
	if pod["priorityClassName"] != "batch" {
		t.Errorf("priorityClassName = %v, want batch", pod["priorityClassName"])
	}
	if tol, _ := pod["tolerations"].([]any); len(tol) != 1 || dig(tol[0].(map[string]any), "key") != "dedicated" {
		t.Errorf("tolerations = %v, want the one authored toleration", pod["tolerations"])
	}
	if dig(pod, "nodeSelector", "os") != "linux" {
		t.Errorf("nodeSelector = %v, want os=linux", pod["nodeSelector"])
	}
	if dig(pod, "securityContext", "runAsNonRoot") != true {
		t.Errorf("securityContext = %v, want runAsNonRoot for the restricted admission policy", pod["securityContext"])
	}

	pvc := docs["base/pvc-web-data.yaml"]
	if got := dig(pvc, "spec", "storageClassName"); got != "local-path" {
		t.Errorf("storageClassName = %v, want local-path (storage.name)", got)
	}
	if modes, _ := dig(pvc, "spec", "accessModes").([]any); len(modes) != 1 || modes[0] != "ReadWriteOnce" {
		t.Errorf("accessModes = %v, want [ReadWriteOnce]", dig(pvc, "spec", "accessModes"))
	}

	ing := docs["base/ingress.yaml"]
	if ing == nil {
		t.Fatal("no Ingress generated although the cluster names its ingress provisioner")
	}
	if got := dig(ing, "spec", "ingressClassName"); got != "traefik" {
		t.Errorf("ingressClassName = %v, want traefik (ingress.name)", got)
	}
	if got := dig(ing, "metadata", "annotations", "cert-manager.io/cluster-issuer"); got != "letsencrypt" {
		t.Errorf("cluster-issuer annotation = %v, want letsencrypt (ingress.issuer)", got)
	}
	rules, _ := dig(ing, "spec", "rules").([]any)
	paths, _ := dig(rules[0].(map[string]any), "http", "paths").([]any)
	if pt := dig(paths[0].(map[string]any), "pathType"); pt != "Prefix" {
		t.Errorf("pathType = %v, want Prefix", pt)
	}

	kz := docs["base/kustomization.yaml"]
	if dig(kz, "commonAnnotations", "owner") != "charly" {
		t.Errorf("commonAnnotations = %v, want owner=charly (annotation)", kz["commonAnnotations"])
	}
	labels, _ := kz["labels"].([]any)
	if len(labels) != 1 || dig(labels[0].(map[string]any), "pairs", "team") != "lab" {
		t.Errorf("labels = %v, want team=lab among the pairs (label)", kz["labels"])
	}
}

// TestGenerateTree_PlacementStorageWinsOverClusterStorage: a claim uses the placement's storage
// provisioner, else the cluster's storage.name.
func TestGenerateTree_PlacementStorageWinsOverClusterStorage(t *testing.T) {
	body := `{"box": "", "storage": {"name": "local-path"}, "default": {"placement": {"storage": "fast-ssd"}}}`
	docs := generateFromClusterBody(t, body, spec.Deploy{
		Deploy:  &spec.KubernetesDeploy{Workload: "Deployment"},
		Storage: []spec.DeployStorage{{Name: "data"}},
	})
	if got := dig(docs["base/pvc-web-data.yaml"], "spec", "storageClassName"); got != "fast-ssd" {
		t.Errorf("storageClassName = %v, want fast-ssd (default.placement.storage)", got)
	}
}

// TestGenerateTree_NoIngressWithoutProvisioner: a cluster that names no ingress provisioner
// generates no Ingress, even for an exposed host.
func TestGenerateTree_NoIngressWithoutProvisioner(t *testing.T) {
	docs := generateFromClusterBody(t, `{"box": "", "ingress": {"issuer": "letsencrypt"}}`, spec.Deploy{
		Expose: &spec.DeployExpose{Host: "web.example.com", Port: "8080"},
	})
	if _, ok := docs["base/ingress.yaml"]; ok {
		t.Error("an Ingress was generated although the cluster names no ingress provisioner")
	}
}
