package webserver

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	cdv1 "github.com/argoproj/argo-cd/v3/pkg/apis/application/v1alpha1"
	rolloutsv1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	workflowsv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	"github.com/gorilla/websocket"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	toolscache "k8s.io/client-go/tools/cache"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlcache "sigs.k8s.io/controller-runtime/pkg/cache"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"

	v1alpha1 "github.com/jettisonproj/jettison-controller/api/v1alpha1"
	"github.com/jettisonproj/jettison-controller/internal/webserver/argosync"
)

const (
	wsWriteTimeout = 10 * time.Second
	wsCloseTimeout = time.Second
	wsReadLimit    = 4096
)

var (
	setupLog = ctrl.Log.WithName("setupwebserver")
)

// FlowWatcher watches Flow and related objects
type FlowWatcher struct {
	// Initial resources are fetched from the ctrlclient and sent to the connecting websocket
	client ctrlclient.Client

	// Updates to resources are fetched from the ctrlcache and sent to the connected websocket
	cache ctrlcache.Cache

	// Scheme to retrieve additional schema details
	scheme *runtime.Scheme

	// Sends notifications to the websockets
	notifyAll chan any

	// Registers a websocket
	register chan *WebConn

	// Unregisters a websocket
	unregister chan *WebConn

	// Keeps track of registered websockets
	conns map[*WebConn]bool

	// Registers a websocket subscription
	subscribe chan WebConnResourceSubscription

	// Keep track of subscriptions requested by websockets
	connSubscriptions map[BaseResourceSubscription]map[*WebConn]bool

	// Sends notification to subscribers
	notifySubscriptions chan any

	// MySQL workflows are sent as initial resources
	mysqlWorkflows []workflowsv1.Workflow

	// Separate client is needed for pod logs
	// See https://github.com/kubernetes-sigs/controller-runtime/issues/452
	kubeClient *corev1client.CoreV1Client

	// The pod namespace in which this controller is running
	controllerPodNamespace string

	// The pod name of this instance of the controller
	controllerPodName string

	// Client for performing ArgoCD application syncs
	syncClient *argosync.SyncClient
}

// Struct containing the data for a websocket to subscribe to resources
type WebConnResourceSubscription struct {
	conn                 *WebConn
	resourceSubscription BaseResourceSubscription
}

func (s *FlowWatcher) run() {
	for {

		setupLog.Info("start read loop iteration")

		select {
		case conn := <-s.register:
			s.registerConn(conn)
		case conn := <-s.unregister:
			s.unregisterConn(conn)
		case webConnResourceSubscription := <-s.subscribe:
			s.registerResourceSubscription(webConnResourceSubscription)
		case message := <-s.notifyAll:
			for conn := range s.conns {
				if !conn.isAuxWs {
					s.sendConn(conn, message)
				}
			}
		case message := <-s.notifySubscriptions:
			s.notifyResourceSubscriptions(message)
		}

		setupLog.Info("end read loop iteration")
	}
}

// Register the connection
// This is only expected to be called once per connection
func (s *FlowWatcher) registerConn(conn *WebConn) {
	conn.log.Info("registering connection")

	go s.writeConn(conn)

	if conn.isAuxWs {
		conn.log.Info("aux ws: skip sending initial resources")
	} else {
		var wg sync.WaitGroup

		// Send the initial resources concurrently
		conn.log.Info("sending initial resources")
		wg.Add(1)
		go s.sendInitialFlows(conn, &wg)

		wg.Add(1)
		go s.sendInitialApplications(conn, &wg)

		wg.Add(1)
		go s.sendInitialRollouts(conn, &wg)

		wg.Add(1)
		go s.sendInitialWorkflows(conn, &wg)

		wg.Wait()

		if conn.ctx.Err() != nil {
			conn.log.Info("connection cancelled during registration", "cause", context.Cause(conn.ctx))
			err := conn.conn.Close()
			if err != nil {
				conn.log.Error(err, "error closing connection during registration")
			}
			return
		}
	}

	// Register the connection to send updates
	s.conns[conn] = true

	go s.readConn(conn)
}

func (s *FlowWatcher) sendConn(conn *WebConn, message any) {
	if conn.ctx.Err() != nil {
		conn.log.Info("skip message send due to already cancelled connection")
		return
	}

	select {
	case conn.writeChan <- message:
		conn.log.Info("sent message to conn write channel")
	case <-conn.ctx.Done():
		conn.log.Info("skip message send due to cancelled connection")
	}
}

func (s *FlowWatcher) sendInitialFlows(conn *WebConn, wg *sync.WaitGroup) {
	defer wg.Done()

	flows := &v1alpha1.FlowList{}
	err := s.client.List(conn.ctx, flows)
	if err != nil {
		s.sendWebErrorAndClose(
			conn,
			err,
			s.controllerPodNamespace,
			s.controllerPodName,
			flowListWebError,
			"failed to get flows",
		)
		return
	}

	if len(flows.Items) > 0 {
		s.sendConn(conn, flows)
	}
}

func (s *FlowWatcher) sendInitialApplications(conn *WebConn, wg *sync.WaitGroup) {
	defer wg.Done()

	applications := &cdv1.ApplicationList{}
	err := s.client.List(conn.ctx, applications)
	if err != nil {
		s.sendWebErrorAndClose(
			conn,
			err,
			s.controllerPodNamespace,
			s.controllerPodName,
			applicationListWebError,
			"failed to get applications",
		)
		return
	}

	if len(applications.Items) > 0 {
		s.sendConn(conn, applications)
	}
}

func (s *FlowWatcher) sendInitialRollouts(conn *WebConn, wg *sync.WaitGroup) {
	defer wg.Done()

	rollouts := &rolloutsv1.RolloutList{}
	err := s.client.List(conn.ctx, rollouts)
	if err != nil {
		s.sendWebErrorAndClose(
			conn,
			err,
			s.controllerPodNamespace,
			s.controllerPodName,
			rolloutListWebError,
			"failed to get rollouts",
		)
		return
	}

	if len(rollouts.Items) > 0 {
		s.sendConn(conn, rollouts)
	}
}

func (s *FlowWatcher) sendInitialWorkflows(conn *WebConn, wg *sync.WaitGroup) {
	defer wg.Done()

	workflows := &workflowsv1.WorkflowList{}
	err := s.client.List(conn.ctx, workflows)
	if err != nil {
		s.sendWebErrorAndClose(
			conn,
			err,
			s.controllerPodNamespace,
			s.controllerPodName,
			workflowsListWebError,
			"failed to get workflows",
		)
		return
	}

	workflows.Items = slices.Concat(s.mysqlWorkflows, workflows.Items)

	if len(workflows.Items) > 0 {
		s.sendConn(conn, workflows)
	}
}

func (s *FlowWatcher) writeConn(conn *WebConn) {
	for {
		select {
		case message := <-conn.writeChan:
			err := conn.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if err == nil {
				err = conn.conn.WriteJSON(message)
			}

			if err != nil {
				conn.log.Error(err, "failed to write to conn. Closing...")

				conn.cancelCauseFunc(fmt.Errorf("closing connection due to write error"))
				err := conn.conn.Close()
				if err != nil {
					conn.log.Error(err, "error closing connection after write failure")
				}

				go func() {
					s.unregister <- conn
				}()

				return
			}

			if webErrorList, isWebErrorList := message.(WebErrorList); isWebErrorList {
				for i := range webErrorList.Items {
					if webErrorList.Items[i].Spec.UnregisterAfterWrite {
						conn.log.Info("unregistering connection after write")

						conn.cancelCauseFunc(fmt.Errorf("closing connection due unregister after write"))
						err := conn.conn.Close()
						if err != nil {
							conn.log.Error(err, "error closing connection after unregister after write")
						}

						go func() {
							s.unregister <- conn
						}()
						return
					}
				}
			}
		case <-conn.ctx.Done():
			conn.log.Info("end write loop for connection")
			return
		}
	}
}

func (s *FlowWatcher) readConn(conn *WebConn) {
	defer func() {
		s.unregister <- conn
	}()

	conn.conn.SetReadLimit(wsReadLimit)

	for {
		messageType, message, err := readWithLimit(conn.conn)
		if err != nil {
			if errors.Is(err, websocket.ErrReadLimit) {
				conn.log.Error(err, "server read limit reached", "limit", wsReadLimit)
				return
			}

			if websocket.IsUnexpectedCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseAbnormalClosure) {
					conn.log.Error(err, "unexpected close error")
					return
				}

				conn.log.Info("connection exited abnormally", "exitErr", err)
				return
			}

			conn.log.Info("connection exited cleanly", "exitErr", err)
			return
		}

		if messageType != websocket.TextMessage {
			err := fmt.Errorf("unexpected message read type %d and message %s", messageType, string(message))
			s.sendWebErrorAndClose(
				conn,
				err,
				s.controllerPodNamespace,
				s.controllerPodName,
				webErrorKind,
				"websocket error",
			)
			continue
		}

		var webMessage WebMessage
		if err := json.Unmarshal(message, &webMessage, json.RejectUnknownMembers(true)); err != nil {
			s.sendWebErrorAndClose(
				conn,
				err,
				s.controllerPodNamespace,
				s.controllerPodName,
				webErrorKind,
				fmt.Sprintf("failed to parse web message: %s", string(message)),
			)
			continue
		}

		switch webMessage.MessageType {
		case CONTAINER_LOG_MESSAGE_TYPE:
			var containerLogMessageData ContainerLogMessageData
			if err := json.Unmarshal(webMessage.MessageData, &containerLogMessageData, json.RejectUnknownMembers(true)); err != nil {
				s.sendWebErrorAndClose(
					conn,
					err,
					s.controllerPodNamespace,
					s.controllerPodName,
					webErrorKind,
					fmt.Sprintf("failed to parse container log message: %s", string(message)),
				)
				continue
			}

			s.handleContainerLogMessage(conn, containerLogMessageData)
			continue
		case RESOURCE_SUBSCRIPTION_MESSAGE_TYPE:
			var resourceSubscription BaseResourceSubscriptionFields
			if err := json.Unmarshal(webMessage.MessageData, &resourceSubscription); err != nil {
				s.sendWebErrorAndClose(
					conn,
					err,
					s.controllerPodNamespace,
					s.controllerPodName,
					webErrorKind,
					fmt.Sprintf("failed to parse resource subscription message: %s", string(message)),
				)
				continue
			}

			switch resourceSubscription.SubscriptionType {
			case POD_SUBSCRIPTION_TYPE:
				podResourceSubscription := PodResourceSubscription{}
				if err := json.Unmarshal(webMessage.MessageData, &podResourceSubscription, json.RejectUnknownMembers(true)); err != nil {
					s.sendWebErrorAndClose(
						conn,
						err,
						s.controllerPodNamespace,
						s.controllerPodName,
						webErrorKind,
						fmt.Sprintf("failed to parse pod resource subscription message: %s", string(message)),
					)
					continue
				}
				s.handleResourceSubscriptionMessage(conn, podResourceSubscription)
			case PREVIEW_ENV_SUBSCRIPTION_TYPE:
				previewEnvResourceSubscription := PreviewEnvResourceSubscription{}
				if err := json.Unmarshal(webMessage.MessageData, &previewEnvResourceSubscription, json.RejectUnknownMembers(true)); err != nil {
					s.sendWebErrorAndClose(
						conn,
						err,
						s.controllerPodNamespace,
						s.controllerPodName,
						webErrorKind,
						fmt.Sprintf("failed to parse preview env resource subscription message: %s", string(message)),
					)
					continue
				}

				// Externally, clients send the user-facing repo url and repo path specified in the Flow.
				// Due to label restrictions, the values are transformed when applied to Kubernetes labels.
				// Do the conversion here now since the resource subscriptions will be looked up based on pod
				// values later.
				previewEnvRepoUrlLabel, err := toLabelValue(previewEnvResourceSubscription.RepoUrl)
				if err != nil {
					s.sendWebErrorAndClose(
						conn,
						err,
						s.controllerPodNamespace,
						s.controllerPodName,
						webErrorKind,
						fmt.Sprintf(
							"failed to get subscription pods for preview env. Cannot parse repo url as label: %s",
							previewEnvResourceSubscription.RepoUrl,
						),
					)
					continue
				}
				previewEnvRepoPathLabel, err := toLabelValue(previewEnvResourceSubscription.RepoPath)
				if err != nil {
					s.sendWebErrorAndClose(
						conn,
						err,
						s.controllerPodNamespace,
						s.controllerPodName,
						webErrorKind,
						fmt.Sprintf(
							"failed to get subscription pods for preview env. Cannot parse repo path as label: %s",
							previewEnvResourceSubscription.RepoPath,
						),
					)
					continue
				}

				previewEnvResourceSubscription.RepoUrl = previewEnvRepoUrlLabel
				previewEnvResourceSubscription.RepoPath = previewEnvRepoPathLabel

				s.handleResourceSubscriptionMessage(conn, previewEnvResourceSubscription)
			default:
				err := fmt.Errorf("unexpected subscription type %s", resourceSubscription.SubscriptionType)
				s.sendWebErrorAndClose(
					conn,
					err,
					s.controllerPodNamespace,
					s.controllerPodName,
					webErrorKind,
					"subscription type error",
				)
			}

			continue
		case SYNC_APPLICATION_MESSAGE_TYPE:
			var syncApplicationMessageData SyncApplicationMessageData
			if err := json.Unmarshal(webMessage.MessageData, &syncApplicationMessageData, json.RejectUnknownMembers(true)); err != nil {
				s.sendWebErrorAndClose(
					conn,
					err,
					s.controllerPodNamespace,
					s.controllerPodName,
					webErrorKind,
					fmt.Sprintf("failed to parse sync application message: %s", string(message)),
				)
				continue
			}

			s.handleSyncApplicationMessage(conn, syncApplicationMessageData)
			continue
		case RETRY_ROLLOUT_MESSAGE_TYPE:
			var retryRolloutMessageData RetryRolloutMessageData
			if err := json.Unmarshal(webMessage.MessageData, &retryRolloutMessageData, json.RejectUnknownMembers(true)); err != nil {
				s.sendWebErrorAndClose(
					conn,
					err,
					s.controllerPodNamespace,
					s.controllerPodName,
					webErrorKind,
					fmt.Sprintf("failed to parse retry rollout message: %s", string(message)),
				)
				continue
			}

			s.handleRetryRolloutMessage(conn, retryRolloutMessageData)
			continue
		default:
			err := fmt.Errorf("unexpected web message type %s", webMessage.MessageType)
			s.sendWebErrorAndClose(
				conn,
				err,
				s.controllerPodNamespace,
				s.controllerPodName,
				webErrorKind,
				"message type error",
			)
			continue
		}
	}
}

func readWithLimit(conn *websocket.Conn) (int, []byte, error) {
	messageType, reader, err := conn.NextReader()
	if err != nil {
		return messageType, nil, err
	}

	message, err := io.ReadAll(io.LimitReader(reader, wsReadLimit+1))
	if err != nil {
		return messageType, nil, err
	}
	if len(message) > wsReadLimit {
		closeMessage := websocket.FormatCloseMessage(websocket.CloseMessageTooBig, "")
		err := conn.WriteControl(websocket.CloseMessage, closeMessage, time.Now().Add(wsCloseTimeout))
		if err != nil {
			return messageType, nil, errors.Join(websocket.ErrReadLimit, err)
		}
		return messageType, nil, websocket.ErrReadLimit
	}
	return messageType, message, nil
}

// Register the resource subscription for connection
func (s *FlowWatcher) registerResourceSubscription(webConnResourceSubscription WebConnResourceSubscription) {
	baseResourceSubscription := webConnResourceSubscription.resourceSubscription
	conn := webConnResourceSubscription.conn
	ctx := conn.ctx
	conn.log.Info("registering resource subscription for connection")

	// First, check if already subscribed
	if s.connSubscriptions[baseResourceSubscription] == nil {
		s.connSubscriptions[baseResourceSubscription] = make(map[*WebConn]bool)
	} else if s.connSubscriptions[baseResourceSubscription][conn] {
		conn.log.Info("connection already subscribed to resource. Skipping...")
		return
	}

	// Send the initial resources
	pods := &corev1.PodList{}
	switch resourceSubscription := baseResourceSubscription.(type) {
	case PodResourceSubscription:
		listOptions := ctrlclient.ListOptions{
			Namespace:     resourceSubscription.Namespace,
			FieldSelector: fields.OneTermEqualSelector(JETTISON_APP_INDEX_KEY, resourceSubscription.Name),
		}
		err := s.client.List(ctx, pods, &listOptions)
		if err != nil {
			s.sendWebErrorAndClose(
				conn,
				err,
				resourceSubscription.Namespace,
				resourceSubscription.Name,
				podListWebError,
				fmt.Sprintf(
					"failed to get subscription pods: %s/%s",
					resourceSubscription.Namespace,
					resourceSubscription.Name,
				),
			)
			return
		}
	case PreviewEnvResourceSubscription:
		listOptions := ctrlclient.ListOptions{
			Namespace: resourceSubscription.Namespace,
			FieldSelector: fields.OneTermEqualSelector(
				PREVIEW_ENV_INDEX_KEY,
				GetPreviewEnvIndexValue(
					resourceSubscription.RepoUrl,
					resourceSubscription.RepoPath,
				),
			),
		}
		err := s.client.List(ctx, pods, &listOptions)
		if err != nil {
			s.sendWebErrorAndClose(
				conn,
				err,
				s.controllerPodNamespace,
				s.controllerPodName,
				podListWebError,
				fmt.Sprintf(
					"failed to fetch subscription pods for preview env: repoUrl=%s repoPath=%s",
					resourceSubscription.RepoUrl,
					resourceSubscription.RepoPath,
				),
			)
			return
		}
	default:
		err := fmt.Errorf("unknown resource subscription type: %T", baseResourceSubscription)
		s.sendWebErrorAndClose(
			conn,
			err,
			s.controllerPodNamespace,
			s.controllerPodName,
			podListWebError,
			"failed to subscribe",
		)
		return
	}

	s.sendConn(conn, pods)

	// Register the connection to send subscription updates
	s.connSubscriptions[baseResourceSubscription][conn] = true
}

// Unregister the connection
// This should only be called from the channel receiver to prevent concurrent writes
// Subscriptions are not cleaned up here to avoid look up. Instead, they are cleaned up
// in the subscription handler
func (s *FlowWatcher) unregisterConn(conn *WebConn) {
	if !s.conns[conn] {
		conn.log.Info("connection already unregistered. Skipping...")
		return
	}

	conn.log.Info("unregistering connection")

	// Step 1: Cancel this context
	// This stops any new writes from happening since all writes go through sendConn
	conn.cancelCauseFunc(fmt.Errorf("connection unregistered"))

	// Step 2: Remove from the conns. No new writes will be attempted
	delete(s.conns, conn)

	// Step 3: Close the connection
	err := conn.conn.Close()
	if err != nil {
		conn.log.Error(err, "error closing connection")
	}
}

// Send the message to the subscribers
// This should only be called from the channel receiver to prevent concurrent writes
func (s *FlowWatcher) notifyResourceSubscriptions(obj any) {
	switch resource := obj.(type) {
	case *corev1.Pod:
		listResource := corev1.PodList{Items: []corev1.Pod{*resource}}

		podResourceSubscription := PodResourceSubscription{
			SubscriptionType: POD_SUBSCRIPTION_TYPE,
			Namespace:        resource.ObjectMeta.Namespace,
			Name:             resource.Labels[JETTISON_APP_LABEL_KEY],
		}

		webConnPodSubscribers := s.connSubscriptions[podResourceSubscription]
		for webConn := range webConnPodSubscribers {
			if !s.conns[webConn] {
				delete(webConnPodSubscribers, webConn)
				continue
			}

			s.sendConn(webConn, listResource)
		}

		previewEnvResourceSubscription := PreviewEnvResourceSubscription{
			SubscriptionType: PREVIEW_ENV_SUBSCRIPTION_TYPE,
			Namespace:        resource.ObjectMeta.Namespace,
			RepoUrl:          resource.Labels[PREVIEW_ENV_REPO_URL_LABEL_KEY],
			RepoPath:         resource.Labels[PREVIEW_ENV_REPO_PATH_LABEL_KEY],
		}

		webConnPreviewEnvSubscribers := s.connSubscriptions[previewEnvResourceSubscription]
		for webConn := range webConnPreviewEnvSubscribers {
			if !s.conns[webConn] {
				delete(webConnPreviewEnvSubscribers, webConn)
				continue
			}

			s.sendConn(webConn, listResource)
		}
	default:
		// unreachable: this is validated in the event handler
		err := fmt.Errorf("unexpected subscription resource notification type: %T", obj)
		setupLog.Error(err, "unexpected type in subscription resource notification")
	}
}

func (s *FlowWatcher) setupWatcher() error {
	go s.run()

	ctx := context.Background()

	// send flow events
	flowInformer, err := s.cache.GetInformer(ctx, &v1alpha1.Flow{})
	if err != nil {
		return fmt.Errorf("failed to get flow informer for webserver: %w", err)
	}
	_, err = flowInformer.AddEventHandler(s)
	if err != nil {
		return fmt.Errorf("failed to init flow informer for webserver: %w", err)
	}

	// send application events
	applicationInformer, err := s.cache.GetInformer(ctx, &cdv1.Application{})
	if err != nil {
		return fmt.Errorf("failed to get application informer for webserver: %w", err)
	}
	_, err = applicationInformer.AddEventHandler(s)
	if err != nil {
		return fmt.Errorf("failed to init application informer for webserver: %w", err)
	}

	// send rollout events
	rolloutInformer, err := s.cache.GetInformer(ctx, &rolloutsv1.Rollout{})
	if err != nil {
		return fmt.Errorf("failed to get rollout informer for webserver: %w", err)
	}
	_, err = rolloutInformer.AddEventHandler(s)
	if err != nil {
		return fmt.Errorf("failed to init rollout informer for webserver: %w", err)
	}

	// send workflow events
	workflowInformer, err := s.cache.GetInformer(ctx, &workflowsv1.Workflow{})
	if err != nil {
		return fmt.Errorf("failed to get workflow informer for webserver: %w", err)
	}
	_, err = workflowInformer.AddEventHandler(s)
	if err != nil {
		return fmt.Errorf("failed to init workflow informer for webserver: %w", err)
	}

	subscriptionResourceEventHandler := toolscache.ResourceEventHandlerDetailedFuncs{
		AddFunc:    s.onSubscriptionResourceAdd,
		UpdateFunc: s.onSubscriptionResourceUpdate,
		DeleteFunc: s.onSubscriptionResourceDelete,
	}

	// send pod events (only for subscriptions)
	// The informer currently tracks all pods. If this becomes a performance issue,
	// the cache could be updated to fetch certain pods (e.g. rollout resources)
	podInformer, err := s.cache.GetInformer(ctx, &corev1.Pod{})
	if err != nil {
		return fmt.Errorf("failed to get pod informer for webserver: %w", err)
	}
	_, err = podInformer.AddEventHandler(subscriptionResourceEventHandler)
	if err != nil {
		return fmt.Errorf("failed to init pod informer for webserver: %w", err)
	}

	return nil
}

func (s *FlowWatcher) OnAdd(obj any, isInInitialList bool) {
	switch resource := obj.(type) {
	case *v1alpha1.Flow:
		setupLog.Info(
			"got add event for Flow",
			"namespace", resource.Namespace,
			"name", resource.Name,
			"isInInitialList", isInInitialList,
		)
		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillFlowSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill flow schema on add")
				return
			}
		}
		s.notifyAll <- v1alpha1.FlowList{Items: []v1alpha1.Flow{*resource}}
	case *cdv1.Application:
		setupLog.Info(
			"got add event for Application",
			"namespace", resource.Namespace,
			"name", resource.Name,
			"isInInitialList", isInInitialList,
		)
		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillApplicationSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill application schema on add")
				return
			}
		}
		s.notifyAll <- cdv1.ApplicationList{Items: []cdv1.Application{*resource}}
	case *rolloutsv1.Rollout:
		setupLog.Info(
			"got add event for Rollout",
			"namespace", resource.Namespace,
			"name", resource.Name,
			"isInInitialList", isInInitialList,
		)
		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillRolloutSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill rollout schema on add")
				return
			}
		}
		s.notifyAll <- rolloutsv1.RolloutList{Items: []rolloutsv1.Rollout{*resource}}
	case *workflowsv1.Workflow:
		setupLog.Info(
			"got add event for Rollout",
			"namespace", resource.Namespace,
			"name", resource.Name,
			"isInInitialList", isInInitialList,
		)
		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillWorkflowSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill workflow schema on add")
				return
			}
		}
		s.notifyAll <- workflowsv1.WorkflowList{Items: []workflowsv1.Workflow{*resource}}
	default:
		err := fmt.Errorf("unknown add event type: %T", obj)
		setupLog.Error(err, "unknown type in add event")
		return
	}
}

func (s *FlowWatcher) OnUpdate(oldObj, newObj any) {
	switch newResource := newObj.(type) {
	case *v1alpha1.Flow:
		setupLog.Info(
			"got update event for Flow",
			"namespace", newResource.Namespace,
			"name", newResource.Name,
		)
		if newResource.APIVersion == "" || newResource.Kind == "" {
			err := s.backfillFlowSchema(newResource)
			if err != nil {
				setupLog.Error(err, "failed to backfill flow schema on update")
				return
			}
		}
		s.notifyAll <- v1alpha1.FlowList{Items: []v1alpha1.Flow{*newResource}}
	case *cdv1.Application:
		setupLog.Info(
			"got update event for Application",
			"namespace", newResource.Namespace,
			"name", newResource.Name,
		)
		if newResource.APIVersion == "" || newResource.Kind == "" {
			err := s.backfillApplicationSchema(newResource)
			if err != nil {
				setupLog.Error(err, "failed to backfill application schema on update")
				return
			}
		}
		s.notifyAll <- cdv1.ApplicationList{Items: []cdv1.Application{*newResource}}
	case *rolloutsv1.Rollout:
		setupLog.Info(
			"got update event for Rollout",
			"namespace", newResource.Namespace,
			"name", newResource.Name,
		)
		if newResource.APIVersion == "" || newResource.Kind == "" {
			err := s.backfillRolloutSchema(newResource)
			if err != nil {
				setupLog.Error(err, "failed to backfill rollout schema on update")
				return
			}
		}
		s.notifyAll <- rolloutsv1.RolloutList{Items: []rolloutsv1.Rollout{*newResource}}
	case *workflowsv1.Workflow:
		setupLog.Info(
			"got update event for Workflow",
			"namespace", newResource.Namespace,
			"name", newResource.Name,
		)
		if newResource.APIVersion == "" || newResource.Kind == "" {
			err := s.backfillWorkflowSchema(newResource)
			if err != nil {
				setupLog.Error(err, "failed to backfill workflow schema on update")
				return
			}
		}
		s.notifyAll <- workflowsv1.WorkflowList{Items: []workflowsv1.Workflow{*newResource}}
	default:
		err := fmt.Errorf("unknown update event type: %T", newObj)
		setupLog.Error(err, "unknown type in update event")
		return
	}
}

func (s *FlowWatcher) OnDelete(obj any) {
	switch resource := obj.(type) {
	case *v1alpha1.Flow:
		setupLog.Info(
			"got delete event for Flow",
			"namespace", resource.Namespace,
			"name", resource.Name,
		)

		// Add a distinguishing delete key
		annotationKey := fmt.Sprintf("%s/watcher-event-type", v1alpha1.GroupVersion.Identifier())
		annotationVal := "delete"
		if resource.Annotations == nil {
			resource.Annotations = map[string]string{annotationKey: annotationVal}
		} else {
			resource.Annotations[annotationKey] = annotationVal
		}

		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillFlowSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill flow schema on delete")
				return
			}
		}
		s.notifyAll <- v1alpha1.FlowList{Items: []v1alpha1.Flow{*resource}}
	case *cdv1.Application:
		setupLog.Info(
			"got delete event for Application",
			"namespace", resource.Namespace,
			"name", resource.Name,
		)

		// Add a distinguishing delete key
		annotationKey := fmt.Sprintf("%s/watcher-event-type", v1alpha1.GroupVersion.Identifier())
		annotationVal := "delete"
		if resource.Annotations == nil {
			resource.Annotations = map[string]string{annotationKey: annotationVal}
		} else {
			resource.Annotations[annotationKey] = annotationVal
		}

		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillApplicationSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill application schema on delete")
				return
			}
		}
		s.notifyAll <- cdv1.ApplicationList{Items: []cdv1.Application{*resource}}
	case *rolloutsv1.Rollout:
		setupLog.Info(
			"got delete event for Rollout",
			"namespace", resource.Namespace,
			"name", resource.Name,
		)

		// Add a distinguishing delete key
		annotationKey := fmt.Sprintf("%s/watcher-event-type", v1alpha1.GroupVersion.Identifier())
		annotationVal := "delete"
		if resource.Annotations == nil {
			resource.Annotations = map[string]string{annotationKey: annotationVal}
		} else {
			resource.Annotations[annotationKey] = annotationVal
		}

		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillRolloutSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill rollout schema on delete")
				return
			}
		}
		s.notifyAll <- rolloutsv1.RolloutList{Items: []rolloutsv1.Rollout{*resource}}
	case *workflowsv1.Workflow:
		setupLog.Info(
			"got delete event for Workflow",
			"namespace", resource.Namespace,
			"name", resource.Name,
		)
		// Add a distinguishing delete key
		annotationKey := fmt.Sprintf("%s/watcher-event-type", v1alpha1.GroupVersion.Identifier())
		annotationVal := "delete"
		if resource.Annotations == nil {
			resource.Annotations = map[string]string{annotationKey: annotationVal}
		} else {
			resource.Annotations[annotationKey] = annotationVal
		}

		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillWorkflowSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill workflow schema on delete")
				return
			}
		}
		s.notifyAll <- workflowsv1.WorkflowList{Items: []workflowsv1.Workflow{*resource}}
	default:
		err := fmt.Errorf("unknown delete event type: %T", obj)
		setupLog.Error(err, "unknown type in delete event")
		return
	}
}

func (s *FlowWatcher) onSubscriptionResourceAdd(obj any, isInInitialList bool) {
	switch resource := obj.(type) {
	case *corev1.Pod:
		setupLog.Info(
			"got subscription resource add event for Pod",
			"namespace", resource.Namespace,
			"name", resource.Name,
			"isInInitialList", isInInitialList,
		)
		if resource.Labels[JETTISON_APP_LABEL_KEY] == "" {
			setupLog.Info(
				"skip subscription resource add event for Pod due to missing label",
			)
			return
		}
		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillPodSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill pod schema on subscription resource add")
				return
			}
		}
		s.notifySubscriptions <- resource
	default:
		err := fmt.Errorf("unknown subscription resource add event type: %T", obj)
		setupLog.Error(err, "unknown type in subscription resource add event")
		return
	}
}

func (s *FlowWatcher) onSubscriptionResourceUpdate(oldObj, newObj any) {
	switch newResource := newObj.(type) {
	case *corev1.Pod:
		setupLog.Info(
			"got subscription resource update event for Pod",
			"namespace", newResource.Namespace,
			"name", newResource.Name,
		)
		if newResource.Labels[JETTISON_APP_LABEL_KEY] == "" {
			setupLog.Info(
				"skip subscription resource update event for Pod due to missing label",
			)
			return
		}
		if newResource.APIVersion == "" || newResource.Kind == "" {
			err := s.backfillPodSchema(newResource)
			if err != nil {
				setupLog.Error(err, "failed to backfill pod schema on subscription resource update")
				return
			}
		}
		s.notifySubscriptions <- newResource
	default:
		err := fmt.Errorf("unknown subscription resource update event type: %T", newObj)
		setupLog.Error(err, "unknown type in subscription resource update event")
		return
	}
}

func (s *FlowWatcher) onSubscriptionResourceDelete(obj any) {
	switch resource := obj.(type) {
	case *corev1.Pod:
		setupLog.Info(
			"got subscription resource delete event for Pod",
			"namespace", resource.Namespace,
			"name", resource.Name,
		)

		if resource.Labels[JETTISON_APP_LABEL_KEY] == "" {
			setupLog.Info(
				"skip subscription resource delete event for Pod due to missing label",
			)
			return
		}

		// Add a distinguishing delete key
		annotationKey := fmt.Sprintf("%s/watcher-event-type", v1alpha1.GroupVersion.Identifier())
		annotationVal := "delete"
		if resource.Annotations == nil {
			resource.Annotations = map[string]string{annotationKey: annotationVal}
		} else {
			resource.Annotations[annotationKey] = annotationVal
		}

		if resource.APIVersion == "" || resource.Kind == "" {
			err := s.backfillPodSchema(resource)
			if err != nil {
				setupLog.Error(err, "failed to backfill pod schema on subscription resource delete")
				return
			}
		}
		s.notifySubscriptions <- resource
	default:
		err := fmt.Errorf("unknown subscription resource delete event type: %T", obj)
		setupLog.Error(err, "unknown type in subscription resource delete event")
		return
	}
}

// Backfill TypeMeta data that has been dropped
// See: https://github.com/kubernetes/client-go/issues/541
func (s *FlowWatcher) backfillFlowSchema(flow *v1alpha1.Flow) error {
	setupLog.Info("backfilling flow metadata")
	gvk, err := apiutil.GVKForObject(flow, s.scheme)
	if err != nil {
		return fmt.Errorf("unable to get flow schema info: %w", err)
	}
	apiVersion, kind := gvk.ToAPIVersionAndKind()
	flow.APIVersion = apiVersion
	flow.Kind = kind
	return nil
}

// Backfill TypeMeta data that has been dropped
// See: https://github.com/kubernetes/client-go/issues/541
func (s *FlowWatcher) backfillApplicationSchema(application *cdv1.Application) error {
	setupLog.Info("backfilling application metadata")
	gvk, err := apiutil.GVKForObject(application, s.scheme)
	if err != nil {
		return fmt.Errorf("unable to get application schema info: %w", err)
	}
	apiVersion, kind := gvk.ToAPIVersionAndKind()
	application.APIVersion = apiVersion
	application.Kind = kind
	return nil
}

// Backfill TypeMeta data that has been dropped
// See: https://github.com/kubernetes/client-go/issues/541
func (s *FlowWatcher) backfillRolloutSchema(rollout *rolloutsv1.Rollout) error {
	setupLog.Info("backfilling rollout metadata")
	gvk, err := apiutil.GVKForObject(rollout, s.scheme)
	if err != nil {
		return fmt.Errorf("unable to get rollout schema info: %w", err)
	}
	apiVersion, kind := gvk.ToAPIVersionAndKind()
	rollout.APIVersion = apiVersion
	rollout.Kind = kind
	return nil
}

// Backfill TypeMeta data that has been dropped
// See: https://github.com/kubernetes/client-go/issues/541
func (s *FlowWatcher) backfillWorkflowSchema(workflow *workflowsv1.Workflow) error {
	setupLog.Info("backfilling workflow metadata")
	gvk, err := apiutil.GVKForObject(workflow, s.scheme)
	if err != nil {
		return fmt.Errorf("unable to get workflow schema info: %w", err)
	}
	apiVersion, kind := gvk.ToAPIVersionAndKind()
	workflow.APIVersion = apiVersion
	workflow.Kind = kind
	return nil
}

// Backfill TypeMeta data that has been dropped
// See: https://github.com/kubernetes/client-go/issues/541
func (s *FlowWatcher) backfillPodSchema(pod *corev1.Pod) error {
	setupLog.Info("backfilling pod metadata")
	gvk, err := apiutil.GVKForObject(pod, s.scheme)
	if err != nil {
		return fmt.Errorf("unable to get pod schema info: %w", err)
	}
	apiVersion, kind := gvk.ToAPIVersionAndKind()
	pod.APIVersion = apiVersion
	pod.Kind = kind
	return nil
}
