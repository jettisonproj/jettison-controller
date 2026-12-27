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

package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"os"
	"slices"
	"time"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	cdv1 "github.com/argoproj/argo-cd/v3/pkg/apis/application/v1alpha1"
	eventsv1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	rolloutsv1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	workflowsv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	v1alpha1 "github.com/jettisonproj/jettison-controller/api/v1alpha1"
	"github.com/jettisonproj/jettison-controller/internal/controller"
	"github.com/jettisonproj/jettison-controller/internal/controller/ghsettings"
	"github.com/jettisonproj/jettison-controller/internal/controller/giteasettings"
	"github.com/jettisonproj/jettison-controller/internal/controller/secretbuilder"
	"github.com/jettisonproj/jettison-controller/internal/webserver"
	"github.com/jettisonproj/jettison-controller/internal/workflowtemplates"
	// +kubebuilder:scaffold:imports
)

const (
	leaderElectionID   = "3d4b3c11.jettisonproj.io"
	podNamespaceEnvVar = "POD_NAMESPACE"
	podNameEnvVar      = "POD_NAME"
	podAppEnvVar       = "POD_APP"
	podRoleEnvVar      = "POD_ROLE"
	appLabelKey        = "app"
	roleLabelKey       = "role"
	podRoleStable      = "stable"
	podRoleCanary      = "canary"
	stablePodDelay     = 15 * time.Second

	// The default image registry used for pushing images. For docker hub, set to blank
	defaultImageRegistry = "ghcr.io/"
)

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))

	utilruntime.Must(cdv1.AddToScheme(scheme))
	utilruntime.Must(workflowsv1.AddToScheme(scheme))
	utilruntime.Must(eventsv1.AddToScheme(scheme))
	utilruntime.Must(rolloutsv1.AddToScheme(scheme))

	utilruntime.Must(v1alpha1.AddToScheme(scheme))
	// +kubebuilder:scaffold:scheme
}

func main() {
	var metricsAddr string
	var enableLeaderElection bool
	var probeAddr string
	var serverAddr string
	var workflowMysqlAddr string
	var githubKey string
	var giteaKey string
	var argocdKey string
	var imageRegistry string
	var dockerBuildArgs []string
	var secureMetrics bool
	var enableHTTP2 bool
	var tlsOpts []func(*tls.Config)
	flag.StringVar(&metricsAddr, "metrics-bind-address", "0", "The address the metrics endpoint binds to. "+
		"Use :8443 for HTTPS or :8080 for HTTP, or leave as 0 to disable the metrics service.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	flag.StringVar(&serverAddr, "server-bind-address", ":2846", "The address the server endpoint binds to.")
	flag.StringVar(&workflowMysqlAddr, "workflow-mysql-address", "/argo", "DSN (Data Source Name) of the workflow mysql database")
	flag.StringVar(&githubKey, "github-key", "/github-key/private-key.pem", "Path to the GitHub App key")
	flag.StringVar(&giteaKey, "gitea-key", "/gitea-key/config.json", "Path to the Gitea key config")
	flag.StringVar(&argocdKey, "argocd-key", "/argocd-jettisonproj-secret/password", "Path to the ArgoCD key")
	flag.StringVar(&imageRegistry, "image-registry", defaultImageRegistry, "Image registry to use")
	flag.Func("docker-build-arg", "Optional docker build arg in the form KEY=VALUE passed to every build. Can be repeated", func(dockerBuildArg string) error {
		dockerBuildArgs = append(dockerBuildArgs, dockerBuildArg)
		return nil
	})
	flag.BoolVar(&enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. "+
			"Enabling this will ensure there is only one active controller manager.")
	flag.BoolVar(&secureMetrics, "metrics-secure", true,
		"If set, the metrics endpoint is served securely via HTTPS. Use --metrics-secure=false to use HTTP instead.")
	flag.BoolVar(&enableHTTP2, "enable-http2", false,
		"If set, HTTP/2 will be enabled for the metrics and webhook servers")
	opts := zap.Options{
		Development: true,
	}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	// Apply image registry to the workflow templates
	imageRegistryParameter := workflowsv1.Parameter{
		Name:  "image-registry",
		Value: workflowsv1.AnyStringPtr(imageRegistry),
	}
	appendWorkflowTemplateParameter(
		imageRegistryParameter,
		&workflowtemplates.DockerBuildTestPublishTemplate.Inputs.Parameters,
	)
	appendWorkflowTemplateParameter(
		imageRegistryParameter,
		&workflowtemplates.ArgoCDGithubTemplate.Inputs.Parameters,
	)
	appendWorkflowTemplateParameter(
		imageRegistryParameter,
		&workflowtemplates.ArgoCDGiteaTemplate.Inputs.Parameters,
	)
	appendWorkflowTemplateParameter(
		imageRegistryParameter,
		&workflowtemplates.GitHubCreatePrTemplate.Inputs.Parameters,
	)
	appendWorkflowTemplateParameter(
		imageRegistryParameter,
		&workflowtemplates.GiteaCreatePrTemplate.Inputs.Parameters,
	)

	// Apply docker build args to the workflow templates
	if len(dockerBuildArgs) > 0 {
		appendDockerBuildArgs(
			dockerBuildArgs,
			&workflowtemplates.DockerBuildTestTemplate.ContainerSet.Containers[1].Args,
		)
		appendDockerBuildArgs(
			dockerBuildArgs,
			&workflowtemplates.DockerBuildTestPublishTemplate.ContainerSet.Containers[1].Args,
		)
	}

	// if the enable-http2 flag is false (the default), http/2 should be disabled
	// due to its vulnerabilities. More specifically, disabling http/2 will
	// prevent from being vulnerable to the HTTP/2 Stream Cancellation and
	// Rapid Reset CVEs. For more information see:
	// - https://github.com/advisories/GHSA-qppj-fm5r-hxr3
	// - https://github.com/advisories/GHSA-4374-p667-p6c8
	disableHTTP2 := func(c *tls.Config) {
		setupLog.Info("disabling http/2")
		c.NextProtos = []string{"http/1.1"}
	}

	if !enableHTTP2 {
		tlsOpts = append(tlsOpts, disableHTTP2)
	}

	webhookServer := webhook.NewServer(webhook.Options{
		TLSOpts: tlsOpts,
	})

	// Metrics endpoint is enabled in 'config/default/kustomization.yaml'. The Metrics options configure the server.
	// More info:
	// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.19.1/pkg/metrics/server
	// - https://book.kubebuilder.io/reference/metrics.html
	metricsServerOptions := metricsserver.Options{
		BindAddress:   metricsAddr,
		SecureServing: secureMetrics,
		TLSOpts:       tlsOpts,
	}

	if secureMetrics {
		// FilterProvider is used to protect the metrics endpoint with authn/authz.
		// These configurations ensure that only authorized users and service accounts
		// can access the metrics endpoint. The RBAC are configured in 'config/rbac/kustomization.yaml'. More info:
		// https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.19.1/pkg/metrics/filters#WithAuthenticationAndAuthorization
		metricsServerOptions.FilterProvider = filters.WithAuthenticationAndAuthorization

		// TODO(user): If CertDir, CertName, and KeyName are not specified, controller-runtime will automatically
		// generate self-signed certificates for the metrics server. While convenient for development and testing,
		// this setup is not recommended for production.
	}

	controllerPodNamespace := os.Getenv(podNamespaceEnvVar)
	if controllerPodNamespace == "" {
		setupLog.Info(fmt.Sprintf("pod namespace env var not set: %s", podNamespaceEnvVar))
		os.Exit(1)
	}

	controllerPodName := os.Getenv(podNameEnvVar)
	if controllerPodName == "" {
		setupLog.Info(fmt.Sprintf("pod name env var not set: %s", podNameEnvVar))
		os.Exit(1)
	}

	controllerPodApp := os.Getenv(podAppEnvVar)
	if controllerPodApp == "" {
		setupLog.Info(fmt.Sprintf("pod app env var not set: %s", podAppEnvVar))
		os.Exit(1)
	}

	controllerPodRole := os.Getenv(podRoleEnvVar)
	if controllerPodRole == "" {
		setupLog.Info(fmt.Sprintf("pod role env var not set: %s", podRoleEnvVar))
		os.Exit(1)
	}

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                  scheme,
		Metrics:                 metricsServerOptions,
		WebhookServer:           webhookServer,
		HealthProbeBindAddress:  probeAddr,
		LeaderElection:          enableLeaderElection,
		LeaderElectionID:        leaderElectionID,
		LeaderElectionNamespace: controllerPodNamespace,
		// LeaderElectionReleaseOnCancel defines if the leader should step down voluntarily
		// when the Manager ends. This requires the binary to immediately end when the
		// Manager is stopped, otherwise, this setting is unsafe. Setting this significantly
		// speeds up voluntary leader transitions as the new leader don't have to wait
		// LeaseDuration time first.
		//
		// In the default scaffold provided, the program ends immediately after
		// the manager stops, so would be fine to enable this option. However,
		// if you are doing or is intended to do any operation such as perform cleanups
		// after the manager stops then its usage might be unsafe.
		LeaderElectionReleaseOnCancel: true,
	})
	if err != nil {
		setupLog.Error(err, "unable to create manager")
		os.Exit(1)
	}

	err = mgr.GetFieldIndexer().IndexField(
		context.Background(),
		&corev1.Pod{},
		webserver.JETTISON_APP_INDEX_KEY,
		func(obj client.Object) []string {
			item, ok := obj.(*corev1.Pod)
			if !ok {
				setupLog.Error(fmt.Errorf("unexpected type when indexing pod: %T", obj), "error indexing pod")
				return nil
			}
			appLabel := item.ObjectMeta.Labels[webserver.JETTISON_APP_LABEL_KEY]
			if appLabel == "" {
				return nil
			}
			return []string{appLabel}
		},
	)
	if err != nil {
		setupLog.Error(err, "unable to add pod indexer to manager")
		os.Exit(1)
	}

	githubTransport, githubClient, err := ghsettings.GetGitHubClient(githubKey)
	if err != nil {
		setupLog.Error(err, "unable to create GitHub client")
		os.Exit(1)
	}

	giteaClient, err := giteasettings.NewClientFromConfigFile(giteaKey)
	if err != nil {
		setupLog.Error(err, "unable to create Gitea client")
		os.Exit(1)
	}

	// Load the Flow secrets at startup. The manager cache is not started
	// yet, so the API reader is used to read directly from the API server
	flowSecrets, err := secretbuilder.LoadFlowSecrets(context.Background(), mgr.GetAPIReader())
	if err != nil {
		setupLog.Error(err, "unable to load Flow secrets")
		os.Exit(1)
	}

	if err = (&controller.FlowReconciler{
		Client:            mgr.GetClient(),
		Scheme:            mgr.GetScheme(),
		GitHubTransport:   githubTransport,
		GitHubClient:      githubClient,
		GiteaClient:       giteaClient,
		APIReader:         mgr.GetAPIReader(),
		FlowSecrets:       flowSecrets,
		SyncedNamespaces:  make(map[string]bool),
		SyncedProjects:    make(map[string]bool),
		SyncedGithubRepos: make(map[string]map[string]bool),
		SyncedGiteaRepos:  make(map[string]map[string]bool),
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Flow")
		os.Exit(1)
	}
	// +kubebuilder:scaffold:builder

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	if err = (&webserver.FlowWebServer{
		BindAddress:            serverAddr,
		WorkflowMysqlAddress:   workflowMysqlAddr,
		ArgoCDKey:              argocdKey,
		Client:                 mgr.GetClient(),
		Cache:                  mgr.GetCache(),
		Scheme:                 mgr.GetScheme(),
		ControllerPodNamespace: controllerPodNamespace,
		ControllerPodName:      controllerPodName,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create webserver", "webserver", "Flow")
		os.Exit(1)
	}

	workflowTemplateSyncer := &workflowtemplates.WorkflowTemplateSyncer{
		Client: mgr.GetClient(),
	}
	err = mgr.Add(workflowTemplateSyncer)
	if err != nil {
		setupLog.Error(err, "failed to set up workflow template syncer")
		os.Exit(1)
	}

	if enableLeaderElection {
		err = handleLeaderElectionStartup(
			mgr.GetAPIReader(),
			mgr.GetClient(),
			controllerPodNamespace,
			controllerPodApp,
			controllerPodRole,
		)
		if err != nil {
			setupLog.Error(err, "failed to handle leader election startup")
			os.Exit(1)
		}
	}

	setupLog.Info("starting manager")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}

	setupLog.Info("exiting immediately: the leader lease has been released")
}

// Currently, Coordinated Leader Election is not supported.
// See: https://github.com/kubernetes-sigs/controller-runtime/issues/3309
// As a workaround, attempt to prioritize controllers with the "canary"
// role as leaders, so that it is tested before promoting further:
//   - "canary" pods delete the "stable" pods, so that the current leader
//     releases the lease (see LeaderElectionReleaseOnCancel) and the canary
//     can take over
//   - "stable" pods sleep at startup if canary pods are running, so that a
//     recreated stable pod does not win the lease back from the canary
func handleLeaderElectionStartup(
	reader client.Reader,
	writer client.Writer,
	controllerPodNamespace string,
	controllerPodApp string,
	controllerPodRole string,
) error {
	setupLog.Info("detected app and role", "app", controllerPodApp, "role", controllerPodRole)

	switch controllerPodRole {
	case podRoleStable:
		canaryPods, err := listActivePodsWithRole(reader, controllerPodNamespace, controllerPodApp, podRoleCanary)
		if err != nil {
			return err
		}

		if len(canaryPods) > 0 {
			setupLog.Info("canary pods found. Sleep to give canary pods priority...")
			time.Sleep(stablePodDelay)
			return nil
		}

		setupLog.Info("no canary pods found. Continuing...")
		return nil

	case podRoleCanary:
		stablePods, err := listActivePodsWithRole(reader, controllerPodNamespace, controllerPodApp, podRoleStable)
		if err != nil {
			return err
		}

		for i := range stablePods {
			stablePod := &stablePods[i]
			setupLog.Info("deleting stable pod so canary can be the leader", "pod", stablePod.Name)
			err = writer.Delete(context.Background(), stablePod)
			if client.IgnoreNotFound(err) != nil {
				return fmt.Errorf("failed to delete stable pod %s: %s", stablePod.Name, err)
			}
		}
		return nil

	default:
		setupLog.Info("unknown pod role", "role", controllerPodRole)
		return nil
	}
}

func listActivePodsWithRole(
	reader client.Reader,
	namespace string,
	app string,
	role string,
) ([]corev1.Pod, error) {
	pods := &corev1.PodList{}
	err := reader.List(
		context.Background(),
		pods,
		client.InNamespace(namespace),
		client.MatchingLabels{appLabelKey: app, roleLabelKey: role},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list %s pods: %s", role, err)
	}
	return slices.DeleteFunc(pods.Items, isPodDeleted), nil
}

func isPodDeleted(pod corev1.Pod) bool {
	return pod.DeletionTimestamp != nil
}

func appendDockerBuildArgs(
	dockerBuildArgs []string,
	containerArgs *[]string,
) {
	for i := range dockerBuildArgs {
		*containerArgs = append(*containerArgs, "--build-arg", dockerBuildArgs[i])
	}
}

func appendWorkflowTemplateParameter(
	parameter workflowsv1.Parameter,
	parameters *[]workflowsv1.Parameter,
) {
	*parameters = append(*parameters, parameter)
}
