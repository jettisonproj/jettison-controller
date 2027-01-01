package webserver

const (
	POD_SUBSCRIPTION_TYPE  = "pod"
	JETTISON_APP_INDEX_KEY = "metadata.labels.jettison-app"
	JETTISON_APP_LABEL_KEY = "jettison-app"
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
