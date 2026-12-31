package v1alpha1

const (
	// The available trigger sources. Should be pascalcased
	gitHubPullRequestTriggerSource = "GitHubPullRequest"
	gitHubPushTriggerSource        = "GitHubPush"
	giteaPullRequestTriggerSource  = "GiteaPullRequest"
	giteaPushTriggerSource         = "GiteaPush"
)

var (
	triggerSources = []string{
		gitHubPullRequestTriggerSource,
		gitHubPushTriggerSource,
		giteaPullRequestTriggerSource,
		giteaPushTriggerSource,
	}
)

// The common json fields for triggers
// Satisfies the BaseTrigger interface
type BaseTriggerFields struct {
	// Optional name of the trigger for the flow
	// Defaults to the TriggerSource
	// +optional
	TriggerName *string `json:"triggerName,omitzero"`
	// The type of trigger for the flow
	TriggerSource string `json:"triggerSource"`
	// The url of the repo. Must be in canonical format, including the .git suffix,
	// GitHub example: https://github.com/jettisonproj/rollouts-demo.git
	// Gitea example: http://gitea.gitea:3000/jettisonproj/rollouts-demo.git
	RepoUrl string `json:"repoUrl"`
}

func (t BaseTriggerFields) GetTriggerName() string {
	return *t.TriggerName
}

func (t BaseTriggerFields) GetTriggerSource() string {
	return t.TriggerSource
}

func (t BaseTriggerFields) GetRepoUrl() string {
	return t.RepoUrl
}

func (t *BaseTriggerFields) ApplyDefaults() {
	if t.TriggerName == nil {
		t.TriggerName = new(t.TriggerSource)
	}
}

type GitHubPullRequestTrigger struct {
	BaseTriggerFields

	// Optional list of GitHub pull request event types that will trigger the PR workflow.
	// See https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
	// Defaults to [opened, reopened, synchronize]
	// +optional
	PullRequestEvents []string `json:"pullRequestEvents,omitzero"`
}

type GitHubPushTrigger struct {
	BaseTriggerFields

	// Optional base ref for the push event. This is typically the default
	// branch name such as "main" or "master"
	// Defaults to "main"
	// +optional
	BaseRef *string `json:"baseRef,omitzero"`
}

type GiteaPullRequestTrigger struct {
	BaseTriggerFields

	// Optional list of Gitea pull request event types that will trigger the PR workflow.
	// These are the "action" values of the Gitea pull_request webhook
	// Defaults to [opened, reopened, synchronized]. This is slightly different from the GitHub default
	// +optional
	PullRequestEvents []string `json:"pullRequestEvents,omitzero"`
}

type GiteaPushTrigger struct {
	BaseTriggerFields

	// Optional base ref for the push event. This is typically the default
	// branch name such as "main" or "master"
	// Defaults to "main"
	// +optional
	BaseRef *string `json:"baseRef,omitzero"`
}
