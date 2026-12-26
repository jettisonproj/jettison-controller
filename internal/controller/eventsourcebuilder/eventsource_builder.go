package eventsourcebuilder

import (
	eventsv1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

const (
	eventSourceNamespace   = "argo-events"
	githubEventSourceName  = "github"
	giteaEventSourceName   = "gitea"
	EventSourceSectionName = "ghwebhook"
)

var (
	githubEventSourceSpec = eventsv1.GithubEventSource{
		// GitHub will send events to following port and endpoint
		Webhook: &eventsv1.WebhookContext{
			// Endpoint to listen to events on
			Endpoint: "/push",
			// HTTP request method to allow. In this case, only POST requests are accepted
			Method: "POST",
			// Port to run internal HTTP server on
			Port: "12000",
			// URL the event-source will use to register at Github.
			// This url must be reachable from outside the cluster.
			// The name for the service is in `<event-source-name>-eventsource-svc` format.
			// You will need to create an Ingress or Openshift Route for the event-source service so that it can be reached from GitHub.
			URL: "https://argo-github.osoriano.com",
		},
		// Type of events to listen to.
		// Following listens to everything, hence *
		// You can find more info on https://developer.github.com/v3/activity/events/types/
		Events: []string{"*"},
		// APIToken refers to K8s secret that stores the github api token
		// if apiToken is provided controller will create webhook on GitHub repo
		// +optional
		APIToken: &corev1.SecretKeySelector{
			// Name of the K8s secret that contains the access token
			Name: "github-access",
			// Key within the K8s secret whose corresponding value (must be base64 encoded) is access token
			Key: "token",
		},
		// WebhookSecret refers to K8s secret that stores the github hook secret
		// +optional
		WebhookSecret: &corev1.SecretKeySelector{
			// Name of the K8s secret that contains the hook secret
			Name: "github-access",
			// Key within the K8s secret whose corresponding value (must be base64 encoded) is hook secret
			Key: "secret",
		},
		// Type of the connection between event-source and Github.
		// You should set it to false to avoid man-in-the-middle and other attacks.
		Insecure: false,
		// Determines if notifications are sent when the webhook is triggered
		Active: true,
		// The media type used to serialize the payloads
		ContentType: "json",
		// Reposities that will be configured with webhooks
		// This is dynamically generated based on the existing flow repo urls
		Repositories: nil,
	}

	// For Gitea, the webhook url is resolved inside the cluster.
	// Note: Although Gitea webhook calls are compatible with GitHub, the
	// webhook management API is not. Instead the giteasettings package will configure
	// the webhooks. The APIToken is not set here to avoid configuring the webhooks
	// on GitHub
	giteaEventSourceSpec = eventsv1.GithubEventSource{
		// Gitea will send events to following port and endpoint
		Webhook: &eventsv1.WebhookContext{
			// Endpoint to listen to events on
			Endpoint: "/push",
			// HTTP request method to allow. In this case, only POST requests are accepted
			Method: "POST",
			// Port to run internal HTTP server on
			Port: "12000",
			// URL the event-source will use to register at Gitea.
			// This url must be reachable from inside the cluster.
			// The name for the service is in `<event-source-name>-eventsource-svc` format.
			URL: "http://gitea-eventsource-svc.argo-events.svc.cluster.local",
		},
		// Type of events to listen to.
		// Following listens to everything, hence *
		// You can find more info on https://developer.github.com/v3/activity/events/types/
		Events: []string{"*"},
		// WebhookSecret refers to K8s secret that stores the github hook secret
		// +optional
		WebhookSecret: &corev1.SecretKeySelector{
			// Name of the K8s secret that contains the hook secret
			Name: "gitea-key",
			// Key within the K8s secret whose corresponding value (must be base64 encoded) is hook secret
			Key: "webhookSecret",
		},
		// Type of the connection between event-source and Github.
		// You should set it to false to avoid man-in-the-middle and other attacks.
		Insecure: false,
		// Determines if notifications are sent when the webhook is triggered
		Active: true,
		// The media type used to serialize the payloads
		ContentType: "json",
		// Reposities that will be configured with webhooks
		// This is dynamically generated based on the existing flow repo urls
		Repositories: nil,
	}

	githubEventSource = eventsv1.EventSource{
		Kind:       eventsv1.EventSourceGroupVersionKind.Kind,
		APIVersion: eventsv1.SchemeGroupVersion.String(),
		Namespace:  eventSourceNamespace,
		Name:       githubEventSourceName,
		Spec: eventsv1.EventSourceSpec{
			Service: &eventsv1.Service{
				Ports: []corev1.ServicePort{
					{
						Name:       EventSourceSectionName,
						Port:       12000,
						TargetPort: intstr.FromInt(12000),
					},
				},
			},
			Github: map[string]eventsv1.GithubEventSource{
				EventSourceSectionName: githubEventSourceSpec,
			},
		},
	}

	giteaEventSource = eventsv1.EventSource{
		Kind:       eventsv1.EventSourceGroupVersionKind.Kind,
		APIVersion: eventsv1.SchemeGroupVersion.String(),
		Namespace:  eventSourceNamespace,
		Name:       giteaEventSourceName,
		Spec: eventsv1.EventSourceSpec{
			Service: &eventsv1.Service{
				Ports: []corev1.ServicePort{
					{
						Name:       EventSourceSectionName,
						Port:       12000,
						TargetPort: intstr.FromInt(12000),
					},
				},
			},
			Github: map[string]eventsv1.GithubEventSource{
				EventSourceSectionName: giteaEventSourceSpec,
			},
		},
	}
)

func BuildGithubEventSource(repoOrg string, repoName string) *eventsv1.EventSource {
	return &eventsv1.EventSource{
		TypeMeta:   githubEventSource.TypeMeta,
		ObjectMeta: githubEventSource.ObjectMeta,
		Spec:       getGithubEventSourceSpecWithRepos(repoOrg, repoName),
	}
}

func getGithubEventSourceSpecWithRepos(repoOrg string, repoName string) eventsv1.EventSourceSpec {
	githubEventSourceSpecWithRepos := githubEventSourceSpec
	githubEventSourceSpecWithRepos.Repositories = []eventsv1.OwnedRepositories{
		{
			Owner: repoOrg,
			Names: []string{repoName},
		},
	}

	eventSourceSpecWithRepos := githubEventSource.Spec
	eventSourceSpecWithRepos.Github = map[string]eventsv1.GithubEventSource{
		EventSourceSectionName: githubEventSourceSpecWithRepos,
	}

	return eventSourceSpecWithRepos
}

func BuildGiteaEventSource(repoOrg string, repoName string) *eventsv1.EventSource {
	return &eventsv1.EventSource{
		TypeMeta:   giteaEventSource.TypeMeta,
		ObjectMeta: giteaEventSource.ObjectMeta,
		Spec:       getGiteaEventSourceSpecWithRepos(repoOrg, repoName),
	}
}

func getGiteaEventSourceSpecWithRepos(repoOrg string, repoName string) eventsv1.EventSourceSpec {
	giteaEventSourceSpecWithRepos := giteaEventSourceSpec
	giteaEventSourceSpecWithRepos.Repositories = []eventsv1.OwnedRepositories{
		{
			Owner: repoOrg,
			Names: []string{repoName},
		},
	}

	eventSourceSpecWithRepos := githubEventSource.Spec
	eventSourceSpecWithRepos.Github = map[string]eventsv1.GithubEventSource{
		EventSourceSectionName: giteaEventSourceSpecWithRepos,
	}

	return eventSourceSpecWithRepos
}
