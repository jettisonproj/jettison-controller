package webserver

import (
	"encoding/json/jsontext"
)

const (
	CONTAINER_LOG_MESSAGE_TYPE         = "containerLog"
	RESOURCE_SUBSCRIPTION_MESSAGE_TYPE = "resourceSubscription"
	SYNC_APPLICATION_MESSAGE_TYPE      = "syncApplication"
	RETRY_ROLLOUT_MESSAGE_TYPE         = "retryRollout"
)

type WebMessage struct {
	MessageType string         `json:"messageType"`
	MessageData jsontext.Value `json:"messageData"`
}

type ContainerLogMessageData struct {
	Namespace     string `json:"namespace"`
	PodName       string `json:"podName"`
	ContainerName string `json:"containerName"`
}

type SyncApplicationMessageData struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type RetryRolloutMessageData struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// The common interface for resource subscriptions.
// Can typically be casted to the concrete type
type BaseResourceSubscription interface {
	GetSubscriptionType() string
}

type BaseResourceSubscriptionFields struct {
	SubscriptionType string `json:"subscriptionType"`
}

func (s BaseResourceSubscriptionFields) GetSubscriptionType() string {
	return s.SubscriptionType
}

// Resource subscription for pods. The "name" here actually matches
// on the jettison-app label instead of the pod name
type PodResourceSubscription struct {
	BaseResourceSubscriptionFields

	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// Resource subscription for preview env pod resources
type PreviewEnvResourceSubscription struct {
	BaseResourceSubscriptionFields

	Namespace string `json:"namespace"`
	RepoUrl   string `json:"repoUrl"`
	RepoPath  string `json:"repoPath"`
}
