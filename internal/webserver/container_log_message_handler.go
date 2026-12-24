package webserver

import (
	"bufio"
	"context"
	"fmt"
	"slices"
	"time"

	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/jettisonproj/jettison-controller/api/v1alpha1"
)

const (
	containerLogKind = "ContainerLog"
)

var (
	containerLogDebounce = 50 * time.Millisecond
)

func (s *FlowWatcher) handleContainerLogMessage(
	conn *WebConn,
	containerLogMessageData ContainerLogMessageData,
) {
	conn.log.Info(
		"got container log message",
		"namespace", containerLogMessageData.Namespace,
		"podName", containerLogMessageData.PodName,
		"containerName", containerLogMessageData.ContainerName,
	)

	go s.streamLogLines(conn, containerLogMessageData)
	go s.sendPod(conn, containerLogMessageData)
}

// Based on:
// https://github.com/argoproj/argo-workflows/blob/main/util/logs/workflow-logger.go#L47
func (s *FlowWatcher) streamLogLines(
	conn *WebConn,
	containerLogMessageData ContainerLogMessageData,
) {
	podsInterface := s.kubeClient.Pods(containerLogMessageData.Namespace)

	podLogOptions := &v1.PodLogOptions{
		Container:  containerLogMessageData.ContainerName,
		Follow:     true,
		Timestamps: true,
	}
	ctx := conn.ctx
	stream, err := podsInterface.GetLogs(containerLogMessageData.PodName, podLogOptions).Stream(ctx)
	if err != nil {
		if apierrors.IsNotFound(err) {
			s.sendWebError(
				conn,
				containerLogMessageData.Namespace,
				containerLogMessageData.PodName,
				podNotFoundWebError,
				fmt.Sprintf(
					"no pod found for log stream: %s/%s",
					containerLogMessageData.Namespace,
					containerLogMessageData.PodName,
				),
			)
			return
		}
		s.sendWebErrorAndClose(
			conn,
			err,
			containerLogMessageData.Namespace,
			containerLogMessageData.PodName,
			podLogsWebError,
			fmt.Sprintf(
				"failed to get pod log stream: %s/%s",
				containerLogMessageData.Namespace,
				containerLogMessageData.PodName,
			),
		)
		return
	}

	defer func() {
		if err := stream.Close(); err != nil {
			s.sendWebErrorAndClose(
				conn,
				err,
				containerLogMessageData.Namespace,
				containerLogMessageData.PodName,
				podLogsWebError,
				fmt.Sprintf(
					"failed to close stream for pod logs: %s/%s",
					containerLogMessageData.Namespace,
					containerLogMessageData.PodName,
				),
			)
		}
	}()

	timer := time.NewTimer(containerLogDebounce)
	defer timer.Stop()

	scanner := bufio.NewScanner(stream)
	scanChan := make(chan string)
	go s.readLogLines(ctx, scanChan, scanner)

	logLines := []string{}

	for {
		select {
		case <-ctx.Done():
			conn.log.Info("cancel log stream due to finished context")
			return
		case <-timer.C:
			if len(logLines) > 0 {
				s.sendLogLines(conn, containerLogMessageData, logLines)
				logLines = logLines[:0]
			}
		case logLine, isScanChanOpen := <-scanChan:
			if isScanChanOpen {
				logLines = append(logLines, logLine)
				timer.Reset(containerLogDebounce)
				continue
			}

			// Finished reading from scanChan
			if err := scanner.Err(); err != nil {
				s.sendWebErrorAndClose(
					conn,
					err,
					containerLogMessageData.Namespace,
					containerLogMessageData.PodName,
					podLogsWebError,
					fmt.Sprintf(
						"failed to scan pod log stream: %s/%s",
						containerLogMessageData.Namespace,
						containerLogMessageData.PodName,
					),
				)
				return
			}

			if len(logLines) > 0 {
				s.sendLogLines(conn, containerLogMessageData, logLines)
				logLines = logLines[:0]
			}

			// Send empty log lines to signify the end of the log stream
			s.sendLogLines(conn, containerLogMessageData, logLines)

			conn.log.Info(
				"finished scanning log",
				"namespace", containerLogMessageData.Namespace,
				"podName", containerLogMessageData.PodName,
				"containerName", containerLogMessageData.ContainerName,
			)
			return
		}
	}
}

func (s *FlowWatcher) readLogLines(ctx context.Context, scanChan chan string, scanner *bufio.Scanner) {
	defer close(scanChan)

	for ctx.Err() == nil && scanner.Scan() {
		select {
		case <-ctx.Done():
			return
		case scanChan <- scanner.Text():
			continue
		}
	}
}

func (s *FlowWatcher) sendLogLines(
	conn *WebConn,
	containerLogMessageData ContainerLogMessageData,
	logLines []string,
) {
	conn.log.Info("sending log lines", "numLines", len(logLines))
	s.sendConn(conn, ContainerLogList{
		Items: []ContainerLog{
			{
				Kind:       containerLogKind,
				APIVersion: v1alpha1.GroupVersion.Identifier(),
				Namespace:  containerLogMessageData.Namespace,
				Name:       containerLogMessageData.PodName,
				Spec: ContainerLogSpec{
					ContainerName: containerLogMessageData.ContainerName,
					LogLines:      slices.Clone(logLines),
				},
			},
		},
	})
}

func (s *FlowWatcher) sendPod(
	conn *WebConn,
	containerLogMessageData ContainerLogMessageData,
) {
	podsInterface := s.kubeClient.Pods(containerLogMessageData.Namespace)
	pod, err := podsInterface.Get(
		conn.ctx,
		containerLogMessageData.PodName,
		metav1.GetOptions{},
	)
	if err != nil {
		if apierrors.IsNotFound(err) {
			s.sendWebError(
				conn,
				containerLogMessageData.Namespace,
				containerLogMessageData.PodName,
				podNotFoundWebError,
				fmt.Sprintf(
					"pod not found: %s/%s",
					containerLogMessageData.Namespace,
					containerLogMessageData.PodName,
				),
			)
			return
		}
		s.sendWebErrorAndClose(
			conn,
			err,
			containerLogMessageData.Namespace,
			containerLogMessageData.PodName,
			podGetWebError,
			fmt.Sprintf(
				"failed to get pod: %s/%s",
				containerLogMessageData.Namespace,
				containerLogMessageData.PodName,
			),
		)
		return
	}
	if pod.APIVersion == "" || pod.Kind == "" {
		err := s.backfillPodSchema(pod)
		if err != nil {
			s.sendWebErrorAndClose(
				conn,
				err,
				containerLogMessageData.Namespace,
				containerLogMessageData.PodName,
				podGetWebError,
				fmt.Sprintf(
					"failed backfill pod schema before sending: %s/%s",
					containerLogMessageData.Namespace,
					containerLogMessageData.PodName,
				),
			)
			return
		}
	}

	s.sendConn(conn, v1.PodList{
		Items: []v1.Pod{*pod},
	})
}

// ContainerLogList contains a list of ContainerLog.
type ContainerLogList struct {
	metav1.TypeMeta `json:",inline"`

	// +optional
	metav1.ListMeta `json:"metadata,omitzero"`

	Items []ContainerLog `json:"items"`
}

// ContainerLog is the Schema for the logs returned by the webserver
type ContainerLog struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata"`

	Spec ContainerLogSpec `json:"spec"`
}

// ContainerLog defines a log response for the webserver in a way that's consistent
// with Kubernetes resources
type ContainerLogSpec struct {
	// The container name
	ContainerName string `json:"containerName"`

	// The log messages
	LogLines []string `json:"logLines"`
}
