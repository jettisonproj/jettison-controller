package base

// The common interface for steps. Can typically be casted to the concrete type
// Ideally, this could be in the v1alpha1 package, but kubebuilder throws errors for interfaces
type BaseStep interface {
	// Optional name of step for the flow. Can be a description
	// Defaults to the StepSource
	GetStepName() string
	// The type of step for the flow
	GetStepSource() string
	// The names of steps which this step depends on
	GetDependsOn() []string
	// Apply defauts to the step. Usually happens when processing the step after parsing
	ApplyDefaults()
	// If this step depends on a step which provides a DockerfilePathDep,
	// then this will be set after the step is processed. See:
	// https://github.com/jettisonproj/jettison-controller/blob/main/api/v1alpha1/flow_processor.go
	GetDockerfilePathDep() string
	// Set the DockerfilePathDep. This can happen when the step is processed. See:
	// https://github.com/jettisonproj/jettison-controller/blob/main/api/v1alpha1/flow_processor.go
	SetDockerfilePathDep(string)
	// If another step depends on this one (or one of this step's dependencies)
	// to push an image, then this will be set to true after the step is processed. See:
	// https://github.com/jettisonproj/jettison-controller/blob/main/api/v1alpha1/flow_processor.go
	GetPushImage() bool
	// Set the PushImage. This can happen when the step is processed. See:
	// https://github.com/jettisonproj/jettison-controller/blob/main/api/v1alpha1/flow_processor.go
	SetPushImage(bool)
}
