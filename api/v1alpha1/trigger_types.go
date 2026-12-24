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
	// The name of trigger for the flow. This can be a description
	TriggerName string `json:"triggerName"`
	// The type of trigger for the flow
	TriggerSource string `json:"triggerSource"`
}

func (t BaseTriggerFields) GetTriggerName() string {
	return t.TriggerName
}

func (t BaseTriggerFields) GetTriggerSource() string {
	return t.TriggerSource
}

type GitHubPullRequestTrigger struct {
	BaseTriggerFields

	// The url of the GitHub repo. For example: https://github.com/jettisonproj/rollouts-demo.git
	RepoUrl string `json:"repoUrl"`
	// Optional list of GitHub pull request event types that will trigger the PR workflow.
	// See https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
	// Defaults to [opened, reopened, synchronize]
	// +optional
	PullRequestEvents []string `json:"pullRequestEvents,omitzero"`
}

type GitHubPushTrigger struct {
	BaseTriggerFields

	// The url of the GitHub repo. For example: https://github.com/jettisonproj/rollouts-demo.git
	RepoUrl string `json:"repoUrl"`
	// Optional base ref for the push event. This is typically the default
	// branch name such as "main" or "master"
	// Defaults to "main"
	// +optional
	BaseRef *string `json:"baseRef,omitzero"`
}

type GiteaPullRequestTrigger struct {
	BaseTriggerFields

	// The url of the Gitea repo. For example: todo
	RepoUrl string `json:"repoUrl"`
	// Optional list of Gitea pull request event types that will trigger the PR workflow.
	// These are the "action" values of the Gitea pull_request webhook
	// Defaults to [opened, reopened, synchronized]. This is slightly different from the GitHub default
	// +optional
	PullRequestEvents []string `json:"pullRequestEvents,omitzero"`
}

type GiteaPushTrigger struct {
	BaseTriggerFields

	// The url of Gitea GitHub repo. For example: todo
	RepoUrl string `json:"repoUrl"`
	// Optional base ref for the push event. This is typically the default
	// branch name such as "main" or "master"
	// Defaults to "main"
	// +optional
	BaseRef *string `json:"baseRef,omitzero"`
}
