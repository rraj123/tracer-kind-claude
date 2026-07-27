#!/bin/bash
set -e

# Configuration
CLUSTER_NAME="${CLUSTER_NAME:-mcp-demo}"
REGISTRY_NAME="${REGISTRY_NAME:-kind-registry}"
REGISTRY_PORT="${REGISTRY_PORT:-5001}"

# Create kind cluster directory if it doesn't exist
echo "Setting up kind cluster '$CLUSTER_NAME' with local registry..."

echo "Checking if registry is running..."
# Create registry container if it doesn't exist
if [ "$(docker inspect -f '{{.State.Running}}' "$REGISTRY_NAME" 2>/dev/null || true)" != 'true' ]; then
  echo "Creating local registry '$REGISTRY_NAME' on port $REGISTRY_PORT..."
  docker run -d --restart=always -p "127.0.0.1:${REGISTRY_PORT}:5000" --network bridge --name "$REGISTRY_NAME" registry:2
else
  echo "Registry '$REGISTRY_NAME' already running."
fi

# Create kind cluster with containerd config for local registry
echo "Creating kind cluster '$CLUSTER_NAME'..."
cat <<EOF | kind create cluster --name "$CLUSTER_NAME" --config=-
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
containerdConfigPatches:
- |-
  [plugins."io.containerd.grpc.v1.cri".registry.mirrors."localhost:${REGISTRY_PORT}"]
    endpoint = ["http://${REGISTRY_NAME}:5000"]
nodes:
- role: control-plane
  kubeadmConfigPatches:
  - |
    kind: InitConfiguration
    nodeRegistration:
      kubeletExtraArgs:
        node-labels: "ingress-ready=true"
  - |
    kind: ClusterConfiguration
    apiServer:
      extraArgs:
        enable-admission-plugins: NodeRestriction,MutatingAdmissionWebhook,ValidatingAdmissionWebhook
  extraPortMappings:
  - containerPort: 80
    hostPort: 80
    protocol: TCP
  - containerPort: 443
    hostPort: 443
    protocol: TCP
- role: worker
- role: worker
EOF

# Connect the registry to the kind network if not already connected
if [ "$(docker inspect -f='{{json .NetworkSettings.Networks.kind}}' "$REGISTRY_NAME")" = 'null' ]; then
  echo "Connecting registry to kind network..."
  docker network connect "kind" "$REGISTRY_NAME"
fi

# Document the local registry
echo "Configuring cluster to use local registry..."
cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: ConfigMap
metadata:
  name: local-registry-hosting
  namespace: kube-public
data:
  localRegistryHosting.v1: |
    host: "localhost:${REGISTRY_PORT}"
    help: "https://kind.sigs.k8s.io/docs/user/local-registry/"
EOF

echo ""
echo "=========================================="
echo "Cluster '$CLUSTER_NAME' is ready!"
echo "=========================================="
echo ""
echo "Registry: localhost:${REGISTRY_PORT}"
echo ""
echo "To push images to the local registry:"
echo "  docker tag my-image localhost:${REGISTRY_PORT}/my-image"
echo "  docker push localhost:${REGISTRY_PORT}/my-image"
echo ""
echo "To use in Kubernetes:"
echo "  image: localhost:${REGISTRY_PORT}/my-image"
echo ""
echo "To delete the cluster:"
echo "  kind delete cluster --name $CLUSTER_NAME"