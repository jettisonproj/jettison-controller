package v1alpha1

import (
	"fmt"

	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
	"github.com/jettisonproj/jettison-controller/internal/gitutil"
)

func (f Flow) validate(baseTrigger v1alpha1base.BaseTrigger, steps []v1alpha1base.BaseStep) error {

	switch trigger := baseTrigger.(type) {
	case *GitHubPullRequestTrigger:
		if len(trigger.PullRequestEvents) == 0 {
			return fmt.Errorf("GitHubPullRequestTrigger pullRequestEvents cannot be empty")
		}
		if err := gitutil.ValidateGithubRepoUrl(trigger.RepoUrl); err != nil {
			return fmt.Errorf("failed to validate github PR repo url: %s", err)
		}
	case *GitHubPushTrigger:
		if err := gitutil.ValidateGithubRepoUrl(trigger.RepoUrl); err != nil {
			return fmt.Errorf("failed to validate github push repo url: %s", err)
		}
	case *GiteaPullRequestTrigger:
		if len(trigger.PullRequestEvents) == 0 {
			return fmt.Errorf("GiteaPullRequestTrigger pullRequestEvents cannot be empty")
		}
		if err := gitutil.ValidateGiteaRepoUrl(trigger.RepoUrl); err != nil {
			return fmt.Errorf("failed to validate gitea PR repo url: %s", err)
		}
	case *GiteaPushTrigger:
		if err := gitutil.ValidateGiteaRepoUrl(trigger.RepoUrl); err != nil {
			return fmt.Errorf("failed to validate gitea push repo url: %s", err)
		}
	default:
		return fmt.Errorf("unknown trigger type: %T", trigger)
	}

	if len(steps) == 0 {
		return fmt.Errorf("steps cannot be empty")
	}

	for i := range steps {
		switch step := steps[i].(type) {
		case *DockerBuildStep:
			continue
		case *ArgoCDStep:
			if err := validateRepoUrlForTrigger(step.RepoUrl, baseTrigger); err != nil {
				return fmt.Errorf("failed to validate argocd repo url: %s", err)
			}
		case *PreviewEnvStep:
			if err := validateRepoUrlForTrigger(step.RepoUrl, baseTrigger); err != nil {
				return fmt.Errorf("failed to validate preview env repo url: %s", err)
			}
		case *GitHubCreatePrStep:
			if err := validateRepoUrlForTrigger(step.RepoUrl, baseTrigger); err != nil {
				return fmt.Errorf("failed to validate create pr repo url: %s", err)
			}
		default:
			return fmt.Errorf("unknown step type: %T", step)
		}
	}

	return nil
}

func validateRepoUrlForTrigger(repoUrl string, baseTrigger v1alpha1base.BaseTrigger) error {
	switch trigger := baseTrigger.(type) {
	case *GitHubPullRequestTrigger, *GitHubPushTrigger:
		if err := gitutil.ValidateGithubRepoUrl(repoUrl); err != nil {
			return fmt.Errorf("failed to validate github repo url: %s", err)
		}
		return nil
	case *GiteaPullRequestTrigger, *GiteaPushTrigger:
		if err := gitutil.ValidateGiteaRepoUrl(repoUrl); err != nil {
			return fmt.Errorf("failed to validate gitea repo url: %s", err)
		}
		return nil
	default:
		return fmt.Errorf("unknown trigger type: %T", trigger)
	}
}
