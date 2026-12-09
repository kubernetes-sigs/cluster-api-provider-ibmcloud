# Managed Kubernetes on IBM Cloud: IKS and ROKS clusters through Cluster API

## Metadata
* **Authors:** Zoltán Szepesi
* **Status:** Proposed
* **Creation Date:** 2026-11-25
* **Reference:** [Managed Cluster Issue](https://github.com/kubernetes-sigs/cluster-api-provider-ibmcloud/issues/1405)

## Summary

CAPIBM will implement three kinds that manage IBM Cloud Kubernetes Service (IKS) and Red Hat OpenShift on IBM Cloud (ROKS) clusters
on VPC, one implementation for both distributions.
CAPIBM will follow the managed-Kubernetes pattern of CAPA, CAPZ, CAPG and CAPOCI: an InfraCluster, a control plane, and MachinePool infrastructure.
The new managed cluster will be delivered as alpha, off by default behind a feature gate. Nothing changes in the current self-managed
VPC and PowerVS code.

## Motivation

IBM Cloud users can manage self-managed clusters through CAPIBM today, but not IBM's own managed offerings, which many IBM Cloud users run today.
We'd want to offer a declarative lifecycle as other cloud providers do today: GitOps, `clusterctl move`, fleet management, consistent upgrades and pool operations.
Today IBM offers CLI, Terraform, UI console. These are imperative tools that do not manage the lifecycle of a cluster automatically
and not Kubernetes-native. Cluster API users want the same contract they use for EKS, AKS, GKE or any other self-managed cluster.

## Goals

- Create, adopt, upgrade, scale and delete IKS and ROKS clusters on VPC through the Cluster API contract.
- Worker pools as Cluster API MachinePools: create, resize across zones, delete, worker updates and replacements that respect PodDisruptionBudgets.
- Target 90% of the users. Prepare the design to allow certain customizations for the rest of the 10% of use cases.
- CAPIBM manages the clusters without intervention "forever". No manual intervention should be needed for the lifecycle of a cluster except from minor upgrades.
Worker security updates automatically install, kubeconfig when close to expiration automatically refreshes, etc.

## Non-Goals

- Classic infrastructure
- VPC resource management. Current design expects, that VPC resources exist. Sharing VPC creation with `IBMVPCCluster` is a separate follow-up topic.
- Multi-tenacity (per-cluster credentials). The API reserves room for it as a follow-up.
- ClusterClass support
- Importing clusters not created by CAPIBM, this is a follow-up.
- Trusted Profiles as short-lived identities instead of API keys is a follow-up

## Proposal

### 1. Object model and feature gate

- `IBMCloudManagedCluster` (InfraCluster): holds region, resource group, the existing VPC and one subnet per zone.
- `IBMCloudManagedControlPlane` (control plane provider): holds distribution, version, endpoints, the IBM cluster, the kubeconfig.
- `IBMCloudManagedMachinePool` (MachinePool infrastructure): one IBM worker pool each.
- `ManagedKubernetes` Feature Gate: Alpha, off by default, enabled with an environment variable `EXP_MANAGED_KUBERNETES=true`.
With it off, the CRDs do get installed as with every other providers and CAPI itself, but controllers do not start and webhooks reject creates with a clear message.

### 2. API

The Cluster API's `spec.version` holds the `X.Y` version, and not `vX.Y.Z` as with self-managed providers, as on IBM Cloud, the patch
version is completely managed by IBM. The user can not select the patch version used and patch updates are completely automatic
from IBM. The user can only select a specific minor version from either `distribution: Kubernetes | OpenShift`, specific patch
version selection is declined from the API.

VPC, COS and any other Infrastructure dependency is a union type with one member today (a `type: Reference`) that references an existing resource by name, CRN or id.
This is because in the future, we want to have a `type: IBMCloudVPCNetwork` or similar CRD to automate the provisioning and tear-down of the required Infrastructure pieces for a cluster.
This implementation intended to be shared with the `IBMVPCCluster` later.

It is rather difficult to model IBM worker pools as `MachinePools`, because IBM by default requires you to create a default worker pool,
and you can only create one. If the user wants to define their `MachinePool` setup as GitOps resources and apply everything in one go,
we need to be able to support that. If the user wants to delete the default `MachinePool`, we need to support that as well. For that,
we'll introduce a `creation: WithCluster | AfterCluster` property on the `MachinePool` to know _when_ the `MachinePool` should be created.
For CAPIBM to fire the cluster create request, we need strictly **one** `creation: WithCluster` `MachinePool`. If multiple exists, we need to error. If none exists, we need to wait for one to be created. The property does nothing after the cluster is created, no distinction between the two types after that. The user is able to delete a `MachinePool`
with either type. There must always be at least 1 `MachinePool` for a cluster

One customization we must provide initially is `outboundTrafficProtection: Enabled | Disabled`. The default is `Enabled` on the IBM side,
and we need to be able to turn it off for the e2e tests to successfully run without needing to provide complex egress rules of what test clusters
are able to access.

Deletion is part of the initial design because we need to be able to run e2e tests without leaking resources. `deletion.persistentStorage` and `deletion.registryBucket`
will have `Retain | Delete` options to be able to clean up any resources IBM creates by default

### 3. Kubeconfig and credentials

Kubeconfig will be retrieved from IBM APIs as cluster-admin kubeconfigs. These client certificates expire and can be invalidated on CA rotation, so automatic
refresh before expiration/on CA rotation is required. The controller will require the IBM API key. IAM roles that are required for the controller
are documented, no IAM policies are changed by CAPI ever. CA rotation is possible on request and CAPIBM handles the entire process.

### 4. Versions and upgrades

IBM applies the control-plane patches itself. A control-plane minor upgrade is a change of `spec.version`, one minor upgrade at a time.
`MachinePools` will have a policy `Automatic | Manual` which decides how worker upgrades are handled. `Automatic` policy means that worker patches 
are automatically detected and applied.
Status reports, when IBM offers a new version.

### 5. Worker pools and disruptions

Every removal or replacement drains first with Cluster API's drain semantics (PodDisruptionBudgets honored, `nodeDrainTimeoutSeconds` optional, blocked drains reported). IBM Cloud does not drain nodes
for you when you remove a worker, so the drains need to be implemented in the provider. Replacements go through the pool's rollout strategy, modeled after `MachineDeployment`.
Operating system change sets the worker pool's OS at IBM and replaces each worker according to the update policy.
CAPIBM will not rely on the worker pool scale down's selection of workers to remove as there are concerns over the stability of that behavior. CAPIBM will choose the worker to remove itself, drain and delete the worker at IBM, only then resizes the worker pool at IBM.

### 6. Networking

The `ManagedCluster` will only accept an existing VPC, one subnet per zone. IBM's outbound traffic protection is part of the spec because we need to be able to disable it to run certain tests
that require external connectivity.
Need to provide ability to choose `Public`, `Private` and `VirtualPrivateEndpoint` for accessing the managed cluster. Cluster security groups and CNIs are set at cluster create only.

## User experience / YAML examples

An IKS cluster in one zone with one pool, a single-zone minimal flavor

```yaml
apiVersion: infrastructure.cluster.x-k8s.io/v1alpha1
kind: IBMCloudManagedCluster
spec:
  region: eu-de
  resourceGroup:
    id: <resource group ID>
  vpc:
    type: Reference
    reference:
      name: my-vpc
  zones:
  - name: eu-de-1
    subnet:
      name: my-subnet-eu-de-1
---
apiVersion: controlplane.cluster.x-k8s.io/v1alpha1
kind: IBMCloudManagedControlPlane
spec:
  distribution: Kubernetes
  version: "1.36"
  deletion:
    persistentStorage: Retain
---
apiVersion: infrastructure.cluster.x-k8s.io/v1alpha1
kind: IBMCloudManagedMachinePool
spec:
  poolName: default
  creation: WithCluster
  flavor: cx2.2x4
  zones:
  - name: eu-de-1
  workerUpdates:
    policy: Automatic
  rollout:
    strategy:
      type: RollingUpdate
      rollingUpdate:
        maxSurge: 1
        maxUnavailable: 0
```

## Upgrade strategy

New kinds only, we're not changing anything to existing APIs, so upgrading CAPIBM changes nothing until the gate is turned on.
With the feature gate turned on and while the feature is experimental, upgrades are provided best effort. The new kinds start at `v1alpha1` with no promises of backwards compatibility for future alpha versions. Backwards compatibility and upgrades are committed after graduation to `v1beta1` where conversion webhooks will be provided for any future version.

### Graduation criteria

One to two minor releases of the provider, during which the IKS and ROKS end-to-end presubmit and periodic jobs keep passing.
The author of the proposal at the time of writing this document works at the IKS/ROKS control plane team who will start using the experimental provider as soon as
it's considered nearly complete to validate real world use and everyone is welcome to provide feedback over on the Kubernetes Slack `#cluster-api-ibmcloud` channel, file issues on GitHub or start a GitHub discussion.

## Test plan

Same unit and envtest tests for the entire feature as PowerVS and VPC. All major features to be tested with e2e tests.
An IKS/ROKS test suite covering create, surge rollout, in-place rollout, scale down, adding pools, a control plane minor upgrade with workers following,
a `Manual` pool, pool deletion, `clusterctl move` tests and delete.
The tests will set the on delete policy of the managed clusters to clean up all resources provisioned by the test cluster. Storage, COS buckets, anything else.

---
### Alternatives Considered

- Reusing `IBMVPCCluster` as the InfraCluster or creating the VPC in the provider: we will later consider merging the management of the VPC and ManagedCluster infrastructure pieces. Out of scope for this proposal
- IKS/ROKS OAuth kubeconfigs: likely unnecessary authentication churn for little benefit. Other providers have similarly 1-2 year valid kubeconfigs.
- Letting IBM's resize pick the workers a scale-down or a surge removes: there is a risk of behavior change from the IBM side which means we can't reliably drain the nodes that are expected to be removed.
