package sensorbuilder

import (
	"fmt"
	"regexp"

	eventsv1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	v1alpha1 "github.com/jettisonproj/jettison-controller/api/v1alpha1"
	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
)

// The Flow trigger translates to Sensor event dependencies
func getSensorDependencies(flowTrigger v1alpha1base.BaseTrigger) ([]eventsv1.EventDependency, error) {
	var sensorDependencies []eventsv1.EventDependency
	switch trigger := flowTrigger.(type) {
	case *v1alpha1.GitHubPullRequestTrigger:
		repoUrlQuoted := quoteExactMeta(trigger.RepoUrl)
		sensorDependency := eventsv1.EventDependency{
			Name:            "github-event-dep",
			EventSourceName: "github",
			EventName:       "ghwebhook",
			Filters: &eventsv1.EventDependencyFilter{
				Data: []eventsv1.DataFilter{
					{
						Path:  "headers.X-Github-Event.0",
						Type:  eventsv1.JSONTypeString,
						Value: []string{"^pull_request$"},
					},
					{
						Path:  "body.action",
						Type:  eventsv1.JSONTypeString,
						Value: quoteExactMetaAll(trigger.PullRequestEvents),
					},
					{
						Path:  "body.pull_request.state",
						Type:  eventsv1.JSONTypeString,
						Value: []string{"^open$"},
					},
					{
						Path:  "body.repository.clone_url",
						Type:  eventsv1.JSONTypeString,
						Value: []string{repoUrlQuoted},
					},
					{
						Path:  "body.pull_request.base.repo.clone_url",
						Type:  eventsv1.JSONTypeString,
						Value: []string{repoUrlQuoted},
					},
					{
						Path:  "body.pull_request.head.repo.clone_url",
						Type:  eventsv1.JSONTypeString,
						Value: []string{repoUrlQuoted},
					},
				},
			},
		}
		sensorDependencies = append(sensorDependencies, sensorDependency)
	case *v1alpha1.GitHubPushTrigger:
		sensorDependency := eventsv1.EventDependency{
			Name:            "github-event-dep",
			EventSourceName: "github",
			EventName:       "ghwebhook",
			Filters: &eventsv1.EventDependencyFilter{
				Data: []eventsv1.DataFilter{
					{
						Path:  "headers.X-Github-Event.0",
						Type:  eventsv1.JSONTypeString,
						Value: []string{"^push$"},
					},
					{
						Path:  "body.ref",
						Type:  eventsv1.JSONTypeString,
						Value: []string{quoteExactMeta(fmt.Sprintf("refs/heads/%s", *trigger.BaseRef))},
					},
					{
						Path:  "body.repository.clone_url",
						Type:  eventsv1.JSONTypeString,
						Value: []string{quoteExactMeta(trigger.RepoUrl)},
					},
				},
			},
		}
		sensorDependencies = append(sensorDependencies, sensorDependency)
	case *v1alpha1.GiteaPullRequestTrigger:
		repoUrlQuoted := quoteExactMeta(trigger.RepoUrl)
		sensorDependency := eventsv1.EventDependency{
			Name:            "gitea-event-dep",
			EventSourceName: "gitea",
			EventName:       "ghwebhook",
			Filters: &eventsv1.EventDependencyFilter{
				Data: []eventsv1.DataFilter{
					{
						Path:  "headers.X-Github-Event.0",
						Type:  eventsv1.JSONTypeString,
						Value: []string{"^pull_request$"},
					},
					{
						Path:  "body.action",
						Type:  eventsv1.JSONTypeString,
						Value: quoteExactMetaAll(trigger.PullRequestEvents),
					},
					{
						Path:  "body.pull_request.state",
						Type:  eventsv1.JSONTypeString,
						Value: []string{"^open$"},
					},
					{
						Path:  "body.repository.clone_url",
						Type:  eventsv1.JSONTypeString,
						Value: []string{repoUrlQuoted},
					},
					{
						Path:  "body.pull_request.base.repo.clone_url",
						Type:  eventsv1.JSONTypeString,
						Value: []string{repoUrlQuoted},
					},
					{
						Path:  "body.pull_request.head.repo.clone_url",
						Type:  eventsv1.JSONTypeString,
						Value: []string{repoUrlQuoted},
					},
				},
			},
		}
		sensorDependencies = append(sensorDependencies, sensorDependency)
	case *v1alpha1.GiteaPushTrigger:
		sensorDependency := eventsv1.EventDependency{
			Name:            "gitea-event-dep",
			EventSourceName: "gitea",
			EventName:       "ghwebhook",
			Filters: &eventsv1.EventDependencyFilter{
				Data: []eventsv1.DataFilter{
					{
						Path:  "headers.X-Github-Event.0",
						Type:  eventsv1.JSONTypeString,
						Value: []string{"^push$"},
					},
					{
						Path:  "body.ref",
						Type:  eventsv1.JSONTypeString,
						Value: []string{quoteExactMeta(fmt.Sprintf("refs/heads/%s", *trigger.BaseRef))},
					},
					{
						Path:  "body.repository.clone_url",
						Type:  eventsv1.JSONTypeString,
						Value: []string{quoteExactMeta(trigger.RepoUrl)},
					},
				},
			},
		}
		sensorDependencies = append(sensorDependencies, sensorDependency)
	default:
		return nil, fmt.Errorf("unknown trigger type: %T", trigger)
	}
	return sensorDependencies, nil
}

func quoteExactMeta(s string) string {
	return fmt.Sprintf("^%s$", regexp.QuoteMeta(s))
}

func quoteExactMetaAll(unquoted []string) []string {
	quoted := make([]string, len(unquoted))
	for i := range unquoted {
		quoted[i] = quoteExactMeta(unquoted[i])
	}
	return quoted
}
