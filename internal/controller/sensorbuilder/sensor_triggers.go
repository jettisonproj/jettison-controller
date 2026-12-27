package sensorbuilder

import (
	"encoding/json"
	"fmt"

	eventsv1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	workflows "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow"
	workflowsv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"

	v1alpha1 "github.com/jettisonproj/jettison-controller/api/v1alpha1"
	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
	"github.com/jettisonproj/jettison-controller/internal/controller/rbacbuilder"
	"github.com/jettisonproj/jettison-controller/internal/workflowtemplates"
)

// The Sensor trigger defines the actual k8s resources/workflows that will be launched
func getSensorTriggers(flow *v1alpha1.Flow, flowTriggers []v1alpha1base.BaseTrigger, flowSteps []v1alpha1base.BaseStep, workflowTemplates workflowtemplates.JettisonWorkflowTemplates) ([]eventsv1.Trigger, error) {

	workflowParameters, triggerParameters, err := getTriggerParameters(flowTriggers)
	if err != nil {
		return nil, err
	}

	workflowTemplate, err := getWorkflowTemplate(flow, flowTriggers, flowSteps, workflowParameters, workflowTemplates)
	if err != nil {
		return nil, err
	}
	return []eventsv1.Trigger{
		{
			Template: &eventsv1.TriggerTemplate{
				Name: "flow-trigger",
				K8s: &eventsv1.StandardK8STrigger{
					Source: &eventsv1.ArtifactLocation{
						Resource: &eventsv1.K8SResource{
							Value: workflowTemplate,
						},
					},
					Operation:  eventsv1.Create,
					Parameters: triggerParameters,
				},
			},
		},
	}, nil
}

func getWorkflowTemplate(
	flow *v1alpha1.Flow,
	flowTriggers []v1alpha1base.BaseTrigger,
	flowSteps []v1alpha1base.BaseStep,
	workflowParameters []workflowsv1.Parameter,
	workflowTemplates workflowtemplates.JettisonWorkflowTemplates,
) ([]byte, error) {
	flowWorkflowTemplateDAGTasks, additionalTemplates, triggerType, err := getWorkflowTemplateDAGTasks(flowTriggers, flowSteps, workflowTemplates)
	if err != nil {
		return nil, err
	}

	finalDagTask, err := getFinalDAGTask(flowTriggers, triggerType, workflowTemplates)
	if err != nil {
		return nil, fmt.Errorf("error creating final dag task: %s", err)
	}

	templates := []workflowsv1.Template{
		{
			Name: "main",
			Inputs: workflowsv1.Inputs{
				Parameters: workflowParameters,
			},
			DAG: &workflowsv1.DAGTemplate{
				Tasks: flowWorkflowTemplateDAGTasks,
			},
		},
	}

	if len(additionalTemplates) > 0 {
		templates = append(templates, additionalTemplates...)
	}

	workflowTemplate := workflowsv1.Workflow{
		Kind:         workflows.WorkflowKind,
		APIVersion:   workflows.APIVersion,
		GenerateName: flow.Name + "-",
		Spec: workflowsv1.WorkflowSpec{
			Templates:  templates,
			Entrypoint: "main",
			Arguments: workflowsv1.Arguments{
				Parameters: workflowParameters,
			},
			// ServiceAccountName is the name of the ServiceAccount to run all pods of the workflow as.
			ServiceAccountName:    rbacbuilder.WorkflowServiceAccountName,
			ActiveDeadlineSeconds: flow.Spec.ActiveDeadlineSeconds,
			Hooks: workflowsv1.LifecycleHooks{
				workflowsv1.ExitLifecycleEvent: finalDagTask,
			},
		},
	}

	workflowTemplateBytes, err := json.Marshal(workflowTemplate)
	if err != nil {
		return workflowTemplateBytes, fmt.Errorf("error marshaling workflow: %s", err)
	}
	return workflowTemplateBytes, nil
}
