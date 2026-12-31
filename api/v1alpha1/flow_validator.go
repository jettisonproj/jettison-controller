package v1alpha1

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
	"github.com/jettisonproj/jettison-controller/internal/gitutil"
)

const (
	// The name of the DAG task which is added to each workflow for the trigger.
	// Steps cannot use this name
	TriggerNodeName = "github-check-start"

	// The display node name of the DAG task Jettison UI uses.
	// Steps cannot use this name
	// See: https://github.com/jettisonproj/jettison-ui/blob/main/src/utils/workflowUtil.ts
	exitNodeName = "on-exit"
)

func (f Flow) validate(
	baseTrigger v1alpha1base.BaseTrigger,
	steps []v1alpha1base.BaseStep,
) (map[string]v1alpha1base.BaseStep, map[string][]string, error) {

	if *f.Spec.ActiveDeadlineSeconds <= 0 {
		return nil, nil, fmt.Errorf("activeDeadlineSeconds must be greater than 0 but got %d", *f.Spec.ActiveDeadlineSeconds)
	}

	if err := validateTriggerFields(baseTrigger); err != nil {
		return nil, nil, err
	}

	if len(steps) == 0 {
		return nil, nil, fmt.Errorf("steps cannot be empty")
	}

	stepsByName, err := validateStepFields(baseTrigger, steps)
	if err != nil {
		return nil, nil, err
	}

	reverseDepsByName := make(map[string][]string)
	for i := range steps {
		stepName := steps[i].GetStepName()
		dependsOn := steps[i].GetDependsOn()
		for j := range dependsOn {
			dep := dependsOn[j]
			if _, foundStepDependency := stepsByName[dep]; !foundStepDependency {
				return nil, nil, fmt.Errorf("did not find step dependency: %s", dep)
			}

			reverseDepsByName[dep] = append(reverseDepsByName[dep], stepName)
		}
	}

	if err := validateStepsCycle(steps, stepsByName); err != nil {
		return nil, nil, fmt.Errorf("detected cycle in steps: %w", err)
	}

	return stepsByName, reverseDepsByName, nil
}

func validateTriggerFields(baseTrigger v1alpha1base.BaseTrigger) error {
	switch trigger := baseTrigger.(type) {
	case *GitHubPullRequestTrigger:
		if len(trigger.PullRequestEvents) == 0 {
			return fmt.Errorf("GitHubPullRequestTrigger pullRequestEvents cannot be empty")
		}
		if err := gitutil.ValidateGithubRepoUrl(trigger.RepoUrl); err != nil {
			return fmt.Errorf("failed to validate github PR repo url: %w", err)
		}
	case *GitHubPushTrigger:
		if err := gitutil.ValidateGithubRepoUrl(trigger.RepoUrl); err != nil {
			return fmt.Errorf("failed to validate github push repo url: %w", err)
		}
	case *GiteaPullRequestTrigger:
		if len(trigger.PullRequestEvents) == 0 {
			return fmt.Errorf("GiteaPullRequestTrigger pullRequestEvents cannot be empty")
		}
		if err := gitutil.ValidateGiteaRepoUrl(trigger.RepoUrl); err != nil {
			return fmt.Errorf("failed to validate gitea PR repo url: %w", err)
		}
	case *GiteaPushTrigger:
		if err := gitutil.ValidateGiteaRepoUrl(trigger.RepoUrl); err != nil {
			return fmt.Errorf("failed to validate gitea push repo url: %w", err)
		}
	default:
		return fmt.Errorf("unknown trigger type: %T", trigger)
	}
	return nil
}

func validateStepFields(
	baseTrigger v1alpha1base.BaseTrigger,
	steps []v1alpha1base.BaseStep,
) (map[string]v1alpha1base.BaseStep, error) {
	stepsByName := make(map[string]v1alpha1base.BaseStep)
	for i := range steps {
		stepName := steps[i].GetStepName()
		if _, foundStepName := stepsByName[stepName]; foundStepName {
			return nil, fmt.Errorf("found duplicate step name: %s", stepName)
		}

		if stepName == TriggerNodeName {
			return nil, fmt.Errorf("step name %s reserved for the trigger", stepName)
		}
		if stepName == exitNodeName {
			return nil, fmt.Errorf("step name %s reserved for the exit node", stepName)
		}

		stepsByName[stepName] = steps[i]

		switch step := steps[i].(type) {
		case *DockerBuildStep:
			if *step.DockerfilePath == "" {
				return nil, fmt.Errorf("step has empty dockerfilePath: %s", stepName)
			}
			if isInvalidRelativePath(*step.DockerfilePath) {
				return nil, fmt.Errorf("invalid relative dockerfilePath for step %s: %s", stepName, *step.DockerfilePath)
			}
			if isInvalidRelativePath(*step.DockerContextDir) {
				return nil, fmt.Errorf("invalid relative dockerContextDir for step %s: %s", stepName, *step.DockerContextDir)
			}
			if len(step.Artifacts) > 0 {
				artifactKeys := make(map[string]bool, len(step.Artifacts))
				for j := range step.Artifacts {
					artifactKey := step.Artifacts[j].Key

					if artifactKeys[artifactKey] {
						return nil, fmt.Errorf("duplicate artifact key for step %s: %s", stepName, artifactKey)
					}
					artifactKeys[artifactKey] = true

					if artifactKey == "" {
						return nil, fmt.Errorf("empty artifact key for step %s: %s", stepName, artifactKey)
					}
					if isInvalidRelativePath(artifactKey) {
						return nil, fmt.Errorf("invalid relative artifact key for step %s: %s", stepName, artifactKey)
					}
					artifactPath := step.Artifacts[j].Path
					if artifactPath == "" {
						return nil, fmt.Errorf("empty artifact path for step %s: %s", stepName, artifactPath)
					}
					if !path.IsAbs(artifactPath) {
						return nil, fmt.Errorf("invalid non-absolute artifact path for step %s: %s", stepName, artifactPath)
					}
					if strings.Contains(artifactPath, "..") {
						return nil, fmt.Errorf("invalid artifact path for step %s: %s", stepName, artifactPath)
					}
				}
			}
		case *ArgoCDStep:
			if err := validateRepoUrlForTrigger(step.RepoUrl, baseTrigger); err != nil {
				return nil, fmt.Errorf("failed to validate argocd repo url: %w", err)
			}
			if step.RepoPath == "" {
				return nil, fmt.Errorf("step has empty repoPath: %s", stepName)
			}
			if isInvalidRelativePath(step.RepoPath) {
				return nil, fmt.Errorf("invalid relative repoPath for step %s: %s", stepName, step.RepoPath)
			}
		case *PreviewEnvStep:
			if err := validateRepoUrlForTrigger(step.RepoUrl, baseTrigger); err != nil {
				return nil, fmt.Errorf("failed to validate preview env repo url: %w", err)
			}
			if step.RepoPath == "" {
				return nil, fmt.Errorf("step has empty repoPath: %s", stepName)
			}
			if isInvalidRelativePath(step.RepoPath) {
				return nil, fmt.Errorf("invalid relative repoPath for step %s: %s", stepName, step.RepoPath)
			}
		case *GitHubCreatePrStep:
			if err := validateRepoUrlForTrigger(step.RepoUrl, baseTrigger); err != nil {
				return nil, fmt.Errorf("failed to validate create pr repo url: %w", err)
			}
			if len(step.FilePaths) == 0 {
				return nil, fmt.Errorf("empty file paths for step: %s", stepName)
			}
			for _, p := range step.FilePaths {
				if isInvalidRelativePath(p) {
					return nil, fmt.Errorf("invalid file path for step %s: %s", stepName, p)
				}
			}
		default:
			return nil, fmt.Errorf("unknown step type: %T", step)
		}
	}
	return stepsByName, nil
}

func validateRepoUrlForTrigger(repoUrl string, baseTrigger v1alpha1base.BaseTrigger) error {
	switch trigger := baseTrigger.(type) {
	case *GitHubPullRequestTrigger, *GitHubPushTrigger:
		if err := gitutil.ValidateGithubRepoUrl(repoUrl); err != nil {
			return fmt.Errorf("failed to validate github repo url: %w", err)
		}
		return nil
	case *GiteaPullRequestTrigger, *GiteaPushTrigger:
		if err := gitutil.ValidateGiteaRepoUrl(repoUrl); err != nil {
			return fmt.Errorf("failed to validate gitea repo url: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unknown trigger type: %T", trigger)
	}
}

func validateStepsCycle(
	steps []v1alpha1base.BaseStep,
	stepsByName map[string]v1alpha1base.BaseStep,
) error {
	visited := make(map[string]bool, len(steps))
	visiting := make(map[string]bool, len(steps))

	stepsToVisit := slices.Collect(maps.Keys(stepsByName))

	for len(stepsToVisit) > 0 {
		lastStepIndex := len(stepsToVisit) - 1
		stepToVisit := stepsToVisit[lastStepIndex]

		if visited[stepToVisit] {
			stepsToVisit = stepsToVisit[:lastStepIndex]
			continue
		}

		if visiting[stepToVisit] {
			visiting[stepToVisit] = false
			visited[stepToVisit] = true
			stepsToVisit = stepsToVisit[:lastStepIndex]
			continue
		}

		visiting[stepToVisit] = true

		for _, dep := range stepsByName[stepToVisit].GetDependsOn() {
			if visited[dep] {
				continue
			}

			if visiting[dep] {
				return fmt.Errorf("detected cycle in dep: %s", dep)
			}

			stepsToVisit = append(stepsToVisit, dep)
		}
	}

	return nil
}

func isInvalidRelativePath(p string) bool {
	return path.IsAbs(p) || strings.Contains(p, "..")
}
