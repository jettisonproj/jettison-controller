package giteasettings

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"os"
	"slices"
	"time"

	gitea "gitea.dev/sdk"
	ctrl "sigs.k8s.io/controller-runtime"
)

const (
	giteaBaseUrl    = "http://gitea.gitea:3000/"
	giteaWebhookUrl = "http://gitea-eventsource-svc.argo-events.svc.cluster.local:12000/push"
	giteaTimeout    = 30 * time.Second

	// The page size for listing the webhooks.
	// Gitea's default MAX_RESPONSE_ITEMS is 50
	webhooksPageSize = 50
)

var (
	log           = ctrl.Log.WithName("giteasettings")
	webhookEvents = []string{"push", "pull_request"}
)

type Client struct {
	client        *gitea.Client
	webhookConfig map[string]string
}

// The config.json of the gitea-key secret, with the bot user's credentials
type Config struct {
	Token         string `json:"token"`
	WebhookSecret string `json:"webhookSecret"`
	Username      string `json:"username"`
	Email         string `json:"email"`
}

func NewClientFromConfigFile(configPath string) (*Client, error) {
	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read the Gitea config: %w", err)
	}

	var config Config
	if err := json.Unmarshal(configBytes, &config, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("failed to parse the Gitea config %s: %w", configPath, err)
	}

	for key, value := range map[string]string{
		"token":         config.Token,
		"webhookSecret": config.WebhookSecret,
	} {
		if value == "" {
			return nil, fmt.Errorf(
				"the Gitea config is missing %s",
				key,
			)
		}
	}

	client, err := gitea.NewClient(
		giteaBaseUrl,
		gitea.SetToken(config.Token),
		gitea.SetHTTPClient(&http.Client{
			Timeout: giteaTimeout,
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create the Gitea client: %w", err)
	}

	return &Client{
		client: client,
		webhookConfig: map[string]string{
			"url":          giteaWebhookUrl,
			"content_type": "json",
			"secret":       config.WebhookSecret,
		},
	}, nil
}

// Ensures the repo has a webhook to the EventSource. For GitHub, argo-events takes care of this.
// However, the webhook management API in Gitea is not compatible with GitHub. See:
// https://github.com/argoproj/argo-events/issues/1431
func (c *Client) SyncGiteaSettingsForRepo(ctx context.Context, repoOrg string, repoName string) error {
	existingHook, err := c.findWebhook(ctx, repoOrg, repoName)
	if err != nil {
		return fmt.Errorf("failed to find webhooks for %s/%s: %w", repoOrg, repoName, err)
	}

	if existingHook == nil {
		log.Info("creating Gitea webhook", "repoOrg", repoOrg, "repoName", repoName, "url", giteaWebhookUrl)
		_, _, err := c.client.Hooks.CreateRepoHook(ctx, repoOrg, repoName, gitea.CreateHookOption{
			Type:         gitea.HookTypeGitea,
			Config:       c.webhookConfig,
			Events:       webhookEvents,
			Active:       true,
			BranchFilter: "*",
		})
		if err != nil {
			return fmt.Errorf("failed to create webhook for %s/%s: %w", repoOrg, repoName, err)
		}
		return nil
	}

	log.Info("updating Gitea webhook", "repoOrg", repoOrg, "repoName", repoName)
	active := true
	_, err = c.client.Hooks.EditRepoHook(ctx, repoOrg, repoName, existingHook.ID, gitea.EditHookOption{
		Config:       c.webhookConfig,
		Events:       webhookEvents,
		Active:       &active,
		BranchFilter: "*",
	})
	if err != nil {
		return fmt.Errorf("failed to update webhook for %s/%s: %w", repoOrg, repoName, err)
	}
	return nil
}

// Find the webhook for the repo. Returns nil if not found
func (c *Client) findWebhook(ctx context.Context, repoOrg string, repoName string) (*gitea.Hook, error) {
	listWebhooksOptions := gitea.ListHooksOptions{
		Page:     1,
		PageSize: webhooksPageSize,
	}
	for {
		webhooks, resp, err := c.client.Hooks.ListRepoHooks(
			ctx,
			repoOrg,
			repoName,
			listWebhooksOptions,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch webhooks for %s/%s: %w", repoOrg, repoName, err)
		}

		webhookIndex := slices.IndexFunc(webhooks, func(webhook *gitea.Hook) bool {
			return webhook.Config["url"] == giteaWebhookUrl
		})
		if webhookIndex != -1 {
			return webhooks[webhookIndex], nil
		}

		if resp.NextPage == 0 {
			return nil, nil
		}

		listWebhooksOptions.Page = resp.NextPage
	}
}
