package workflowtemplates

import (
	"fmt"

	workflows "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow"
	workflowsv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	ctrl "sigs.k8s.io/controller-runtime"
)

const (
	// GitHub App ID of the jettisonproj app
	githubAppId = "1682308"
	// GitHub App User ID of the jettisonproj app
	githubAppUserId = "223206062"
	// GitHub App User Name of jettisonproj app
	githubAppUserName = "jettisonproj[bot]"
)

var (
	log = ctrl.Log.WithName("workflowtemplates")

	activeDeadlineSeconds5m = intstr.FromInt(300) // 5m

	// For an example of BuildKit usage, see:
	// https://github.com/moby/buildkit/blob/master/examples/kubernetes/job.rootless.yaml
	buildKitUid int64 = 1000
	buildKitGid int64 = 1000
)

type WorkflowTemplates struct {
	GitHubCheckStartTemplate    workflowsv1.Template
	GiteaStatusStartTemplate    workflowsv1.Template
	DockerBuildTemplate         workflowsv1.Template
	ArgoCDGithubTemplate        workflowsv1.Template
	ArgoCDGiteaTemplate         workflowsv1.Template
	GitHubPreviewEnvTemplate    workflowsv1.Template
	GiteaPreviewEnvTemplate     workflowsv1.Template
	GitHubCreatePrTemplate      workflowsv1.Template
	GiteaCreatePrTemplate       workflowsv1.Template
	GitHubCheckCompleteTemplate workflowsv1.Template
	GiteaCheckCompleteTemplate  workflowsv1.Template
	CICDTemplate                workflowsv1.ClusterWorkflowTemplate
}

func NewWorkflowTemplates(
	imageRegistry string,
	dockerBuildArgs []string,
) WorkflowTemplates {

	// Deploy Step Image for GitHub Checks
	deployStepsGitHubCheckImage := fmt.Sprintf(
		"%sjettisonproj/deploy-steps/github-check:b4dd907ea4b5846b1c7fd3b54d1303a5caf067b6",
		imageRegistry,
	)
	// Deploy Step Image for ArgoCD Config Update
	deployStepsArgoCDImage := fmt.Sprintf(
		"%sjettisonproj/deploy-steps/argocd:5be066524a2b52dadca029cc59a2f19ee3982c3c",
		imageRegistry,
	)
	// Deploy Step Image for Preview Env
	deployStepsPreviewEnvImage := fmt.Sprintf(
		"%sjettisonproj/deploy-steps/preview-env:8978ce8c7339261761e8593178f0d0db7cb654ae",
		imageRegistry,
	)
	// Deploy Step Image for Docker Build Diff Check
	deployStepsDockerBuildDiffCheckImage := fmt.Sprintf(
		"%sjettisonproj/deploy-steps/docker-build-diff-check:d5b66780febb69465081f7631511c5f7a1929c7d",
		imageRegistry,
	)
	// Deploy Step Image for Docker Build
	deployStepsDockerBuildImage := fmt.Sprintf(
		"%sjettisonproj/deploy-steps/docker-build:eec6bf9415a0ff11549e3ff0499bf526e398d30e",
		imageRegistry,
	)
	// Deploy Step Image for GitHub PR Creation
	deployStepsGitHubCreatePr := fmt.Sprintf(
		"%sjettisonproj/deploy-steps/create-pr:22dda1434ec3410d9bfcc29a40e0af429cae237e",
		imageRegistry,
	)

	// deploy-step-github-check-start
	// Starts a GitHub check for the specified commit.
	// Outputs the check run id, so it can be completed later
	githubCheckStartTemplate := workflowsv1.Template{
		Name:                  "deploy-step-github-check-start",
		ActiveDeadlineSeconds: &activeDeadlineSeconds5m, // 5m
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// github-app-id - app id used for updating GitHub checks
				{
					Name:  "github-app-id",
					Value: workflowsv1.AnyStringPtr(githubAppId),
				},
				// repo-short - repo in the format <org-name>/<repo-name>
				{
					Name: "repo-short",
				},
				// workflow-url - the url to the Argo Workflow UI of this workflow run
				{
					Name:  "workflow-url",
					Value: workflowsv1.AnyStringPtr("https://argo.osoriano.com/workflows/{{workflow.namespace}}/{{workflow.name}}"),
				},
				// event-type - a short description of the event type (e.g. PR or Commit)
				{
					Name: "event-type",
				},
				// revision - the commit sha
				{
					Name: "revision",
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsGitHubCheckImage,
			Command: []string{
				"/github-check",
			},
			Args: []string{
				"github-start",
				"--app-id", "{{inputs.parameters.github-app-id}}",
				"--key-path", "/github-key/private-key.pem",
				"--repo-short", "{{inputs.parameters.repo-short}}",
				"--details-url", "{{inputs.parameters.workflow-url}}",
				"--event-type", "{{inputs.parameters.event-type}}",
				"--head-sha", "{{inputs.parameters.revision}}",
				"--output-file", "/tmp/check-run-id.txt",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					// Mount the configuration so we can update the git status
					Name:      "github-key",
					MountPath: "/github-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			// Mount the configuration so we can update the git status
			{
				Name: "github-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "github-key",
				},
			},
		},
		// export a global parameter so that it's available in the global exit handler.
		// it can be accessed under the object: workflow.outputs.parameters
		Outputs: workflowsv1.Outputs{
			Parameters: []workflowsv1.Parameter{
				{
					Name: "check-run-id",
					ValueFrom: &workflowsv1.ValueFrom{
						Path: "/tmp/check-run-id.txt",
					},
					GlobalName: "check-run-id",
				},
			},
		},
	}

	// deploy-step-gitea-status-start
	// Starts a pending Gitea commit status for the specified commit.
	giteaStatusStartTemplate := workflowsv1.Template{
		Name:                  "deploy-step-gitea-status-start",
		ActiveDeadlineSeconds: &activeDeadlineSeconds5m, // 5m
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// repo-short - repo in the format <org-name>/<repo-name>
				{
					Name: "repo-short",
				},
				// workflow-url - the url to the Argo Workflow UI of this workflow run
				{
					Name:  "workflow-url",
					Value: workflowsv1.AnyStringPtr("http://argo.localhost/workflows/{{workflow.namespace}}/{{workflow.name}}"),
				},
				// event-type - a short description of the event type (e.g. PR or Commit)
				{
					Name: "event-type",
				},
				// revision - the commit sha
				{
					Name: "revision",
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsGitHubCheckImage,
			Command: []string{
				"/github-check",
			},
			Args: []string{
				"gitea-start",
				"--gitea-base-url", "http://gitea.gitea:3000",
				"--config-path", "/gitea-key/config.json",
				"--repo-short", "{{inputs.parameters.repo-short}}",
				"--details-url", "{{inputs.parameters.workflow-url}}",
				"--event-type", "{{inputs.parameters.event-type}}",
				"--head-sha", "{{inputs.parameters.revision}}",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					Name:      "gitea-key",
					MountPath: "/gitea-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			{
				Name: "gitea-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "gitea-key",
				},
			},
		},
	}

	// docker-build
	// Will run the image build and optionally publish it
	dockerBuildTemplate := workflowsv1.Template{
		Name: "docker-build",
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				//  repo - the repo that will be cloned
				{
					Name: "repo",
				},
				// revision - the revision or commit sha that will be checked out
				{
					Name: "revision",
				},
				// revision-ref - the revision ref that will be used locally
				{
					Name: "revision-ref",
				},
				// dockerfile-path - the path to the Dockerfile which will be built
				{
					Name: "dockerfile-path",
				},
				// docker-context-dir - the path to the docker context dir that will be
				//                      used for the build
				{
					Name: "docker-context-dir",
				},
				// num-artifacts - the number of expected artifacts
				{
					Name: "num-artifacts",
				},
				// push-image - whether to push the images to the registry
				{
					Name: "push-image",
				},
				// image-repo - the image repo prefix used to publish the image to
				{
					Name: "image-repo",
				},
				// dockerfile-dir - the image repo suffix used to publish the image to
				{
					Name: "dockerfile-dir",
				},
				// image-registry - the image registry used to publish the image to
				{
					Name:  "image-registry",
					Value: workflowsv1.AnyStringPtr(imageRegistry),
				},
				// base-revision - the base revision or commit sha for the change
				{
					Name: "base-revision",
				},
				// base-revision-ref - the base revision ref that will be used locally
				{
					Name: "base-revision-ref",
				},
			},
		},
		ContainerSet: &workflowsv1.ContainerSetTemplate{
			Containers: []workflowsv1.ContainerNode{
				{
					Name:  "docker-build-diff-check",
					Image: deployStepsDockerBuildDiffCheckImage,
					Command: []string{
						"./docker-build-diff-check.sh",
					},
					Args: []string{
						"--repo-url", "{{inputs.parameters.repo}}",
						"--clone-path", "/workspace",
						"--head-revision-hash", "{{inputs.parameters.revision}}",
						"--head-revision-ref", "{{inputs.parameters.revision-ref}}",
						"--dockerfile", "{{inputs.parameters.dockerfile-path}}",
						"--docker-context-dir", "{{inputs.parameters.docker-context-dir}}",
						"--status-file", "/workspace/jettison-deploy-step-status.txt",
						"--repo-override-dir", "/repo",
						"--base-revision-hash", "{{inputs.parameters.base-revision}}",
						"--base-revision-ref", "{{inputs.parameters.base-revision-ref}}",
					},
				},
				{
					Name:  "main",
					Image: deployStepsDockerBuildImage,
					Command: []string{
						"/home/user/docker-build",
					},
					Args: []string{
						"--clone-path", "/workspace",
						"--dockerfile", "{{inputs.parameters.dockerfile-path}}",
						"--docker-context-dir", "{{inputs.parameters.docker-context-dir}}",
						"--status-file", "/workspace/jettison-deploy-step-status.txt",
						"--artifacts-dir", "/artifacts",
						"--num-artifacts", "{{inputs.parameters.num-artifacts}}",
						"--push-image", "{{inputs.parameters.push-image}}",
						"--revision-hash", "{{inputs.parameters.revision}}",
						"--image-registry", "{{inputs.parameters.image-registry}}",
						"--image-repo", "{{inputs.parameters.image-repo}}",
						"--dockerfile-dir", "{{inputs.parameters.dockerfile-dir}}",
					},
					SecurityContext: &corev1.SecurityContext{
						RunAsUser:  &buildKitUid,
						RunAsGroup: &buildKitGid,
						SeccompProfile: &corev1.SeccompProfile{
							Type: corev1.SeccompProfileTypeUnconfined,
						},
						AppArmorProfile: &corev1.AppArmorProfile{
							Type: corev1.AppArmorProfileTypeUnconfined,
						},
					},
					VolumeMounts: []corev1.VolumeMount{
						// Mount the configuration so we can push the docker image
						{
							Name:      "docker-config",
							MountPath: "/home/user/.docker",
						},
						// Mount the BuildKit cache in case a build is needed
						{
							Name:      "buildkit-cache",
							MountPath: "/home/user/.local/share",
						},
					},
					Dependencies: []string{"docker-build-diff-check"},
				},
			},
			VolumeMounts: []corev1.VolumeMount{
				// Mount the shared repo workspace between the docker-build steps
				{
					Name:      "docker-build-workspace",
					MountPath: "/workspace",
				},
				// Mount the shared test artifacts dir between the docker-build steps
				{
					Name:      "docker-build-artifacts",
					MountPath: "/artifacts",
				},
			},
		},
		Volumes: []corev1.Volume{
			// Create a volume to share a repo workspace between the docker-build steps
			{
				Name:     "docker-build-workspace",
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
			// Create a volume to share test artifacts between the docker-build steps
			{
				Name:     "docker-build-artifacts",
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
			// Mount the configuration so we can push the docker image
			{
				Name: "docker-config",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "regcred",
				},
			},
			// Use a pre-created volume to re-use the build cache between runs
			{
				Name: "buildkit-cache",
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
					ClaimName: "buildkit-cache-pvc",
				},
			},
		},
		// export the jettison-deploy-step-status to distinguish a "Skipped" docker build
		// which can cause further steps to be skipped
		// it can be accessed under the object: {tasks.<task-name>.outputs.parameters.jettison-deploy-step-status}}
		Outputs: workflowsv1.Outputs{
			Parameters: []workflowsv1.Parameter{
				{
					Name: "jettison-deploy-step-status",
					ValueFrom: &workflowsv1.ValueFrom{
						Path: "/workspace/jettison-deploy-step-status.txt",
					},
				},
			},
		},
	}

	// deploy-step-argocd-github
	// Deploy an image revision to the resource in the specified
	// argo cd config repo in GitHub
	argoCDGithubTemplate := workflowsv1.Template{
		Name: "deploy-step-argocd-github",
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// deploy-repo - the repo containing the argo configs
				{
					Name: "deploy-repo",
				},
				// deploy-revision - the deploy-repo revision to update
				{
					Name: "deploy-revision",
				},
				// github-app-id - app id used for updating the deploy-repo
				{
					Name:  "github-app-id",
					Value: workflowsv1.AnyStringPtr(githubAppId),
				},
				// github-app-user-id - app id used for updating the deploy-repo
				{
					Name:  "github-app-user-id",
					Value: workflowsv1.AnyStringPtr(githubAppUserId),
				},
				// github-app-user-name - app user name for updating the deploy repo
				{
					Name:  "github-app-user-name",
					Value: workflowsv1.AnyStringPtr(githubAppUserName),
				},
				// resource-path - the path containing the resources to update
				{
					Name: "resource-path",
				},
				// image-repo - the target image repo prefix which will be updated in the argo configs
				{
					Name: "image-repo",
				},
				// build-revision - the target build revision used to update the argo configs
				{
					Name: "build-revision",
				},
				// dockerfile-dir - the target image repo suffix which will be updated in the argo configs
				{
					Name: "dockerfile-dir",
				},
				// image-registry - the image registry used for updating images
				{
					Name:  "image-registry",
					Value: workflowsv1.AnyStringPtr(imageRegistry),
				},
				// argocd-app-namespace - the ArgoCD application namespace
				{
					Name: "argocd-app-namespace",
				},
				// argocd-app-name - the ArgoCD application name
				{
					Name: "argocd-app-name",
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsArgoCDImage,
			Command: []string{
				"./deploy-step-argocd.sh",
			},
			Args: []string{
				"github",
				"--repo-url", "{{inputs.parameters.deploy-repo}}",
				"--repo-branch", "{{inputs.parameters.deploy-revision}}",
				"--app-id", "{{inputs.parameters.github-app-id}}",
				"--app-user-id", "{{inputs.parameters.github-app-user-id}}",
				"--app-user-name", "{{inputs.parameters.github-app-user-name}}",
				"--key-path", "/github-key/private-key.pem",
				"--resource-path", "{{inputs.parameters.resource-path}}",
				"--image-registry", "{{inputs.parameters.image-registry}}",
				"--image-repo-prefix", "{{inputs.parameters.image-repo}}",
				"--image-tag", "{{inputs.parameters.build-revision}}",
				"--image-repo-suffix", "{{inputs.parameters.dockerfile-dir}}",
				"--argocd-app-namespace", "{{inputs.parameters.argocd-app-namespace}}",
				"--argocd-app-name", "{{inputs.parameters.argocd-app-name}}",
				"--status-file", "/tmp/jettison-deploy-step-status.txt",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					// Mount the configuration so we can push to github
					Name:      "github-key",
					MountPath: "/github-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			// Mount the configuration so we can push to github
			{
				Name: "github-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "github-key",
				},
			},
		},
		// export the jettison-deploy-step-status to distinguish a "Skipped" update
		// which can cause further steps to be skipped
		// it can be accessed under the object: {tasks.<task-name>.outputs.parameters.jettison-deploy-step-status}}
		Outputs: workflowsv1.Outputs{
			Parameters: []workflowsv1.Parameter{
				{
					Name: "jettison-deploy-step-status",
					ValueFrom: &workflowsv1.ValueFrom{
						Path: "/tmp/jettison-deploy-step-status.txt",
					},
				},
			},
		},
		Synchronization: &workflowsv1.Synchronization{
			Mutexes: []*workflowsv1.Mutex{
				{
					// todo may need to include namespace
					Name: "{{inputs.parameters.deploy-repo}}/{{inputs.parameters.resource-path}}",
				},
			},
		},
	}

	// deploy-step-argocd-gitea
	// Deploy an image revision to the resource in the specified
	// argo cd config repo in Gitea
	argoCDGiteaTemplate := workflowsv1.Template{
		Name: "deploy-step-argocd-gitea",
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// deploy-repo - the repo containing the argo configs
				{
					Name: "deploy-repo",
				},
				// deploy-revision - the deploy-repo revision to update
				{
					Name: "deploy-revision",
				},
				// resource-path - the path containing the resources to update
				{
					Name: "resource-path",
				},
				// image-repo - the target image repo prefix which will be updated in the argo configs
				{
					Name: "image-repo",
				},
				// build-revision - the target build revision used to update the argo configs
				{
					Name: "build-revision",
				},
				// dockerfile-dir - the target image repo suffix which will be updated in the argo configs
				{
					Name: "dockerfile-dir",
				},
				// image-registry - the image registry used for updating images
				{
					Name:  "image-registry",
					Value: workflowsv1.AnyStringPtr(imageRegistry),
				},
				// argocd-app-namespace - the ArgoCD application namespace
				{
					Name: "argocd-app-namespace",
				},
				// argocd-app-name - the ArgoCD application name
				{
					Name: "argocd-app-name",
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsArgoCDImage,
			Command: []string{
				"./deploy-step-argocd.sh",
			},
			Args: []string{
				"gitea",
				"--repo-url", "{{inputs.parameters.deploy-repo}}",
				"--repo-branch", "{{inputs.parameters.deploy-revision}}",
				"--gitea-base-url", "http://gitea.gitea:3000",
				"--config-path", "/gitea-key/config.json",
				"--resource-path", "{{inputs.parameters.resource-path}}",
				"--image-registry", "{{inputs.parameters.image-registry}}",
				"--image-repo-prefix", "{{inputs.parameters.image-repo}}",
				"--image-tag", "{{inputs.parameters.build-revision}}",
				"--image-repo-suffix", "{{inputs.parameters.dockerfile-dir}}",
				"--argocd-app-namespace", "{{inputs.parameters.argocd-app-namespace}}",
				"--argocd-app-name", "{{inputs.parameters.argocd-app-name}}",
				"--status-file", "/tmp/jettison-deploy-step-status.txt",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					// Mount the configuration so we can push to Gitea
					Name:      "gitea-key",
					MountPath: "/gitea-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			// Mount the configuration so we can push to Gitea
			{
				Name: "gitea-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "gitea-key",
				},
			},
		},
		// export the jettison-deploy-step-status to distinguish a "Skipped" update
		// which can cause further steps to be skipped
		// it can be accessed under the object: {tasks.<task-name>.outputs.parameters.jettison-deploy-step-status}}
		Outputs: workflowsv1.Outputs{
			Parameters: []workflowsv1.Parameter{
				{
					Name: "jettison-deploy-step-status",
					ValueFrom: &workflowsv1.ValueFrom{
						Path: "/tmp/jettison-deploy-step-status.txt",
					},
				},
			},
		},
		Synchronization: &workflowsv1.Synchronization{
			Mutexes: []*workflowsv1.Mutex{
				{
					// todo may need to include namespace
					Name: "{{inputs.parameters.deploy-repo}}/{{inputs.parameters.resource-path}}",
				},
			},
		},
	}

	// deploy-step-github-preview-env
	// Deploy an image revision to the ephemeral/preview resources.
	// Uses the specified deploy-repo as the base manifests. Names will
	// be substituted (e.g. with pr number and commit sha suffix) to ensure
	// they are unique and can be deployed on each PR
	githubPreviewEnvTemplate := workflowsv1.Template{
		Name: "deploy-step-github-preview-env",
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// deploy-repo - the repo containing the base manifest configs
				{
					Name: "deploy-repo",
				},
				// deploy-revision - the deploy-repo revision to clone
				{
					Name: "deploy-revision",
				},
				// resource-path - the path containing the base manifest configs
				{
					Name: "resource-path",
				},
				// image-repo - the target image repo prefix which will be applied on the base manifests
				// This is also the short name of the repo containing the PR to comment on
				{
					Name: "image-repo",
				},
				// build-revision - the target build revision which will be applied on the base manifests
				{
					Name: "build-revision",
				},
				// dockerfile-dir - the target image repo suffix which will be applied on the base manifests
				{
					Name: "dockerfile-dir",
				},
				// pr-number - the number of the PR that triggered the workflow
				{
					Name: "pr-number",
				},
				// workflow-url - the url to the Argo Workflow UI of this workflow run
				{
					Name:  "workflow-url",
					Value: workflowsv1.AnyStringPtr("https://argo.osoriano.com/workflows/{{workflow.namespace}}/{{workflow.name}}"),
				},
				// image-registry - the image registry which will be applied on the base manifests
				{
					Name:  "image-registry",
					Value: workflowsv1.AnyStringPtr(imageRegistry),
				},
				// preview-url-protocol - the protocol used to access HTTPRoute hostnames. Either 'http' or 'https'
				{
					Name:  "preview-url-protocol",
					Value: workflowsv1.AnyStringPtr("https"),
				},
				// github-app-id - app id used for commenting on the PR
				{
					Name:  "github-app-id",
					Value: workflowsv1.AnyStringPtr(githubAppId),
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsPreviewEnvImage,
			Command: []string{
				"./deploy-step-preview-env.sh",
			},
			Args: []string{
				"github",
				"--repo-url", "{{inputs.parameters.deploy-repo}}",
				"--repo-branch", "{{inputs.parameters.deploy-revision}}",
				"--resource-path", "{{inputs.parameters.resource-path}}",
				"--image-registry", "{{inputs.parameters.image-registry}}",
				"--image-repo-prefix", "{{inputs.parameters.image-repo}}",
				"--image-tag", "{{inputs.parameters.build-revision}}",
				"--image-repo-suffix", "{{inputs.parameters.dockerfile-dir}}",
				"--pr-number", "{{inputs.parameters.pr-number}}",
				"--workflow-url", "{{inputs.parameters.workflow-url}}",
				"--preview-url-protocol", "{{inputs.parameters.preview-url-protocol}}",
				"--pr-repo-short-name", "{{inputs.parameters.image-repo}}",
				"--app-id", "{{inputs.parameters.github-app-id}}",
				"--key-path", "/github-key/private-key.pem",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					// Mount the configuration so we can comment on the GitHub PR
					Name:      "github-key",
					MountPath: "/github-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			// Mount the configuration so we can comment on the GitHub PR
			{
				Name: "github-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "github-key",
				},
			},
		},
	}

	// deploy-step-gitea-preview-env
	// Deploy an image revision to the ephemeral/preview resources.
	// Uses the specified deploy-repo as the base manifests. Names will
	// be substituted (e.g. with pr number and commit sha suffix) to ensure
	// they are unique and can be deployed on each PR
	giteaPreviewEnvTemplate := workflowsv1.Template{
		Name: "deploy-step-gitea-preview-env",
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// deploy-repo - the repo containing the base manifest configs
				{
					Name: "deploy-repo",
				},
				// deploy-revision - the deploy-repo revision to clone
				{
					Name: "deploy-revision",
				},
				// resource-path - the path containing the base manifest configs
				{
					Name: "resource-path",
				},
				// image-repo - the target image repo prefix which will be applied on the base manifests
				// This is also the short name of the repo containing the PR to comment on
				{
					Name: "image-repo",
				},
				// build-revision - the target build revision which will be applied on the base manifests
				{
					Name: "build-revision",
				},
				// dockerfile-dir - the target image repo suffix which will be applied on the base manifests
				{
					Name: "dockerfile-dir",
				},
				// pr-number - the number of the PR that triggered the workflow
				{
					Name: "pr-number",
				},
				// workflow-url - the url to the Argo Workflow UI of this workflow run
				{
					Name:  "workflow-url",
					Value: workflowsv1.AnyStringPtr("http://argo.localhost/workflows/{{workflow.namespace}}/{{workflow.name}}"),
				},
				// image-registry - the image registry which will be applied on the base manifests
				{
					Name:  "image-registry",
					Value: workflowsv1.AnyStringPtr(imageRegistry),
				},
				// preview-url-protocol - the protocol used to access HTTPRoute hostnames. Either 'http' or 'https'
				{
					Name:  "preview-url-protocol",
					Value: workflowsv1.AnyStringPtr("http"),
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsPreviewEnvImage,
			Command: []string{
				"./deploy-step-preview-env.sh",
			},
			Args: []string{
				"gitea",
				"--repo-url", "{{inputs.parameters.deploy-repo}}",
				"--repo-branch", "{{inputs.parameters.deploy-revision}}",
				"--resource-path", "{{inputs.parameters.resource-path}}",
				"--image-registry", "{{inputs.parameters.image-registry}}",
				"--image-repo-prefix", "{{inputs.parameters.image-repo}}",
				"--image-tag", "{{inputs.parameters.build-revision}}",
				"--image-repo-suffix", "{{inputs.parameters.dockerfile-dir}}",
				"--pr-number", "{{inputs.parameters.pr-number}}",
				"--workflow-url", "{{inputs.parameters.workflow-url}}",
				"--preview-url-protocol", "{{inputs.parameters.preview-url-protocol}}",
				"--pr-repo-short-name", "{{inputs.parameters.image-repo}}",
				"--gitea-base-url", "http://gitea.gitea:3000",
				"--config-path", "/gitea-key/config.json",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					// Mount the configuration so we can comment on the Gitea PR
					Name:      "gitea-key",
					MountPath: "/gitea-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			// Mount the configuration so we can comment on the Gitea PR
			{
				Name: "gitea-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "gitea-key",
				},
			},
		},
	}

	// deploy-step-create-github-pr
	// Create a PR in a specified GitHub repo after substituting the image tag
	githubCreatePrTemplate := workflowsv1.Template{
		Name: "deploy-step-create-github-pr",
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// target-repo - the repo containing the files to update
				{
					Name: "target-repo",
				},
				// target-repo-short-name - the repo short name. e.g. <repo-org>/<repo-name>
				{
					Name: "target-repo-short-name",
				},
				// target-branch - the target-repo branch to update
				{
					Name: "target-branch",
				},
				// github-app-id - app id used for updating the target-repo
				{
					Name:  "github-app-id",
					Value: workflowsv1.AnyStringPtr(githubAppId),
				},
				// github-app-user-id - app id used for updating the target-repo
				{
					Name:  "github-app-user-id",
					Value: workflowsv1.AnyStringPtr(githubAppUserId),
				},
				// github-app-user-name - app user name for updating the deploy repo
				{
					Name:  "github-app-user-name",
					Value: workflowsv1.AnyStringPtr(githubAppUserName),
				},
				// file-paths - the file paths to substitute the image tags in
				{
					Name: "file-paths",
				},
				// image-repo - the image repo prefix which will be updated in the files
				{
					Name: "image-repo",
				},
				// build-revision - the build revision which will be updated in the files. e.g. image tag
				{
					Name: "build-revision",
				},
				// dockerfile-dir - the image repo suffix which will be updated in the files
				{
					Name: "dockerfile-dir",
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsGitHubCreatePr,
			Command: []string{
				"./deploy-step-create-pr.sh",
			},
			Args: []string{
				"github",
				"--repo-url", "{{inputs.parameters.target-repo}}",
				"--repo-short-name", "{{inputs.parameters.target-repo-short-name}}",
				"--repo-branch", "{{inputs.parameters.target-branch}}",
				"--app-id", "{{inputs.parameters.github-app-id}}",
				"--app-user-id", "{{inputs.parameters.github-app-user-id}}",
				"--app-user-name", "{{inputs.parameters.github-app-user-name}}",
				"--key-path", "/github-key/private-key.pem",
				"--file-paths", "{{inputs.parameters.file-paths}}",
				"--image-repo-prefix", "{{inputs.parameters.image-repo}}",
				"--image-tag", "{{inputs.parameters.build-revision}}",
				"--image-repo-suffix", "{{inputs.parameters.dockerfile-dir}}",
				"--created-pr-number-file", "/tmp/jettison-created-pr-number.txt",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					// Mount the configuration so we can push to github
					Name:      "github-key",
					MountPath: "/github-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			// Mount the configuration so we can push to github
			{
				Name: "github-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "github-key",
				},
			},
		},
		// export the jettison-created-pr-number to link to the created PR
		// it can be accessed under the object: {tasks.<task-name>.outputs.parameters.jettison-created-pr-number}}
		Outputs: workflowsv1.Outputs{
			Parameters: []workflowsv1.Parameter{
				{
					Name: "jettison-created-pr-number",
					ValueFrom: &workflowsv1.ValueFrom{
						Path: "/tmp/jettison-created-pr-number.txt",
					},
				},
			},
		},
	}

	// deploy-step-create-gitea-pr
	// Create a PR in a specified Gitea repo after substituting the image tag
	giteaCreatePrTemplate := workflowsv1.Template{
		Name: "deploy-step-create-gitea-pr",
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// target-repo - the repo containing the files to update
				{
					Name: "target-repo",
				},
				// target-repo-short-name - the repo short name. e.g. <repo-org>/<repo-name>
				{
					Name: "target-repo-short-name",
				},
				// target-branch - the target-repo branch to update
				{
					Name: "target-branch",
				},
				// file-paths - the file paths to substitute the image tags in
				{
					Name: "file-paths",
				},
				// image-repo - the image repo prefix which will be updated in the files
				{
					Name: "image-repo",
				},
				// build-revision - the build revision which will be updated in the files. e.g. image tag
				{
					Name: "build-revision",
				},
				// dockerfile-dir - the image repo suffix which will be updated in the files
				{
					Name: "dockerfile-dir",
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsGitHubCreatePr,
			Command: []string{
				"./deploy-step-create-pr.sh",
			},
			Args: []string{
				"gitea",
				"--repo-url", "{{inputs.parameters.target-repo}}",
				"--repo-short-name", "{{inputs.parameters.target-repo-short-name}}",
				"--repo-branch", "{{inputs.parameters.target-branch}}",
				"--gitea-base-url", "http://gitea.gitea:3000",
				"--config-path", "/gitea-key/config.json",
				"--file-paths", "{{inputs.parameters.file-paths}}",
				"--image-repo-prefix", "{{inputs.parameters.image-repo}}",
				"--image-tag", "{{inputs.parameters.build-revision}}",
				"--image-repo-suffix", "{{inputs.parameters.dockerfile-dir}}",
				"--created-pr-number-file", "/tmp/jettison-created-pr-number.txt",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					// Mount the configuration so we can push to Gitea
					Name:      "gitea-key",
					MountPath: "/gitea-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			// Mount the configuration so we can push to Gitea
			{
				Name: "gitea-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "gitea-key",
				},
			},
		},
		// export the jettison-created-pr-number to link to the created PR
		// it can be accessed under the object: {tasks.<task-name>.outputs.parameters.jettison-created-pr-number}}
		Outputs: workflowsv1.Outputs{
			Parameters: []workflowsv1.Parameter{
				{
					Name: "jettison-created-pr-number",
					ValueFrom: &workflowsv1.ValueFrom{
						Path: "/tmp/jettison-created-pr-number.txt",
					},
				},
			},
		},
	}

	// deploy-step-github-check-complete
	// Completes a GitHub check for the specified commit.
	githubCheckCompleteTemplate := workflowsv1.Template{
		Name:                  "deploy-step-github-check-complete",
		ActiveDeadlineSeconds: &activeDeadlineSeconds5m, // 5m
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// github-app-id - app id used for updating GitHub checks
				{
					Name:  "github-app-id",
					Value: workflowsv1.AnyStringPtr(githubAppId),
				},
				// repo-short - repo in the format <org-name>/<repo-name>
				{
					Name: "repo-short",
				},
				// workflow-url - the url to the Argo Workflow UI of this workflow run
				{
					Name:  "workflow-url",
					Value: workflowsv1.AnyStringPtr("https://argo.osoriano.com/workflows/{{workflow.namespace}}/{{workflow.name}}"),
				},
				// event-type - a short description of the event type (e.g. PR or Commit)
				{
					Name: "event-type",
				},
				// check-run-id - the id of the GitHub Status Check to complete
				{
					Name: "check-run-id",
				},
				// workflow-status - status that will be used to complete the GitHub Check
				{
					Name: "workflow-status",
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsGitHubCheckImage,
			Command: []string{
				"/github-check",
			},
			Args: []string{
				"github-complete",
				"--app-id", "{{inputs.parameters.github-app-id}}",
				"--key-path", "/github-key/private-key.pem",
				"--repo-short", "{{inputs.parameters.repo-short}}",
				"--details-url", "{{inputs.parameters.workflow-url}}",
				"--event-type", "{{inputs.parameters.event-type}}",
				"--check-run-id", "{{inputs.parameters.check-run-id}}",
				"--workflow-status", "{{inputs.parameters.workflow-status}}",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					// Mount the configuration so we can update the git status
					Name:      "github-key",
					MountPath: "/github-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			// Mount the configuration so we can update the git status
			{
				Name: "github-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "github-key",
				},
			},
		},
	}

	// deploy-step-gitea-status-complete
	// Completes a Gitea commit status for the specified commit.
	giteaCheckCompleteTemplate := workflowsv1.Template{
		Name:                  "deploy-step-gitea-status-complete",
		ActiveDeadlineSeconds: &activeDeadlineSeconds5m, // 5m
		Inputs: workflowsv1.Inputs{
			Parameters: []workflowsv1.Parameter{
				// repo-short - repo in the format <org-name>/<repo-name>
				{
					Name: "repo-short",
				},
				// workflow-url - the url to the Argo Workflow UI of this workflow run
				{
					Name:  "workflow-url",
					Value: workflowsv1.AnyStringPtr("http://argo.localhost/workflows/{{workflow.namespace}}/{{workflow.name}}"),
				},
				// event-type - a short description of the event type (e.g. PR or Commit)
				{
					Name: "event-type",
				},
				// revision - the commit sha of the Gitea commit status to complete
				{
					Name: "revision",
				},
				// workflow-status - status that will be used to complete the Gitea commit status
				{
					Name: "workflow-status",
				},
			},
		},
		Container: &corev1.Container{
			Image: deployStepsGitHubCheckImage,
			Command: []string{
				"/github-check",
			},
			Args: []string{

				"gitea-complete",
				"--gitea-base-url", "http://gitea.gitea:3000",
				"--config-path", "/gitea-key/config.json",
				"--repo-short", "{{inputs.parameters.repo-short}}",
				"--details-url", "{{inputs.parameters.workflow-url}}",
				"--event-type", "{{inputs.parameters.event-type}}",
				"--head-sha", "{{inputs.parameters.revision}}",
				"--workflow-status", "{{inputs.parameters.workflow-status}}",
			},
			VolumeMounts: []corev1.VolumeMount{
				{
					Name:      "gitea-key",
					MountPath: "/gitea-key",
				},
			},
		},
		Volumes: []corev1.Volume{
			{
				Name: "gitea-key",
				Secret: &corev1.SecretVolumeSource{
					SecretName: "gitea-key",
				},
			},
		},
	}

	// Apply docker build args to the workflow templates
	if len(dockerBuildArgs) > 0 {
		appendDockerBuildArgs(
			dockerBuildArgs,
			&dockerBuildTemplate.ContainerSet.Containers[1].Args,
		)
	}

	return WorkflowTemplates{
		GitHubCheckStartTemplate:    githubCheckStartTemplate,
		GiteaStatusStartTemplate:    giteaStatusStartTemplate,
		DockerBuildTemplate:         dockerBuildTemplate,
		ArgoCDGithubTemplate:        argoCDGithubTemplate,
		ArgoCDGiteaTemplate:         argoCDGiteaTemplate,
		GitHubPreviewEnvTemplate:    githubPreviewEnvTemplate,
		GiteaPreviewEnvTemplate:     giteaPreviewEnvTemplate,
		GitHubCreatePrTemplate:      githubCreatePrTemplate,
		GiteaCreatePrTemplate:       giteaCreatePrTemplate,
		GiteaCheckCompleteTemplate:  giteaCheckCompleteTemplate,
		GitHubCheckCompleteTemplate: githubCheckCompleteTemplate,

		CICDTemplate: workflowsv1.ClusterWorkflowTemplate{
			Kind:       workflows.ClusterWorkflowTemplateKind,
			APIVersion: workflows.APIVersion,
			Name:       "cicd-templates",
			Spec: workflowsv1.WorkflowSpec{
				Templates: []workflowsv1.Template{
					githubCheckStartTemplate,
					giteaStatusStartTemplate,
					dockerBuildTemplate,
					argoCDGithubTemplate,
					argoCDGiteaTemplate,
					githubPreviewEnvTemplate,
					giteaPreviewEnvTemplate,
					githubCreatePrTemplate,
					giteaCreatePrTemplate,
					githubCheckCompleteTemplate,
					giteaCheckCompleteTemplate,
				},
			},
		},
	}
}

func appendDockerBuildArgs(
	dockerBuildArgs []string,
	containerArgs *[]string,
) {
	for i := range dockerBuildArgs {
		*containerArgs = append(*containerArgs, "--build-arg", dockerBuildArgs[i])
	}
}
