package v1alpha1

import (
	"encoding/json/v2"
	"fmt"
	"strings"

	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
)

// Parse the trigger to the concrete Trigger type from this package.
// Currently, only 1 trigger is supported.
func (f Flow) parseTrigger() (v1alpha1base.BaseTrigger, error) {
	numTriggers := len(f.Spec.Triggers)
	if numTriggers != 1 {
		return nil, fmt.Errorf("expected 1 flow trigger but got %d", numTriggers)
	}
	rawTrigger := f.Spec.Triggers[0]

	baseTrigger := BaseTriggerFields{}
	if err := json.Unmarshal(rawTrigger.Value, &baseTrigger); err != nil {
		return nil, fmt.Errorf("failed to parse base trigger: %w", err)
	}

	switch baseTrigger.TriggerSource {
	case gitHubPullRequestTriggerSource:
		gitHubPullRequestTrigger := GitHubPullRequestTrigger{}
		if err := json.Unmarshal(rawTrigger.Value, &gitHubPullRequestTrigger, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("failed to parse GitHubPullRequestTrigger: %w", err)
		}
		return &gitHubPullRequestTrigger, nil
	case gitHubPushTriggerSource:
		gitHubPushTrigger := GitHubPushTrigger{}
		if err := json.Unmarshal(rawTrigger.Value, &gitHubPushTrigger, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("failed to parse GitHubPushTrigger: %w", err)
		}
		return &gitHubPushTrigger, nil
	case giteaPullRequestTriggerSource:
		giteaPullRequestTrigger := GiteaPullRequestTrigger{}
		if err := json.Unmarshal(rawTrigger.Value, &giteaPullRequestTrigger, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("failed to parse GiteaPullRequestTrigger: %w", err)
		}
		return &giteaPullRequestTrigger, nil
	case giteaPushTriggerSource:
		giteaPushTrigger := GiteaPushTrigger{}
		if err := json.Unmarshal(rawTrigger.Value, &giteaPushTrigger, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("failed to parse GiteaPushTrigger: %w", err)
		}
		return &giteaPushTrigger, nil
	default:
		return nil, fmt.Errorf("unknown triggerSource: %s should be one of: %s", baseTrigger.TriggerSource, strings.Join(triggerSources, ", "))
	}
}

// Parse the steps to concrete Step types from this package
func (f Flow) parseSteps() ([]v1alpha1base.BaseStep, error) {
	steps := make([]v1alpha1base.BaseStep, len(f.Spec.Steps))
	for i := range f.Spec.Steps {
		step, err := parseStep(f.Spec.Steps[i])
		if err != nil {
			return steps, err
		}
		steps[i] = step
	}
	return steps, nil
}

func parseStep(rawStep Value) (v1alpha1base.BaseStep, error) {
	baseStep := BaseStepFields{}
	if err := json.Unmarshal(rawStep.Value, &baseStep); err != nil {
		return nil, fmt.Errorf("failed to parse base step: %w", err)
	}

	switch baseStep.StepSource {
	case dockerBuildStepSource:
		dockerBuildStep := DockerBuildStep{}
		if err := json.Unmarshal(rawStep.Value, &dockerBuildStep, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("failed to parse DockerBuildStep: %w", err)
		}
		return &dockerBuildStep, nil
	case argoCDStepSource:
		argoCDStep := ArgoCDStep{}
		if err := json.Unmarshal(rawStep.Value, &argoCDStep, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("failed to parse ArgoCDStep: %w", err)
		}
		return &argoCDStep, nil
	case previewEnvStepSource:
		previewEnvStep := PreviewEnvStep{}
		if err := json.Unmarshal(rawStep.Value, &previewEnvStep, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("failed to parse PreviewEnvStep: %w", err)
		}
		return &previewEnvStep, nil
	case gitHubCreatePrStepSource:
		gitHubCreatePrStep := GitHubCreatePrStep{}
		if err := json.Unmarshal(rawStep.Value, &gitHubCreatePrStep, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("failed to parse GitHubCreatePrStep: %w", err)
		}
		return &gitHubCreatePrStep, nil
	default:
		return nil, fmt.Errorf("unknown stepSource: %s should be one of: %s", baseStep.StepSource, strings.Join(stepSources, ", "))
	}
}
