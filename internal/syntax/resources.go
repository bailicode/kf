package syntax

import "strings"

// BuiltinResources provides an offline fallback catalog of common Kubernetes resources
// with accurate Namespaced flags when Discovery cache is unavailable.
func BuiltinResources() []ResourceInfo {
	return []ResourceInfo{
		{Group: "", Version: "v1", Name: "pods", SingularName: "pod", Kind: "Pod", ShortNames: []string{"po"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "services", SingularName: "service", Kind: "Service", ShortNames: []string{"svc"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "configmaps", SingularName: "configmap", Kind: "ConfigMap", ShortNames: []string{"cm"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "secrets", SingularName: "secret", Kind: "Secret", ShortNames: nil, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "namespaces", SingularName: "namespace", Kind: "Namespace", ShortNames: []string{"ns"}, Namespaced: false, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "nodes", SingularName: "node", Kind: "Node", ShortNames: []string{"no"}, Namespaced: false, Verbs: []string{"get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "events", SingularName: "event", Kind: "Event", ShortNames: []string{"ev"}, Namespaced: true, Verbs: []string{"get", "list", "watch"}},
		{Group: "", Version: "v1", Name: "endpoints", SingularName: "endpoint", Kind: "Endpoints", ShortNames: []string{"ep"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "serviceaccounts", SingularName: "serviceaccount", Kind: "ServiceAccount", ShortNames: []string{"sa"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "persistentvolumeclaims", SingularName: "persistentvolumeclaim", Kind: "PersistentVolumeClaim", ShortNames: []string{"pvc"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "persistentvolumes", SingularName: "persistentvolume", Kind: "PersistentVolume", ShortNames: []string{"pv"}, Namespaced: false, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "limitranges", SingularName: "limitrange", Kind: "LimitRange", ShortNames: []string{"limits"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "resourcequotas", SingularName: "resourcequota", Kind: "ResourceQuota", ShortNames: []string{"quota"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "", Version: "v1", Name: "replicationcontrollers", SingularName: "replicationcontroller", Kind: "ReplicationController", ShortNames: []string{"rc"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "apps", Version: "v1", Name: "deployments", SingularName: "deployment", Kind: "Deployment", ShortNames: []string{"deploy"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "apps", Version: "v1", Name: "statefulsets", SingularName: "statefulset", Kind: "StatefulSet", ShortNames: []string{"sts"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "apps", Version: "v1", Name: "daemonsets", SingularName: "daemonset", Kind: "DaemonSet", ShortNames: []string{"ds"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "apps", Version: "v1", Name: "replicasets", SingularName: "replicaset", Kind: "ReplicaSet", ShortNames: []string{"rs"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "batch", Version: "v1", Name: "jobs", SingularName: "job", Kind: "Job", Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "batch", Version: "v1", Name: "cronjobs", SingularName: "cronjob", Kind: "CronJob", ShortNames: []string{"cj"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "autoscaling", Version: "v2", Name: "horizontalpodautoscalers", SingularName: "horizontalpodautoscaler", Kind: "HorizontalPodAutoscaler", ShortNames: []string{"hpa"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "networking.k8s.io", Version: "v1", Name: "ingresses", SingularName: "ingress", Kind: "Ingress", ShortNames: []string{"ing"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "networking.k8s.io", Version: "v1", Name: "ingressclasses", SingularName: "ingressclass", Kind: "IngressClass", Namespaced: false, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "networking.k8s.io", Version: "v1", Name: "networkpolicies", SingularName: "networkpolicy", Kind: "NetworkPolicy", ShortNames: []string{"netpol"}, Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "storage.k8s.io", Version: "v1", Name: "storageclasses", SingularName: "storageclass", Kind: "StorageClass", ShortNames: []string{"sc"}, Namespaced: false, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "rbac.authorization.k8s.io", Version: "v1", Name: "roles", SingularName: "role", Kind: "Role", Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "rbac.authorization.k8s.io", Version: "v1", Name: "rolebindings", SingularName: "rolebinding", Kind: "RoleBinding", Namespaced: true, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "rbac.authorization.k8s.io", Version: "v1", Name: "clusterroles", SingularName: "clusterrole", Kind: "ClusterRole", Namespaced: false, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
		{Group: "rbac.authorization.k8s.io", Version: "v1", Name: "clusterrolebindings", SingularName: "clusterrolebinding", Kind: "ClusterRoleBinding", Namespaced: false, Verbs: []string{"create", "delete", "get", "list", "patch", "update", "watch"}},
	}
}

// LegacyAlias normalizes a few ergonomic short aliases (e.g. "d", "ps", "no") before lookup.
func LegacyAlias(token string) string {
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "d":
		return "deployments"
	case "ps":
		return "pods"
	case "np":
		return "networkpolicies"
	case "sec":
		return "secrets"
	case "ro":
		return "roles"
	default:
		return token
	}
}

// LookupBuiltin returns a ResourceInfo from the built-in catalog when matched.
func LookupBuiltin(token string) (ResourceInfo, bool) {
	norm := strings.ToLower(strings.TrimSpace(LegacyAlias(token)))
	if norm == "" {
		return ResourceInfo{}, false
	}
	for _, r := range BuiltinResources() {
		if strings.ToLower(r.Name) == norm ||
			strings.ToLower(r.QualifiedName()) == norm ||
			strings.ToLower(r.SingularName) == norm ||
			strings.ToLower(r.Kind) == norm {
			return r, true
		}
		for _, sn := range r.ShortNames {
			if strings.ToLower(sn) == norm {
				return r, true
			}
		}
	}
	return ResourceInfo{}, false
}
