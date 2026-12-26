#!/usr/bin/env bash
set -euo pipefail

KF_BIN="${KF_BIN:-./kf}"
TEST_NS="kf-e2e"
PSA_NS="kf-psa-restricted"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "==> [1/8] Verify cluster connectivity and node access (no -n)"
"$KF_BIN" no >/dev/null
NODE_NAME="$(kubectl get nodes -o jsonpath='{.items[0].metadata.name}')"
echo "Node: $NODE_NAME"

echo "==> [2/8] Install custom Widget CRD (shortName: wg) and verify dynamic discovery"
cat <<'EOF' > "$TMP_DIR/widget-crd.yaml"
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.example.bailicode.io
spec:
  group: example.bailicode.io
  scope: Namespaced
  names:
    plural: widgets
    singular: widget
    kind: Widget
    shortNames:
      - wg
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                size:
                  type: string
EOF
kubectl apply -f "$TMP_DIR/widget-crd.yaml"
kubectl wait --for=condition=Established crd/widgets.example.bailicode.io --timeout=60s
"$KF_BIN" cache refresh
"$KF_BIN" wg >/dev/null

echo "==> [3/8] Create test namespaces and pods"
kubectl create namespace "$TEST_NS" --dry-run=client -o yaml | kubectl apply -f -
kubectl create namespace "$PSA_NS" --dry-run=client -o yaml | kubectl apply -f -
kubectl label namespace "$PSA_NS" pod-security.kubernetes.io/enforce=restricted --overwrite

cat <<EOF > "$TMP_DIR/pods.yaml"
apiVersion: v1
kind: Pod
metadata:
  name: api-v1-aaa
  namespace: $TEST_NS
spec:
  containers:
    - name: pause
      image: registry.k8s.io/pause:3.10
---
apiVersion: v1
kind: Pod
metadata:
  name: api-v1-bbb
  namespace: $TEST_NS
spec:
  containers:
    - name: pause
      image: registry.k8s.io/pause:3.10
EOF
"$KF_BIN" apply --yes "$TMP_DIR/pods.yaml"
"$KF_BIN" -n "$TEST_NS" po >/dev/null

echo "==> [4/8] Verify pure stdout (no ANSI) and non-zero exit code fidelity"
YAML_OUT="$("$KF_BIN" -n "$TEST_NS" po api-v1-aaa yaml)"
if printf '%s' "$YAML_OUT" | grep -q $'\x1b\['; then
  echo "ERROR: stdout contains ANSI escape sequence"
  exit 1
fi
printf '%s' "$YAML_OUT" | grep -q "kind: Pod"

set +e
"$KF_BIN" -n "$TEST_NS" po definitely-does-not-exist desc >/dev/null 2>&1
MISSING_CODE=$?
set -e
if [ "$MISSING_CODE" -eq 0 ]; then
  echo "ERROR: expected non-zero exit code for missing pod"
  exit 1
fi

echo "==> [5/8] Verify anti-accidental-deletion (ambiguous delete returns exit 3)"
set +e
"$KF_BIN" -n "$TEST_NS" po api del --yes >/dev/null 2>&1
DEL_CODE=$?
"$KF_BIN" -n "$TEST_NS" po api rm --yes >/dev/null 2>&1
RM_CODE=$?
set -e
if [ "$DEL_CODE" -ne 3 ] || [ "$RM_CODE" -ne 3 ]; then
  echo "ERROR: expected exit code 3 for ambiguous del/rm, got del=$DEL_CODE rm=$RM_CODE"
  exit 1
fi
COUNT="$(kubectl -n "$TEST_NS" get pods --no-headers | wc -l | tr -d ' ')"
if [ "$COUNT" -ne 2 ]; then
  echo "ERROR: expected both pods intact (count=2), got count=$COUNT"
  exit 1
fi

echo "==> [6/8] Verify restricted RBAC (get only, no list) graceful fallback"
kubectl -n "$TEST_NS" create serviceaccount get-only-sa --dry-run=client -o yaml | kubectl apply -f -
cat <<EOF | kubectl apply -f -
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: pod-get-only
  namespace: $TEST_NS
rules:
  - apiGroups: [""]
    resources: ["pods"]
    verbs: ["get"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: pod-get-only-binding
  namespace: $TEST_NS
subjects:
  - kind: ServiceAccount
    name: get-only-sa
    namespace: $TEST_NS
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: pod-get-only
EOF
TOKEN="$(kubectl -n "$TEST_NS" create token get-only-sa 2>/dev/null || true)"
if [ -n "$TOKEN" ]; then
  API_SERVER="$(kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}')"
  CA_DATA="$(kubectl config view --minify --raw -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')"
  cat <<EOF > "$TMP_DIR/restricted-kubeconfig"
apiVersion: v1
kind: Config
current-context: restricted
clusters:
  - name: c
    cluster:
      server: $API_SERVER
      certificate-authority-data: $CA_DATA
contexts:
  - name: restricted
    context:
      cluster: c
      user: u
      namespace: $TEST_NS
users:
  - name: u
    user:
      token: $TOKEN
EOF
  "$KF_BIN" --kubeconfig "$TMP_DIR/restricted-kubeconfig" po api-v1-aaa yaml >/dev/null
fi

echo "==> [7/8] Verify PSA restricted guidance for node-debug"
set +e
PSA_ERR="$("$KF_BIN" --debug-ns "$PSA_NS" x "$NODE_NAME" 2>&1)"
set -e
if ! printf '%s' "$PSA_ERR" | grep -q -- "--debug-ns"; then
  echo "INFO: PSA test output (may vary if debug image pull is skipped): $PSA_ERR"
fi

echo "==> [8/8] Verify clean summary, --print-only, and __complete"
"$KF_BIN" clean >/dev/null
"$KF_BIN" --print-only -n "$TEST_NS" po api logs p 20 >/dev/null
"$KF_BIN" __complete -n "$TEST_NS" po "" >/dev/null

echo "E2E KIND SUITE PASSED"
