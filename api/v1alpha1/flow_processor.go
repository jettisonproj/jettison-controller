package v1alpha1

import (
	"fmt"

	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
)

// Preprocess the Flow (parse, apply defaults, validate)
func (f *Flow) PreProcessFlow() (v1alpha1base.BaseTrigger, []v1alpha1base.BaseStep, error) {
	flowTrigger, err := f.parseTrigger()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse flow trigger: %s", err)
	}

	flowSteps, err := f.parseSteps()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse flow steps: %s", err)
	}

	if err := f.applyDefaults(flowTrigger, flowSteps); err != nil {
		return nil, nil, fmt.Errorf("failed to apply defaults to Flow: %s", err)
	}

	if err := f.validate(flowTrigger, flowSteps); err != nil {
		return nil, nil, fmt.Errorf("failed to validate Flow: %s", err)
	}

	err = preProcessFlowSteps(flowSteps)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to preprocess flow steps: %s", err)
	}

	return flowTrigger, flowSteps, nil
}

func preProcessFlowSteps(steps []v1alpha1base.BaseStep) error {
	// Create helper maps: stepsByName, reverseDepsByName
	stepsByName := make(map[string]v1alpha1base.BaseStep)
	reverseDepsByName := make(map[string][]string)
	for i := range steps {
		stepName := steps[i].GetStepName()
		stepsByName[stepName] = steps[i]

		dependsOn := steps[i].GetDependsOn()
		for j := range dependsOn {
			dep := dependsOn[j]
			reverseDepsByName[dep] = append(reverseDepsByName[dep], stepName)
		}
	}

	err := propagateDockerfilePathDep(
		stepsByName,
		reverseDepsByName,
		steps,
	)
	if err != nil {
		return fmt.Errorf("failed while propagating DockerfilePathDep: %s", err)
	}

	err = propagatePushImage(
		stepsByName,
		steps,
	)
	if err != nil {
		return fmt.Errorf("failed while propagating PushImage: %s", err)
	}
	return nil
}

// Set the DockerfilePathDep for the steps
func propagateDockerfilePathDep(
	stepsByName map[string]v1alpha1base.BaseStep,
	reverseDepsByName map[string][]string,
	steps []v1alpha1base.BaseStep,
) error {
	// First, find the steps providing the DockerfilePathDep
	var stepsWithDockerfilePathDep []stepAndDockerfilePathDep
	for i := range steps {
		switch step := steps[i].(type) {
		case *DockerBuildStep:
			stepName := step.GetStepName()
			dockerfilePathDep := *step.DockerfilePath
			step.SetDockerfilePathDep(dockerfilePathDep)
			reverseDeps := reverseDepsByName[stepName]
			for j := range reverseDeps {
				reverseDep := reverseDeps[j]
				stepsWithDockerfilePathDep = append(
					stepsWithDockerfilePathDep,
					stepAndDockerfilePathDep{
						stepName:          reverseDep,
						dockerfilePathDep: dockerfilePathDep,
					},
				)
			}
		}
	}

	// Then, propagate the DockerfilePathDep to the steps
	visited := make(map[string]bool)
	for len(stepsWithDockerfilePathDep) > 0 {
		stepWithDockerfilePathDep := stepsWithDockerfilePathDep[0]
		stepsWithDockerfilePathDep = stepsWithDockerfilePathDep[1:]

		stepName := stepWithDockerfilePathDep.stepName
		if visited[stepName] {
			return fmt.Errorf("detected cycle for DockerfilePathDep in step dependencies at %s", stepName)
		}
		visited[stepName] = true
		dockerfilePathDep := stepWithDockerfilePathDep.dockerfilePathDep
		step := stepsByName[stepName]
		switch step.(type) {
		case *DockerBuildStep:
			return fmt.Errorf("DockerBuildStep cannot depend on dockerfile path dep at %s", stepName)
		default:
			if step.GetDockerfilePathDep() != "" {
				return fmt.Errorf("detected conflict for dockerfile path dep at %s", stepName)
			}
			step.SetDockerfilePathDep(dockerfilePathDep)
			reverseDeps := reverseDepsByName[stepName]
			for j := range reverseDeps {
				reverseDep := reverseDeps[j]
				stepsWithDockerfilePathDep = append(
					stepsWithDockerfilePathDep,
					stepAndDockerfilePathDep{
						stepName:          reverseDep,
						dockerfilePathDep: dockerfilePathDep,
					},
				)
			}
		}
	}

	return nil
}

type stepAndDockerfilePathDep struct {
	stepName          string
	dockerfilePathDep string
}

// Set the PushImage for the steps
func propagatePushImage(
	stepsByName map[string]v1alpha1base.BaseStep,
	steps []v1alpha1base.BaseStep,
) error {
	// First, find the steps providing the PushImage
	var stepsWithPushImage []string
	for i := range steps {
		switch step := steps[i].(type) {
		case *ArgoCDStep, *GitHubCreatePrStep:
			deps := step.GetDependsOn()
			for j := range deps {
				dep := deps[j]
				stepsWithPushImage = append(
					stepsWithPushImage,
					dep,
				)
			}
		}
	}

	// Then, propagate the PushImage to the steps
	visited := make(map[string]bool)
	for len(stepsWithPushImage) > 0 {
		stepWithPushImage := stepsWithPushImage[0]
		stepsWithPushImage = stepsWithPushImage[1:]

		if visited[stepWithPushImage] {
			// steps that require an image may depend on each other (e.g. prod depends on staging)
			// skip an already visited step for this reason
			continue
		}
		visited[stepWithPushImage] = true

		step := stepsByName[stepWithPushImage]
		if step.GetPushImage() {
			return fmt.Errorf("detected conflict for push image at %s", stepWithPushImage)
		}
		step.SetPushImage(true)
		deps := step.GetDependsOn()
		for j := range deps {
			dep := deps[j]
			stepsWithPushImage = append(
				stepsWithPushImage,
				dep,
			)
		}
	}

	return nil
}
