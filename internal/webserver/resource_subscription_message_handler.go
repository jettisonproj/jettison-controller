package webserver

import (
	"fmt"
	"regexp"
	"strings"

	corev1 "k8s.io/api/core/v1"
)

const (
	POD_SUBSCRIPTION_TYPE         = "pod"
	PREVIEW_ENV_SUBSCRIPTION_TYPE = "previewenv"

	JETTISON_APP_INDEX_KEY = "metadata.labels.jettison-app"
	JETTISON_APP_LABEL_KEY = "jettison-app"

	PREVIEW_ENV_INDEX_KEY           = "metadata.labels.preview-env-deploy-repo"
	PREVIEW_ENV_REPO_URL_LABEL_KEY  = "jettison.io/preview-env-deploy-repo-url"
	PREVIEW_ENV_REPO_PATH_LABEL_KEY = "jettison.io/preview-env-deploy-repo-path"

	maxLabelValueLength = 63
)

var (
	repoUrlSchemeOrSuffix  = regexp.MustCompile(`^https?://|\.git$`)
	invalidLabelValueChars = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)
)

func (s *FlowWatcher) handleResourceSubscriptionMessage(
	conn *WebConn,
	resourceSubscription BaseResourceSubscription,
) {
	conn.log.Info(
		"got resource subscription message",
		"subscriptionType", resourceSubscription.GetSubscriptionType(),
	)

	s.subscribe <- WebConnResourceSubscription{
		conn,
		resourceSubscription,
	}
}

func GetPreviewEnvIndexValue(
	previewEnvRepoUrlLabel string,
	previewEnvRepoPathLabel string,
) string {
	// The repo url and repo path are joined with a slash, which cannot occur in a label value
	return fmt.Sprintf(
		"%s/%s",
		previewEnvRepoUrlLabel,
		previewEnvRepoPathLabel,
	)
}

// Remove the http(s) scheme and the .git suffix, and substitute the characters which are
// not allowed in k8s label values. For example,
// https://github.com/org/repo.git becomes github.com_org_repo
//
// This must be kept in sync with to_label_value in the preview-env deploy step.
// Values that are already converted are unchanged
func toLabelValue(value string) (string, error) {
	labelValue := repoUrlSchemeOrSuffix.ReplaceAllString(value, "")
	labelValue = invalidLabelValueChars.ReplaceAllString(labelValue, "_")
	// Label values must start and end with an alphanumeric character
	labelValue = strings.Trim(labelValue, "_.-")
	if labelValue == "" {
		return "", fmt.Errorf("label value is empty for: %q", value)
	}
	if len(labelValue) > maxLabelValueLength {
		return "", fmt.Errorf("label value exceeds %d characters: %s", maxLabelValueLength, labelValue)
	}
	return labelValue, nil
}

func hasResourceSubscriptionLabels(pod *corev1.Pod) bool {
	return pod.Labels[JETTISON_APP_LABEL_KEY] == "" && (pod.Labels[PREVIEW_ENV_REPO_URL_LABEL_KEY] == "" || pod.Labels[PREVIEW_ENV_REPO_PATH_LABEL_KEY] == "")
}
