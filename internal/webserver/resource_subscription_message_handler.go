package webserver

import (
	"fmt"
)

const (
	POD_SUBSCRIPTION_TYPE  = "pod"
	JETTISON_APP_INDEX_KEY = "metadata.labels.jettison-app"
	JETTISON_APP_LABEL_KEY = "jettison-app"
)

func (s *FlowWatcher) handleResourceSubscriptionMessage(
	conn *WebConn,
	resourceSubscription ResourceSubscription,
) {
	conn.log.Info(
		"got resource subscription message",
		"subscriptionType", resourceSubscription.SubscriptionType,
		"namespace", resourceSubscription.Namespace,
		"name", resourceSubscription.Name,
	)

	if resourceSubscription.SubscriptionType != POD_SUBSCRIPTION_TYPE {
		err := fmt.Errorf("unexpected subscription type %s", resourceSubscription.SubscriptionType)
		s.sendWebErrorAndClose(
			conn,
			err,
			resourceSubscription.Namespace,
			resourceSubscription.Name,
			webErrorKind,
			"subscription type error",
		)
		return
	}

	s.subscribe <- WebConnResourceSubscription{
		conn,
		resourceSubscription,
	}
}
