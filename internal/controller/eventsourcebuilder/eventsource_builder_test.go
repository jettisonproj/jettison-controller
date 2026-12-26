package eventsourcebuilder_test

import (
	"fmt"
	"testing"

	eventsv1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	"github.com/stretchr/testify/require"

	"github.com/jettisonproj/jettison-controller/internal/controller/eventsourcebuilder"
	"github.com/jettisonproj/jettison-controller/internal/testutil"
)

const (
	testdataDir = "../../../testdata"
)

func TestBuildGithubEventSource(t *testing.T) {
	eventSourcePath := fmt.Sprintf("%s/%s", testdataDir, "eventsource-github.yaml")
	expectedEventSource, err := testutil.ParseYaml[eventsv1.EventSource](eventSourcePath)
	require.Nilf(t, err, "failed to parse event source: %s", eventSourcePath)

	eventSource := eventsourcebuilder.BuildGithubEventSource("jettisonproj", "rollouts-demo")

	require.Equal(t, expectedEventSource, eventSource)
}

func TestBuildGiteaEventSource(t *testing.T) {
	eventSourcePath := fmt.Sprintf("%s/%s", testdataDir, "eventsource-gitea.yaml")
	expectedEventSource, err := testutil.ParseYaml[eventsv1.EventSource](eventSourcePath)
	require.Nilf(t, err, "failed to parse event source: %s", eventSourcePath)

	eventSource := eventsourcebuilder.BuildGiteaEventSource("jettisonproj", "rollouts-demo")

	require.Equal(t, expectedEventSource, eventSource)
}
