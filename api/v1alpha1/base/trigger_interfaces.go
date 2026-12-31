package base

// The common interface for triggers. Can typically be casted to the concrete type
// Ideally, this could be in the v1alpha1 package, but kubebuilder throws errors for interfaces
type BaseTrigger interface {
	// Optional name of the trigger for the flow
	// Defaults to the TriggerSource
	GetTriggerName() string
	// The type of trigger for the flow
	GetTriggerSource() string
	// The url of the repo.
	// GitHub example: https://github.com/jettisonproj/rollouts-demo.git
	// Gitea example: http://gitea.gitea:3000/jettisonproj/rollouts-demo.git
	GetRepoUrl() string
	// Apply defaults to the trigger. Usually happens when processing the triggers after parsing
	ApplyDefaults()
}
