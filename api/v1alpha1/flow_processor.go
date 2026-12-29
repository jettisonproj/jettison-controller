package v1alpha1

import (
	"fmt"

	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
)

// Preprocess the Flow (parse, apply defaults, validate)
func (f *Flow) PreProcessFlow() ([]v1alpha1base.BaseTrigger, []v1alpha1base.BaseStep, error) {
	flowTriggers, err := f.parseTriggers()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse flow triggers: %s", err)
	}

	flowSteps, err := f.parseSteps()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse flow steps: %s", err)
	}

	if err := f.applyDefaults(flowTriggers, flowSteps); err != nil {
		return nil, nil, fmt.Errorf("failed to apply defaults to Flow: %s", err)
	}

	if err := f.validate(flowTriggers, flowSteps); err != nil {
		return nil, nil, fmt.Errorf("failed to validate Flow: %s", err)
	}

	err = preProcessFlowSteps(flowSteps)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to preprocess flow steps: %s", err)
	}

	return flowTriggers, flowSteps, nil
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

	// Set the DockerfilePathDep for the steps
	// First, find the steps providing the DockerfilePathDep
	var stepsWithDockerfilePathDep []stepAndDockerfilePathDep
	for i := range steps {
		switch step := steps[i].(type) {
		case *DockerBuildTestPublishStep:
			stepName := step.GetStepName()
			dockerfilePathDep := *step.DockerfilePath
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
			return fmt.Errorf("detected cycle in step dependencies at %s", stepName)
		}
		visited[stepName] = true
		dockerfilePathDep := stepWithDockerfilePathDep.dockerfilePathDep
		step := stepsByName[stepName]
		switch step.(type) {
		case *DockerBuildTestPublishStep:
			return fmt.Errorf("DockerBuildTestPublishStep cannot depend on dockerfile path dep at %s", stepName)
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
