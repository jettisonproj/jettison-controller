package v1alpha1_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	v1alpha1 "github.com/jettisonproj/jettison-controller/api/v1alpha1"
	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
	"github.com/jettisonproj/jettison-controller/internal/testutil"
)

const (
	testdataDir = "../../testdata"
)

func TestFlowPR(t *testing.T) {
	testCases := []struct {
		flowFilePath                  string
		expectedFlowName              string
		expectedTriggerSource         string
		expectedRepoUrl               string
		expectedActiveDeadlineSeconds int64
		expectedPullRequestEvents     []string
		expectedDockerfilePath        string
		expectedDockerfileContextDir  string
		expectedVolumesLen            int
		expectedVolumeMountsLen       int
	}{
		{
			// For the minimal yaml, defaults are expected
			"github-pr-minimal.yaml",
			"github-pr",
			"GitHubPullRequest",
			"https://github.com/jettisonproj/rollouts-demo.git",
			900,
			[]string{"opened", "reopened", "synchronize"},
			"Dockerfile",
			"",
			0,
			0,
		},
		{
			// For the maximal yaml, overrides are expected
			"github-pr-maximal.yaml",
			"github-pr",
			"GitHubPullRequest",
			"https://github.com/jettisonproj/rollouts-demo.git",
			800,
			[]string{"opened"},
			"subdir/Dockerfile",
			"subdir",
			1,
			1,
		},
		{
			// For the minimal yaml, defaults are expected
			"gitea-pr-minimal.yaml",
			"gitea-pr",
			"GiteaPullRequest",
			"http://gitea.gitea:3000/jettisonproj/rollouts-demo.git",
			900,
			[]string{"opened", "reopened", "synchronized"},
			"Dockerfile",
			"",
			0,
			0,
		},
		{
			// For the maximal yaml, overrides are expected
			"gitea-pr-maximal.yaml",
			"gitea-pr",
			"GiteaPullRequest",
			"http://gitea.gitea:3000/jettisonproj/rollouts-demo.git",
			800,
			[]string{"opened"},
			"subdir/Dockerfile",
			"subdir",
			1,
			1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.flowFilePath, func(t *testing.T) {

			yamlFilePath := fmt.Sprintf("%s/%s", testdataDir, tc.flowFilePath)
			flow, err := testutil.ParseYaml[v1alpha1.Flow](yamlFilePath)
			require.Nilf(t, err, "failed to parse flow: %s", tc.flowFilePath)

			flowTriggers, flowSteps, err := flow.PreProcessFlow()
			require.Nil(t, err, "failed to process flow")

			require.Equal(t, "workflows.jettisonproj.io/v1alpha1", flow.TypeMeta.APIVersion)
			require.Equal(t, "Flow", flow.TypeMeta.Kind)
			require.Equal(t, tc.expectedFlowName, flow.ObjectMeta.Name)

			require.Equal(t, tc.expectedActiveDeadlineSeconds, *flow.Spec.ActiveDeadlineSeconds)

			require.Len(t, flowTriggers, 1)
			flowTrigger := flowTriggers[0]
			require.Equal(t, tc.expectedTriggerSource, flowTrigger.GetTriggerSource())

			require.Equal(t, tc.expectedRepoUrl, flowTrigger.GetRepoUrl())
			require.Equal(t, tc.expectedPullRequestEvents, getPullRequestEvents(t, flowTrigger))

			require.Len(t, flowSteps, 1)
			flowStep := flowSteps[0]
			require.Equal(t, "DockerBuildTest", flowStep.GetStepSource())
			require.Equal(t, "DockerBuildTest", flowStep.GetStepName())

			buildStep, ok := flowStep.(*v1alpha1.DockerBuildTestStep)
			require.Truef(t, ok, "failed to parse step as *DockerBuildTestStep: %T", flowStep)
			require.Equal(t, tc.expectedDockerfilePath, *buildStep.DockerfilePath)
			require.Equal(t, tc.expectedDockerfileContextDir, *buildStep.DockerContextDir)
			require.Equal(t, tc.expectedVolumesLen, len(buildStep.Volumes))
			require.Equal(t, tc.expectedVolumeMountsLen, len(buildStep.VolumeMounts))
		})
	}
}

func TestFlowPush(t *testing.T) {
	testCases := []struct {
		flowFilePath                  string
		expectedFlowName              string
		expectedTriggerSource         string
		expectedRepoUrl               string
		expectedDeployRepoUrl         string
		expectedActiveDeadlineSeconds int64
		expectedBaseRef               string
		expectedDockerfilePath        string
		expectedDockerfileContextDir  string
		expectedVolumesLen            int
		expectedVolumeMountsLen       int
	}{
		{
			// For the minimal yaml, defaults are expected
			"github-push-minimal.yaml",
			"github-push",
			"GitHubPush",
			"https://github.com/jettisonproj/rollouts-demo.git",
			"https://github.com/jettisonproj/rollouts-demo-argo-configs.git",
			3600,
			"main",
			"Dockerfile",
			"",
			0,
			0,
		},
		{
			// For the maximal yaml, overrides are expected
			"github-push-maximal.yaml",
			"github-push",
			"GitHubPush",
			"https://github.com/jettisonproj/rollouts-demo.git",
			"https://github.com/jettisonproj/rollouts-demo-argo-configs.git",
			7200,
			"master",
			"subdir/Dockerfile",
			"subdir",
			1,
			1,
		},
		{
			// For the minimal yaml, defaults are expected
			"gitea-push-minimal.yaml",
			"gitea-push",
			"GiteaPush",
			"http://gitea.gitea:3000/jettisonproj/rollouts-demo.git",
			"http://gitea.gitea:3000/jettisonproj/rollouts-demo-argo-configs.git",
			3600,
			"main",
			"Dockerfile",
			"",
			0,
			0,
		},
		{
			// For the maximal yaml, overrides are expected
			"gitea-push-maximal.yaml",
			"gitea-push",
			"GiteaPush",
			"http://gitea.gitea:3000/jettisonproj/rollouts-demo.git",
			"http://gitea.gitea:3000/jettisonproj/rollouts-demo-argo-configs.git",
			7200,
			"master",
			"subdir/Dockerfile",
			"subdir",
			1,
			1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.flowFilePath, func(t *testing.T) {

			yamlFilePath := fmt.Sprintf("%s/%s", testdataDir, tc.flowFilePath)
			flow, err := testutil.ParseYaml[v1alpha1.Flow](yamlFilePath)
			require.Nilf(t, err, "failed to parse flow: %s", tc.flowFilePath)

			flowTriggers, flowSteps, err := flow.PreProcessFlow()
			require.Nil(t, err, "failed to process flow")

			require.Equal(t, "workflows.jettisonproj.io/v1alpha1", flow.TypeMeta.APIVersion)
			require.Equal(t, "Flow", flow.TypeMeta.Kind)
			require.Equal(t, tc.expectedFlowName, flow.ObjectMeta.Name)

			require.Equal(t, tc.expectedActiveDeadlineSeconds, *flow.Spec.ActiveDeadlineSeconds)

			require.Len(t, flowTriggers, 1)
			flowTrigger := flowTriggers[0]
			require.Equal(t, tc.expectedFlowName, flowTrigger.GetTriggerName())
			require.Equal(t, tc.expectedTriggerSource, flowTrigger.GetTriggerSource())

			require.Equal(t, tc.expectedRepoUrl, flowTrigger.GetRepoUrl())
			require.Equal(t, tc.expectedBaseRef, getPushBaseRef(t, flowTrigger))

			require.Len(t, flowSteps, 4)

			// Step 0 - Build
			require.Equal(t, "docker-build-test-publish", flowSteps[0].GetStepName())
			require.Equal(t, "DockerBuildTestPublish", flowSteps[0].GetStepSource())
			require.Empty(t, flowSteps[0].GetDependsOn())

			buildStep, ok := flowSteps[0].(*v1alpha1.DockerBuildTestPublishStep)
			require.Truef(t, ok, "failed to parse step 0 as *DockerBuildTestPublishStep: %T", flowSteps[0])
			require.Equal(t, tc.expectedDockerfilePath, *buildStep.DockerfilePath)
			require.Equal(t, tc.expectedDockerfileContextDir, *buildStep.DockerContextDir)
			require.Equal(t, tc.expectedVolumesLen, len(buildStep.Volumes))
			require.Equal(t, tc.expectedVolumeMountsLen, len(buildStep.VolumeMounts))

			// Step 1 - Dev
			require.Equal(t, "deploy-to-dev", flowSteps[1].GetStepName())
			require.Equal(t, "ArgoCD", flowSteps[1].GetStepSource())
			require.Equal(t, []string{"docker-build-test-publish"}, flowSteps[1].GetDependsOn())

			devStep, ok := flowSteps[1].(*v1alpha1.ArgoCDStep)
			require.Truef(t, ok, "failed to parse step 1 as *ArgoCDStep: %T", flowSteps[1])
			require.Equal(t, tc.expectedDeployRepoUrl, devStep.RepoUrl)
			require.Equal(t, "dev", devStep.RepoPath)
			require.Equal(t, tc.expectedBaseRef, *devStep.BaseRef)

			// Step 2 - Staging
			require.Equal(t, "deploy-to-staging", flowSteps[2].GetStepName())
			require.Equal(t, "ArgoCD", flowSteps[2].GetStepSource())
			require.Equal(t, []string{"docker-build-test-publish"}, flowSteps[2].GetDependsOn())

			stagingStep, ok := flowSteps[2].(*v1alpha1.ArgoCDStep)
			require.Truef(t, ok, "failed to parse step 2 as *ArgoCDStep: %T", flowSteps[2])
			require.Equal(t, tc.expectedDeployRepoUrl, stagingStep.RepoUrl)
			require.Equal(t, "staging", stagingStep.RepoPath)
			require.Equal(t, tc.expectedBaseRef, *stagingStep.BaseRef)

			// Step 3 - Prod
			require.Equal(t, "deploy-to-prod", flowSteps[3].GetStepName())
			require.Equal(t, "ArgoCD", flowSteps[3].GetStepSource())
			require.Equal(t, []string{"deploy-to-staging"}, flowSteps[3].GetDependsOn())

			prodStep, ok := flowSteps[3].(*v1alpha1.ArgoCDStep)
			require.Truef(t, ok, "failed to parse step 3 as *ArgoCDStep: %T", flowSteps[3])
			require.Equal(t, tc.expectedDeployRepoUrl, prodStep.RepoUrl)
			require.Equal(t, "prod", prodStep.RepoPath)
			require.Equal(t, tc.expectedBaseRef, *prodStep.BaseRef)
		})
	}
}

func TestFlowCreatePR(t *testing.T) {
	testCases := []struct {
		flowFilePath          string
		expectedFlowName      string
		expectedTriggerName   string
		expectedTriggerSource string
		expectedRepoUrl       string
		expectedTargetRepoUrl string
	}{
		{
			"github-create-pr.yaml",
			"deploy-steps-github-push",
			"github-push",
			"GitHubPush",
			"https://github.com/jettisonproj/deploy-steps.git",
			"https://github.com/jettisonproj/jettison-controller.git",
		},
		{
			"gitea-create-pr.yaml",
			"deploy-steps-gitea-push",
			"gitea-push",
			"GiteaPush",
			"http://gitea.gitea:3000/jettisonproj/deploy-steps.git",
			"http://gitea.gitea:3000/jettisonproj/jettison-controller.git",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.flowFilePath, func(t *testing.T) {
			var expectedActiveDeadlineSeconds int64 = 3600
			expectedBaseRef := "main"
			expectedDockerfilePath := "argocd/Dockerfile"
			expectedDockerfileContextDir := "argocd"
			expectedVolumesLen := 0
			expectedVolumeMountsLen := 0

			yamlFilePath := fmt.Sprintf("%s/%s", testdataDir, tc.flowFilePath)
			flow, err := testutil.ParseYaml[v1alpha1.Flow](yamlFilePath)
			require.Nilf(t, err, "failed to parse flow: %s", tc.flowFilePath)

			flowTriggers, flowSteps, err := flow.PreProcessFlow()
			require.Nil(t, err, "failed to process flow")

			require.Equal(t, "workflows.jettisonproj.io/v1alpha1", flow.TypeMeta.APIVersion)
			require.Equal(t, "Flow", flow.TypeMeta.Kind)
			require.Equal(t, tc.expectedFlowName, flow.ObjectMeta.Name)

			require.Equal(t, expectedActiveDeadlineSeconds, *flow.Spec.ActiveDeadlineSeconds)

			require.Len(t, flowTriggers, 1)
			flowTrigger := flowTriggers[0]
			require.Equal(t, tc.expectedTriggerName, flowTrigger.GetTriggerName())
			require.Equal(t, tc.expectedTriggerSource, flowTrigger.GetTriggerSource())

			require.Equal(t, tc.expectedRepoUrl, flowTrigger.GetRepoUrl())
			require.Equal(t, expectedBaseRef, getPushBaseRef(t, flowTrigger))

			require.Len(t, flowSteps, 2)

			// Step 0 - Publish
			require.Equal(t, "deploy-step-argocd-publish", flowSteps[0].GetStepName())
			require.Equal(t, "DockerBuildTestPublish", flowSteps[0].GetStepSource())
			require.Empty(t, flowSteps[0].GetDependsOn())

			buildStep, ok := flowSteps[0].(*v1alpha1.DockerBuildTestPublishStep)
			require.Truef(t, ok, "failed to parse step 0 as *DockerBuildTestPublishStep: %T", flowSteps[0])
			require.Equal(t, expectedDockerfilePath, *buildStep.DockerfilePath)
			require.Equal(t, expectedDockerfileContextDir, *buildStep.DockerContextDir)
			require.Equal(t, expectedVolumesLen, len(buildStep.Volumes))
			require.Equal(t, expectedVolumeMountsLen, len(buildStep.VolumeMounts))

			// Step 1 - Create PR
			require.Equal(t, "deploy-step-argocd-bump", flowSteps[1].GetStepName())
			require.Equal(t, "GitHubCreatePR", flowSteps[1].GetStepSource())
			require.Equal(t, []string{"deploy-step-argocd-publish"}, flowSteps[1].GetDependsOn())

			createPrStep, ok := flowSteps[1].(*v1alpha1.GitHubCreatePrStep)
			require.Truef(t, ok, "failed to parse step 1 as *ArgoCDStep: %T", flowSteps[1])
			require.Equal(t, tc.expectedTargetRepoUrl, createPrStep.RepoUrl)
			require.Len(t, createPrStep.FilePaths, 2)
			require.Equal(t, "p1", createPrStep.FilePaths[0])
			require.Equal(t, "p2", createPrStep.FilePaths[1])
			require.Equal(t, expectedBaseRef, *createPrStep.BaseRef)
		})
	}
}

// Get the events for a PR trigger, failing if it is not parsed as a PR trigger type
func getPullRequestEvents(t *testing.T, flowTrigger v1alpha1base.BaseTrigger) []string {
	t.Helper()
	switch trigger := flowTrigger.(type) {
	case *v1alpha1.GitHubPullRequestTrigger:
		return trigger.PullRequestEvents
	case *v1alpha1.GiteaPullRequestTrigger:
		return trigger.PullRequestEvents
	default:
		require.Failf(t, "unexpected trigger type", "failed to parse type as PR trigger: %T", flowTrigger)
		return nil
	}
}

// Get the base ref for a push trigger, failing if it is not parsed as a push trigger type
func getPushBaseRef(t *testing.T, flowTrigger v1alpha1base.BaseTrigger) string {
	t.Helper()
	switch trigger := flowTrigger.(type) {
	case *v1alpha1.GitHubPushTrigger:
		return *trigger.BaseRef
	case *v1alpha1.GiteaPushTrigger:
		return *trigger.BaseRef
	default:
		require.Failf(t, "unexpected trigger type", "failed to parse type as push trigger: %T", flowTrigger)
		return ""
	}
}
