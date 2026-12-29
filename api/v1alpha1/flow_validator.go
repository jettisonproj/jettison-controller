package v1alpha1

import (
	"fmt"

	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
)

func (f Flow) validate(baseTrigger v1alpha1base.BaseTrigger, steps []v1alpha1base.BaseStep) error {

	switch trigger := baseTrigger.(type) {
	case *GitHubPullRequestTrigger:
		if len(trigger.PullRequestEvents) == 0 {
			return fmt.Errorf("GitHubPullRequestTrigger pullRequestEvents cannot be empty")
		}
	case *GitHubPushTrigger:
		// No additional validation needed
	case *GiteaPullRequestTrigger:
		if len(trigger.PullRequestEvents) == 0 {
			return fmt.Errorf("GiteaPullRequestTrigger pullRequestEvents cannot be empty")
		}
	case *GiteaPushTrigger:
		// No additional validation needed
	default:
		return fmt.Errorf("unknown trigger type: %T", trigger)
	}

	if len(steps) == 0 {
		return fmt.Errorf("steps cannot be empty")
	}

	return nil
}
