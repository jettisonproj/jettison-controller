/*
Copyright 2024.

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

package controller

import (
	"context"
	"fmt"
	"slices"

	cdv1 "github.com/argoproj/argo-cd/v3/pkg/apis/application/v1alpha1"
	eventsv1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	"github.com/bradleyfalzon/ghinstallation/v2"
	"github.com/google/go-github/v74/github"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	v1alpha1 "github.com/jettisonproj/jettison-controller/api/v1alpha1"
	"github.com/jettisonproj/jettison-controller/internal/controller/appbuilder"
	"github.com/jettisonproj/jettison-controller/internal/controller/eventbusbuilder"
	"github.com/jettisonproj/jettison-controller/internal/controller/eventsourcebuilder"
	"github.com/jettisonproj/jettison-controller/internal/controller/ghsettings"
	"github.com/jettisonproj/jettison-controller/internal/controller/giteasettings"
	"github.com/jettisonproj/jettison-controller/internal/controller/pvcbuilder"
	"github.com/jettisonproj/jettison-controller/internal/controller/rbacbuilder"
	"github.com/jettisonproj/jettison-controller/internal/controller/secretbuilder"
	"github.com/jettisonproj/jettison-controller/internal/controller/sensorbuilder"
	"github.com/jettisonproj/jettison-controller/internal/gitutil"
	"github.com/jettisonproj/jettison-controller/internal/workflowtemplates"
)

const (
	conditionType = "Ready"
)

// FlowReconciler reconciles a Flow object
type FlowReconciler struct {
	client.Client
	Scheme            *runtime.Scheme
	GitHubTransport   *ghinstallation.AppsTransport
	GitHubClient      *github.Client
	GiteaClient       *giteasettings.Client
	WorkflowTemplates workflowtemplates.JettisonWorkflowTemplates

	// APIReader reads directly from the API server. It is used for secrets,
	// so the controller does not need to cache all secrets in the cluster
	APIReader client.Reader

	// Secrets loaded from the source namespace at startup.
	// These are copied into each Flow namespace
	FlowSecrets []*corev1.Secret

	// Multiple Flows can share a namespace
	// Keep track of synced namespaces to avoid unnecessary updates
	SyncedNamespaces map[string]bool

	// Multiple Flows can share an AppProject
	// Keep track of synced AppProject names to avoid unnecessary updates
	SyncedProjects map[string]bool

	// Multiple Flows can share repos which are propagated to shared resources
	// e.g. EventSource and GitHub Settings
	// Keep track of synced repoOrg/repoName to avoid unnecessary updates
	SyncedGithubRepos map[string]map[string]bool

	// Multiple Flows can share repos which are propagated to shared resources
	// e.g. EventSource and Gitea Settings
	// Keep track of synced repoOrg/repoName to avoid unnecessary updates
	SyncedGiteaRepos map[string]map[string]bool
}

// +kubebuilder:rbac:groups=workflows.jettisonproj.io,resources=flows,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=workflows.jettisonproj.io,resources=flows/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=workflows.jettisonproj.io,resources=flows/finalizers,verbs=update

// Jettison manages argo resources to manage deployments
// Workflows are needed here to grant the Sensor ServiceAccount below access
// +kubebuilder:rbac:groups=argoproj.io,resources=applications;appprojects;clusterworkflowtemplates;eventbus;eventsources;sensors;workflows,verbs=get;list;watch;create;update;patch;delete

// Jettison manages PVCs for BuildKit image builds
// +kubebuilder:rbac:groups="",resources=persistentvolumeclaims,verbs=get;list;watch;create;update;patch

// Jettison manages ServiceAccounts for Sensors, which create the workflows
// +kubebuilder:rbac:groups="",resources=serviceaccounts,verbs=get;list;watch;create;update;patch
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=roles;rolebindings,verbs=get;list;watch;create;update;patch;delete

// Jettison manages the Workflow RBAC for the pods that run the Flow workflows.
// Jettison must hold the permissions it grants to the Workflow ServiceAccount below
// +kubebuilder:rbac:groups="",resources=services;serviceaccounts,verbs=get;list;watch
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch
// +kubebuilder:rbac:groups=gateway.networking.k8s.io,resources=httproutes,verbs=get;list;watch
// +kubebuilder:rbac:groups=argoproj.io,resources=analysistemplates;rollouts,verbs=get;list;watch
// +kubebuilder:rbac:groups=argoproj.io,resources=workflowtaskresults,verbs=create;patch
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=clusterroles,verbs=get;list;watch;create
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=clusterroles,resourceNames=deploy-step-executor,verbs=update;patch;delete
// The ClusterRoleBinding names are per namespace, so they cannot be restricted by resourceNames
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=clusterrolebindings,verbs=get;list;watch;create;update;patch;delete

// Jettison copies the Flow secrets from the source namespace into each Flow namespace.
// Create cannot be restricted by resourceNames
// +kubebuilder:rbac:groups="",resources=secrets,verbs=create
// +kubebuilder:rbac:groups="",resources=secrets,resourceNames=github-key;gitea-key;regcred;s3-access,verbs=get;update;patch;delete

// Jettison reads deployed resources to provide updated info to users
// +kubebuilder:rbac:groups="",resources=namespaces;pods;pods/log,verbs=get;list;watch
// +kubebuilder:rbac:groups=argoproj.io,resources=rollouts,verbs=get;list;watch

// Jettison supports retrying an argo rollout
// +kubebuilder:rbac:groups=argoproj.io,resources=rollouts/status,verbs=patch

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the Flow object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.19.1/pkg/reconcile
func (r *FlowReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	// TODO(user): your logic here
	reconcilerlog := log.FromContext(ctx)
	flow := &v1alpha1.Flow{}
	if err := r.Get(ctx, req.NamespacedName, flow); err != nil {
		if apierrors.IsNotFound(err) {
			// If the custom resource is not found then it usually means that it was deleted or not created
			// In this way, we will stop the reconciliation
			reconcilerlog.Info("Flow resource not found. Ignoring deleted object")
			return ctrl.Result{}, nil
		}
		// Error reading the object - requeue the request.
		reconcilerlog.Error(err, "unable to fetch Flow")
		return ctrl.Result{}, err
	}

	// Preprocess the Flow to parse the triggers and steps
	flowTriggers, flowSteps, err := flow.PreProcessFlow()
	if err != nil {
		reconcilerlog.Error(err, "error preprocessing Flow", "flow", flow)
		condition := metav1.Condition{
			Type:    conditionType,
			Status:  metav1.ConditionFalse,
			Reason:  "PreProcessFailed",
			Message: fmt.Sprintf("Failed to preprocess Flow: %s", err),
		}
		if err := r.setCondition(ctx, req, flow, condition); err != nil {
			reconcilerlog.Error(err, "failed to update Flow status after preprocess")
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	detectedDrift := false

	if !r.SyncedNamespaces[flow.Namespace] {

		// Reconcile the EventBus in the Flow namespace
		eventBus := eventbusbuilder.BuildEventBus(flow.Namespace)
		existingEventBus := &eventsv1.EventBus{}
		existingNamespaceName := client.ObjectKey{
			Namespace: eventBus.ObjectMeta.Namespace,
			Name:      eventBus.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingEventBus)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing EventBus", "namespace", flow.Namespace)
			return ctrl.Result{}, err
		}

		existingEventBusNotFound := err != nil

		// Note: The ownerRef for the EventBus is not set, since
		// it is shared by all Flows in the namespace

		if existingEventBusNotFound {
			if err := r.Create(ctx, eventBus); err != nil {
				reconcilerlog.Error(err, "failed to create EventBus", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(eventBus.Spec, existingEventBus.Spec) {
			//
			// For discussion on the comparison here, see:
			// https://github.com/kubernetes-sigs/kubebuilder/issues/592
			//
			// some field set by the operator has changed
			existingEventBus.Spec = eventBus.Spec
			if err := r.Update(ctx, existingEventBus); err != nil {
				reconcilerlog.Error(err, "failed to update EventBus", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no EventBus drift detected", "namespace", flow.Namespace)
		}

		// Reconcile the BuildKit cache PVC in the Flow namespace
		buildKitCachePVC := pvcbuilder.BuildBuildKitCachePVC(flow.Namespace)
		existingBuildKitCachePVC := &corev1.PersistentVolumeClaim{}
		existingNamespaceName = client.ObjectKey{
			Namespace: buildKitCachePVC.ObjectMeta.Namespace,
			Name:      buildKitCachePVC.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingBuildKitCachePVC)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing BuildKit cache PVC", "namespace", flow.Namespace)
			return ctrl.Result{}, err
		}

		existingBuildKitCachePVCNotFound := err != nil

		// Note: The ownerRef for the PVC is not set, since
		// it is shared by all Flows in the namespace

		if existingBuildKitCachePVCNotFound {
			if err := r.Create(ctx, buildKitCachePVC); err != nil {
				reconcilerlog.Error(err, "failed to create BuildKit cache PVC", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(
			buildKitCachePVC.Spec.Resources.Requests,
			existingBuildKitCachePVC.Spec.Resources.Requests,
		) {
			// Most of the PVC spec is immutable after creation. Only the
			// resource requests can be updated (e.g. to expand storage)
			existingBuildKitCachePVC.Spec.Resources.Requests = buildKitCachePVC.Spec.Resources.Requests
			if err := r.Update(ctx, existingBuildKitCachePVC); err != nil {
				reconcilerlog.Error(err, "failed to update BuildKit cache PVC", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no BuildKit cache PVC drift detected", "namespace", flow.Namespace)
		}

		// Reconcile the Sensor ServiceAccount in the Flow namespace
		sensorServiceAccount := rbacbuilder.BuildSensorServiceAccount(flow.Namespace)
		existingSensorServiceAccount := &corev1.ServiceAccount{}
		existingNamespaceName = client.ObjectKey{
			Namespace: sensorServiceAccount.ObjectMeta.Namespace,
			Name:      sensorServiceAccount.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingSensorServiceAccount)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing Sensor ServiceAccount", "namespace", flow.Namespace)
			return ctrl.Result{}, err
		}

		existingSensorServiceAccountNotFound := err != nil

		// Note: The ownerRef for the Sensor RBAC is not set, since
		// it is shared by all Flows in the namespace

		if existingSensorServiceAccountNotFound {
			if err := r.Create(ctx, sensorServiceAccount); err != nil {
				reconcilerlog.Error(err, "failed to create Sensor ServiceAccount", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			// The ServiceAccount has no fields set by the operator besides the name
			reconcilerlog.Info("no Sensor ServiceAccount drift detected", "namespace", flow.Namespace)
		}

		// Reconcile the Sensor Role in the Flow namespace
		sensorRole := rbacbuilder.BuildSensorRole(flow.Namespace)
		existingSensorRole := &rbacv1.Role{}
		existingNamespaceName = client.ObjectKey{
			Namespace: sensorRole.ObjectMeta.Namespace,
			Name:      sensorRole.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingSensorRole)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing Sensor Role", "namespace", flow.Namespace)
			return ctrl.Result{}, err
		}

		existingSensorRoleNotFound := err != nil

		if existingSensorRoleNotFound {
			if err := r.Create(ctx, sensorRole); err != nil {
				reconcilerlog.Error(err, "failed to create Sensor Role", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(sensorRole.Rules, existingSensorRole.Rules) {
			existingSensorRole.Rules = sensorRole.Rules
			if err := r.Update(ctx, existingSensorRole); err != nil {
				reconcilerlog.Error(err, "failed to update Sensor Role", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no Sensor Role drift detected", "namespace", flow.Namespace)
		}

		// Reconcile the Sensor RoleBinding in the Flow namespace
		sensorRoleBinding := rbacbuilder.BuildSensorRoleBinding(flow.Namespace)
		existingSensorRoleBinding := &rbacv1.RoleBinding{}
		existingNamespaceName = client.ObjectKey{
			Namespace: sensorRoleBinding.ObjectMeta.Namespace,
			Name:      sensorRoleBinding.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingSensorRoleBinding)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing Sensor RoleBinding", "namespace", flow.Namespace)
			return ctrl.Result{}, err
		}

		existingSensorRoleBindingNotFound := err != nil

		if existingSensorRoleBindingNotFound {
			if err := r.Create(ctx, sensorRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to create Sensor RoleBinding", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if existingSensorRoleBinding.RoleRef != sensorRoleBinding.RoleRef {
			// The RoleRef is immutable, so the RoleBinding must be recreated.
			if err := r.Delete(ctx, existingSensorRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to delete Sensor RoleBinding with outdated RoleRef", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			if err := r.Create(ctx, sensorRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to recreate Sensor RoleBinding", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(sensorRoleBinding.Subjects, existingSensorRoleBinding.Subjects) {
			existingSensorRoleBinding.Subjects = sensorRoleBinding.Subjects
			if err := r.Update(ctx, existingSensorRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to update Sensor RoleBinding", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no Sensor RoleBinding drift detected", "namespace", flow.Namespace)
		}

		// Reconcile the Workflow ServiceAccount in the Flow namespace
		workflowServiceAccount := rbacbuilder.BuildWorkflowServiceAccount(flow.Namespace)
		existingWorkflowServiceAccount := &corev1.ServiceAccount{}
		existingNamespaceName = client.ObjectKey{
			Namespace: workflowServiceAccount.ObjectMeta.Namespace,
			Name:      workflowServiceAccount.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingWorkflowServiceAccount)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing Workflow ServiceAccount", "namespace", flow.Namespace)
			return ctrl.Result{}, err
		}

		existingWorkflowServiceAccountNotFound := err != nil

		// Note: The ownerRef for the Workflow RBAC is not set, since
		// it is shared by all Flows in the namespace

		if existingWorkflowServiceAccountNotFound {
			if err := r.Create(ctx, workflowServiceAccount); err != nil {
				reconcilerlog.Error(err, "failed to create Workflow ServiceAccount", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			// The ServiceAccount has no fields set by the operator besides the name
			reconcilerlog.Info("no Workflow ServiceAccount drift detected", "namespace", flow.Namespace)
		}

		// Reconcile the Workflow Role in the Flow namespace
		workflowRole := rbacbuilder.BuildWorkflowRole(flow.Namespace)
		existingWorkflowRole := &rbacv1.Role{}
		existingNamespaceName = client.ObjectKey{
			Namespace: workflowRole.ObjectMeta.Namespace,
			Name:      workflowRole.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingWorkflowRole)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing Workflow Role", "namespace", flow.Namespace)
			return ctrl.Result{}, err
		}

		existingWorkflowRoleNotFound := err != nil

		if existingWorkflowRoleNotFound {
			if err := r.Create(ctx, workflowRole); err != nil {
				reconcilerlog.Error(err, "failed to create Workflow Role", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(workflowRole.Rules, existingWorkflowRole.Rules) {
			existingWorkflowRole.Rules = workflowRole.Rules
			if err := r.Update(ctx, existingWorkflowRole); err != nil {
				reconcilerlog.Error(err, "failed to update Workflow Role", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no Workflow Role drift detected", "namespace", flow.Namespace)
		}

		// Reconcile the Workflow RoleBinding in the Flow namespace
		workflowRoleBinding := rbacbuilder.BuildWorkflowRoleBinding(flow.Namespace)
		existingWorkflowRoleBinding := &rbacv1.RoleBinding{}
		existingNamespaceName = client.ObjectKey{
			Namespace: workflowRoleBinding.ObjectMeta.Namespace,
			Name:      workflowRoleBinding.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingWorkflowRoleBinding)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing Workflow RoleBinding", "namespace", flow.Namespace)
			return ctrl.Result{}, err
		}

		existingWorkflowRoleBindingNotFound := err != nil

		if existingWorkflowRoleBindingNotFound {
			if err := r.Create(ctx, workflowRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to create Workflow RoleBinding", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if existingWorkflowRoleBinding.RoleRef != workflowRoleBinding.RoleRef {
			// The RoleRef is immutable, so the RoleBinding must be recreated.
			if err := r.Delete(ctx, existingWorkflowRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to delete Workflow RoleBinding with outdated RoleRef", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			if err := r.Create(ctx, workflowRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to recreate Workflow RoleBinding", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(workflowRoleBinding.Subjects, existingWorkflowRoleBinding.Subjects) {
			existingWorkflowRoleBinding.Subjects = workflowRoleBinding.Subjects
			if err := r.Update(ctx, existingWorkflowRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to update Workflow RoleBinding", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no Workflow RoleBinding drift detected", "namespace", flow.Namespace)
		}

		// Reconcile the Workflow ClusterRole, which is shared by all Flow namespaces
		workflowClusterRole := rbacbuilder.BuildWorkflowClusterRole()
		existingWorkflowClusterRole := &rbacv1.ClusterRole{}
		existingNamespaceName = client.ObjectKey{
			Name: workflowClusterRole.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingWorkflowClusterRole)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing Workflow ClusterRole")
			return ctrl.Result{}, err
		}

		existingWorkflowClusterRoleNotFound := err != nil

		if existingWorkflowClusterRoleNotFound {
			if err := r.Create(ctx, workflowClusterRole); err != nil {
				reconcilerlog.Error(err, "failed to create Workflow ClusterRole")
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(workflowClusterRole.Rules, existingWorkflowClusterRole.Rules) {
			existingWorkflowClusterRole.Rules = workflowClusterRole.Rules
			if err := r.Update(ctx, existingWorkflowClusterRole); err != nil {
				reconcilerlog.Error(err, "failed to update Workflow ClusterRole")
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no Workflow ClusterRole drift detected")
		}

		// Reconcile the Workflow ClusterRoleBinding for the Flow namespace
		workflowClusterRoleBinding := rbacbuilder.BuildWorkflowClusterRoleBinding(flow.Namespace)
		existingWorkflowClusterRoleBinding := &rbacv1.ClusterRoleBinding{}
		existingNamespaceName = client.ObjectKey{
			Name: workflowClusterRoleBinding.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingWorkflowClusterRoleBinding)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing Workflow ClusterRoleBinding", "namespace", flow.Namespace)
			return ctrl.Result{}, err
		}

		existingWorkflowClusterRoleBindingNotFound := err != nil

		if existingWorkflowClusterRoleBindingNotFound {
			if err := r.Create(ctx, workflowClusterRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to create Workflow ClusterRoleBinding", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if existingWorkflowClusterRoleBinding.RoleRef != workflowClusterRoleBinding.RoleRef {
			// The RoleRef is immutable, so the ClusterRoleBinding must be recreated.
			if err := r.Delete(ctx, existingWorkflowClusterRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to delete Workflow ClusterRoleBinding with outdated RoleRef", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			if err := r.Create(ctx, workflowClusterRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to recreate Workflow ClusterRoleBinding", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(workflowClusterRoleBinding.Subjects, existingWorkflowClusterRoleBinding.Subjects) {
			existingWorkflowClusterRoleBinding.Subjects = workflowClusterRoleBinding.Subjects
			if err := r.Update(ctx, existingWorkflowClusterRoleBinding); err != nil {
				reconcilerlog.Error(err, "failed to update Workflow ClusterRoleBinding", "namespace", flow.Namespace)
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no Workflow ClusterRoleBinding drift detected", "namespace", flow.Namespace)
		}

		// Reconcile the Flow secrets in the Flow namespace.
		// The secrets are not reconciled in the source namespace itself
		if flow.Namespace != secretbuilder.SourceNamespace {
			for _, sourceSecret := range r.FlowSecrets {
				secret := secretbuilder.BuildFlowSecret(sourceSecret, flow.Namespace)
				existingSecret := &corev1.Secret{}
				existingNamespaceName = client.ObjectKey{
					Namespace: secret.ObjectMeta.Namespace,
					Name:      secret.ObjectMeta.Name,
				}

				// Read directly from the API server to avoid caching all secrets
				err = r.APIReader.Get(ctx, existingNamespaceName, existingSecret)
				if err != nil && !apierrors.IsNotFound(err) {
					reconcilerlog.Error(err, "failed to check for existing Secret", "namespace", flow.Namespace, "secret", secret.ObjectMeta.Name)
					return ctrl.Result{}, err
				}

				existingSecretNotFound := err != nil

				// Note: The ownerRef for the Secret is not set, since
				// it is shared by all Flows in the namespace

				if existingSecretNotFound {
					if err := r.Create(ctx, secret); err != nil {
						reconcilerlog.Error(err, "failed to create Secret", "namespace", flow.Namespace, "secret", secret.ObjectMeta.Name)
						return ctrl.Result{}, err
					}
					detectedDrift = true
				} else if existingSecret.Type != secret.Type {
					// The Type is immutable, so the Secret must be recreated.
					if err := r.Delete(ctx, existingSecret); err != nil {
						reconcilerlog.Error(err, "failed to delete Secret with outdated Type", "namespace", flow.Namespace, "secret", secret.ObjectMeta.Name)
						return ctrl.Result{}, err
					}
					if err := r.Create(ctx, secret); err != nil {
						reconcilerlog.Error(err, "failed to recreate Secret", "namespace", flow.Namespace, "secret", secret.ObjectMeta.Name)
						return ctrl.Result{}, err
					}
					detectedDrift = true
				} else if !equality.Semantic.DeepEqual(secret.Data, existingSecret.Data) {
					// The Data must match exactly, so DeepEqual is used instead of DeepDerivative
					existingSecret.Data = secret.Data
					if err := r.Update(ctx, existingSecret); err != nil {
						reconcilerlog.Error(err, "failed to update Secret", "namespace", flow.Namespace, "secret", secret.ObjectMeta.Name)
						return ctrl.Result{}, err
					}
					detectedDrift = true
				} else {
					reconcilerlog.Info("no Secret drift detected", "namespace", flow.Namespace, "secret", secret.ObjectMeta.Name)
				}
			}
		}

		r.SyncedNamespaces[flow.Namespace] = true
	}

	// Reconcile the argocd AppProject and Application(s)
	projects, applications, err := appbuilder.BuildArgoApps(flowSteps)
	if err != nil {
		reconcilerlog.Error(err, "error building Flow applications", "flow", flow)
		condition := metav1.Condition{
			Type:    conditionType,
			Status:  metav1.ConditionFalse,
			Reason:  "AppBuildFailed",
			Message: fmt.Sprintf("Failed to build Flow applications: %s", err),
		}
		if err := r.setCondition(ctx, req, flow, condition); err != nil {
			reconcilerlog.Error(err, "failed to update Flow status after application build")
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	for _, project := range projects {

		projectName := project.ObjectMeta.Name
		if r.SyncedProjects[projectName] {
			continue
		}

		existingProject := &cdv1.AppProject{}
		existingNamespaceName := client.ObjectKey{
			Namespace: project.ObjectMeta.Namespace,
			Name:      projectName,
		}

		err = r.Get(ctx, existingNamespaceName, existingProject)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing app project")
			// Let's return the error for the reconciliation be re-trigged again
			return ctrl.Result{}, err
		}

		existingProjectNotFound := err != nil

		// Note: The ownerRef for the AppProject cannot be set, since
		// these are in a separate namespace

		if existingProjectNotFound {
			if err := r.Create(ctx, project); err != nil {
				reconcilerlog.Error(err, "failed to create AppProject for Flow")
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(project.Spec, existingProject.Spec) {
			//
			// For discussion on the comparison here, see:
			// https://github.com/kubernetes-sigs/kubebuilder/issues/592
			//
			// some field set by the operator has changed
			existingProject.Spec = project.Spec
			if err := r.Update(ctx, existingProject); err != nil {
				reconcilerlog.Error(err, "failed to update AppProject for Flow")
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no AppProject drift detected for Flow")
		}

		r.SyncedProjects[projectName] = true
	}

	for _, application := range applications {
		existingApplication := &cdv1.Application{}
		existingNamespaceName := client.ObjectKey{
			Namespace: application.ObjectMeta.Namespace,
			Name:      application.ObjectMeta.Name,
		}

		err = r.Get(ctx, existingNamespaceName, existingApplication)
		if err != nil && !apierrors.IsNotFound(err) {
			reconcilerlog.Error(err, "failed to check for existing Application")
			// Let's return the error for the reconciliation be re-trigged again
			return ctrl.Result{}, err
		}

		existingApplicationNotFound := err != nil

		// Set the ownerRef for the Application
		// More info: https://kubernetes.io/docs/concepts/overview/working-with-objects/owners-dependents/
		if err := ctrl.SetControllerReference(flow, application, r.Scheme); err != nil {
			reconcilerlog.Error(err, "unable to set Application owner reference")
			return ctrl.Result{}, err
		}

		if existingApplicationNotFound {
			if err := r.Create(ctx, application); err != nil {
				reconcilerlog.Error(err, "failed to create Application for Flow")
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else if !equality.Semantic.DeepDerivative(application.Spec, existingApplication.Spec) {
			//
			// For discussion on the comparison here, see:
			// https://github.com/kubernetes-sigs/kubebuilder/issues/592
			//
			// some field set by the operator has changed
			existingApplication.Spec = application.Spec
			if err := r.Update(ctx, existingApplication); err != nil {
				reconcilerlog.Error(err, "failed to update Application for Flow")
				return ctrl.Result{}, err
			}
			detectedDrift = true
		} else {
			reconcilerlog.Info("no Application drift detected for Flow")
		}
	}

	// Reconcile the Sensor
	existingSensor := &eventsv1.Sensor{}
	err = r.Get(ctx, req.NamespacedName, existingSensor)
	if err != nil && !apierrors.IsNotFound(err) {
		reconcilerlog.Error(err, "failed to check for existing Sensor")
		// Let's return the error for the reconciliation be re-trigged again
		return ctrl.Result{}, err
	}

	existingSensorNotFound := err != nil

	sensor, err := sensorbuilder.BuildSensor(flow, flowTriggers, flowSteps, r.WorkflowTemplates)
	if err != nil {
		reconcilerlog.Error(err, "failed to build Sensor", "flow", flow)
		condition := metav1.Condition{
			Type:    conditionType,
			Status:  metav1.ConditionFalse,
			Reason:  "SensorBuildFailed",
			Message: fmt.Sprintf("Failed to build Sensor: %s", err),
		}
		if err := r.setCondition(ctx, req, flow, condition); err != nil {
			reconcilerlog.Error(err, "failed to update Flow status after sensor build")
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	// Set the ownerRef for the Sensor
	// More info: https://kubernetes.io/docs/concepts/overview/working-with-objects/owners-dependents/
	if err := ctrl.SetControllerReference(flow, sensor, r.Scheme); err != nil {
		reconcilerlog.Error(err, "unable to set Sensor owner reference")
		return ctrl.Result{}, err
	}

	if existingSensorNotFound {
		if err := r.Create(ctx, sensor); err != nil {
			reconcilerlog.Error(err, "failed to create Sensor for Flow")
			return ctrl.Result{}, err
		}
		detectedDrift = true
	} else if !equality.Semantic.DeepDerivative(sensor.Spec, existingSensor.Spec) {
		//
		// For discussion on the comparison here, see:
		// https://github.com/kubernetes-sigs/kubebuilder/issues/592
		//
		// some field set by the operator has changed
		existingSensor.Spec = sensor.Spec
		if err := r.Update(ctx, existingSensor); err != nil {
			reconcilerlog.Error(err, "failed to update Sensor for Flow")
			return ctrl.Result{}, err
		}
		detectedDrift = true
	} else {
		reconcilerlog.Info("no Sensor drift detected for Flow")
	}

	// Reconcile the EventSource
	for _, flowTrigger := range flowTriggers {
		switch trigger := flowTrigger.(type) {
		case *v1alpha1.GitHubPullRequestTrigger, *v1alpha1.GitHubPushTrigger:
			githubRepoOrg, githubRepoName, err := gitutil.GetRepoOrgName(trigger.GetRepoUrl())
			if err != nil {
				reconcilerlog.Error(err, "failed to get github repo name for EventSource", "flow", flow)
				condition := metav1.Condition{
					Type:    conditionType,
					Status:  metav1.ConditionFalse,
					Reason:  "EventSourceFailed",
					Message: fmt.Sprintf("Failed to get github repo name for EventSource: %s", err),
				}
				if err := r.setCondition(ctx, req, flow, condition); err != nil {
					reconcilerlog.Error(err, "failed to update Flow status after event source github repo name")
					return ctrl.Result{}, err
				}
				return ctrl.Result{}, nil
			}

			syncedGithubRepoNames, foundSyncedGithubRepoOrg := r.SyncedGithubRepos[githubRepoOrg]
			if !foundSyncedGithubRepoOrg || !syncedGithubRepoNames[githubRepoName] {

				eventSource := eventsourcebuilder.BuildGithubEventSource(githubRepoOrg, githubRepoName)
				existingEventSource := &eventsv1.EventSource{}
				existingNamespaceName := client.ObjectKey{
					Namespace: eventSource.ObjectMeta.Namespace,
					Name:      eventSource.ObjectMeta.Name,
				}
				err = r.Get(ctx, existingNamespaceName, existingEventSource)
				if err != nil && !apierrors.IsNotFound(err) {
					reconcilerlog.Error(err, "failed to check for existing github event source")
					// Let's return the error for the reconciliation be re-trigged again
					return ctrl.Result{}, err
				}

				existingEventSourceNotFound := err != nil

				// Note: The ownerRef for the EventSource cannot be set, since
				// these are in a separate namespace

				if existingEventSourceNotFound {
					if err := r.Create(ctx, eventSource); err != nil {
						reconcilerlog.Error(err, "failed to create github EventSource for Flow")
						return ctrl.Result{}, err
					}
					detectedDrift = true
				} else {
					needsUpdate := mergeOwnedRepos(existingEventSource, githubRepoOrg, githubRepoName)
					if needsUpdate {
						if err := r.Update(ctx, existingEventSource); err != nil {
							reconcilerlog.Error(err, "failed to update github EventSource for Flow")
							return ctrl.Result{}, err
						}
						detectedDrift = true
					} else {
						reconcilerlog.Info("no github EventSource drift detected for Flow")
					}
				}

				// Reconcile GitHub Settings
				err := ghsettings.SyncGitHubSettingsForRepo(
					ctx,
					r.GitHubTransport,
					r.GitHubClient,
					githubRepoOrg,
					githubRepoName,
				)
				if err != nil {
					reconcilerlog.Error(err, "failed to sync GitHub settings for Flow")
					return ctrl.Result{}, err
				}

				if !foundSyncedGithubRepoOrg {
					syncedGithubRepoNames = make(map[string]bool)
					r.SyncedGithubRepos[githubRepoOrg] = syncedGithubRepoNames
				}
				syncedGithubRepoNames[githubRepoName] = true
			}

		case *v1alpha1.GiteaPullRequestTrigger, *v1alpha1.GiteaPushTrigger:
			giteaRepoOrg, giteaRepoName, err := gitutil.GetRepoOrgName(trigger.GetRepoUrl())
			if err != nil {
				reconcilerlog.Error(err, "failed to get gitea repo name for EventSource", "flow", flow)
				condition := metav1.Condition{
					Type:    conditionType,
					Status:  metav1.ConditionFalse,
					Reason:  "EventSourceFailed",
					Message: fmt.Sprintf("Failed to get gitea repo name for EventSource: %s", err),
				}
				if err := r.setCondition(ctx, req, flow, condition); err != nil {
					reconcilerlog.Error(err, "failed to update Flow status after event source gitea repo name")
					return ctrl.Result{}, err
				}
				return ctrl.Result{}, nil
			}

			syncedGiteaRepoNames, foundSyncedGiteaRepoOrg := r.SyncedGiteaRepos[giteaRepoOrg]
			if !foundSyncedGiteaRepoOrg || !syncedGiteaRepoNames[giteaRepoName] {

				eventSource := eventsourcebuilder.BuildGiteaEventSource(giteaRepoOrg, giteaRepoName)
				existingEventSource := &eventsv1.EventSource{}
				existingNamespaceName := client.ObjectKey{
					Namespace: eventSource.ObjectMeta.Namespace,
					Name:      eventSource.ObjectMeta.Name,
				}
				err = r.Get(ctx, existingNamespaceName, existingEventSource)
				if err != nil && !apierrors.IsNotFound(err) {
					reconcilerlog.Error(err, "failed to check for existing gitea event source")
					// Let's return the error for the reconciliation be re-trigged again
					return ctrl.Result{}, err
				}

				existingEventSourceNotFound := err != nil

				// Note: The ownerRef for the EventSource cannot be set, since
				// these are in a separate namespace

				if existingEventSourceNotFound {
					if err := r.Create(ctx, eventSource); err != nil {
						reconcilerlog.Error(err, "failed to create gitea EventSource for Flow")
						return ctrl.Result{}, err
					}
					detectedDrift = true
				} else {
					needsUpdate := mergeOwnedRepos(existingEventSource, giteaRepoOrg, giteaRepoName)
					if needsUpdate {
						if err := r.Update(ctx, existingEventSource); err != nil {
							reconcilerlog.Error(err, "failed to update gitea EventSource for Flow")
							return ctrl.Result{}, err
						}
						detectedDrift = true
					} else {
						reconcilerlog.Info("no gitea EventSource drift detected for Flow")
					}
				}

				// Reconcile GitHub Settings
				err := r.GiteaClient.SyncGiteaSettingsForRepo(
					ctx,
					giteaRepoOrg,
					giteaRepoName,
				)
				if err != nil {
					reconcilerlog.Error(err, "failed to sync Gitea settings for Flow")
					return ctrl.Result{}, err
				}

				if !foundSyncedGiteaRepoOrg {
					syncedGiteaRepoNames = make(map[string]bool)
					r.SyncedGiteaRepos[giteaRepoOrg] = syncedGiteaRepoNames
				}
				syncedGiteaRepoNames[giteaRepoName] = true
			}

		default:
			err := fmt.Errorf("unknown trigger type for flow %s: %T", flow.Name, trigger)
			reconcilerlog.Error(err, "failed to get trigger for EventSource", "flow", flow)
			condition := metav1.Condition{
				Type:    conditionType,
				Status:  metav1.ConditionFalse,
				Reason:  "EventSourceFailed",
				Message: fmt.Sprintf("Failed to get trigger for EventSource: %s", err),
			}
			if err := r.setCondition(ctx, req, flow, condition); err != nil {
				reconcilerlog.Error(err, "failed to update Flow status after event source trigger")
				return ctrl.Result{}, err
			}
			return ctrl.Result{}, nil
		}
	}

	if detectedDrift {
		reconcilerlog.Info("successfully synced Flow")
		condition := metav1.Condition{
			Type:    conditionType,
			Status:  metav1.ConditionTrue,
			Reason:  "FlowSynced",
			Message: "Successfully synced Flow resource",
		}
		if err := r.setCondition(ctx, req, flow, condition); err != nil {
			reconcilerlog.Error(err, "failed to update Flow status after sync")
			return ctrl.Result{}, err
		}
	}

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *FlowReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// todo could consider adding additional child objects (e.g. application)
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.Flow{}).
		Owns(&eventsv1.Sensor{}).
		Named("flow").
		Complete(r)
}

func mergeOwnedRepos(
	eventSource *eventsv1.EventSource,
	repoOrg string,
	repoName string,
) bool {
	githubEventSources := eventSource.Spec.Github
	githubEventSource := githubEventSources[eventsourcebuilder.EventSourceSectionName]
	ownedRepos := githubEventSource.Repositories
	for i := range ownedRepos {
		if ownedRepos[i].Owner == repoOrg {
			if slices.Contains(ownedRepos[i].Names, repoName) {
				return false
			}
			ownedRepos[i].Names = append(ownedRepos[i].Names, repoName)
			githubEventSource.Repositories = ownedRepos
			githubEventSources[eventsourcebuilder.EventSourceSectionName] = githubEventSource
			return true
		}
	}

	ownedRepos = append(ownedRepos, eventsv1.OwnedRepositories{
		Owner: repoOrg,
		Names: []string{repoName},
	})
	githubEventSource.Repositories = ownedRepos
	githubEventSources[eventsourcebuilder.EventSourceSectionName] = githubEventSource
	return true
}
