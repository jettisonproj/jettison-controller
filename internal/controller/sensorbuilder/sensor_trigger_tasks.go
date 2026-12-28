package sensorbuilder

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jettisonproj/jettison-controller/internal/workflowtemplates"

	workflowsv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"

	v1alpha1 "github.com/jettisonproj/jettison-controller/api/v1alpha1"
	v1alpha1base "github.com/jettisonproj/jettison-controller/api/v1alpha1/base"
	"github.com/jettisonproj/jettison-controller/internal/controller/appbuilder"
	"github.com/jettisonproj/jettison-controller/internal/gitutil"
)

const (
	commitTriggerType = "commit"
	prTriggerType     = "PR"
	artifactKeyPrefix = "workflow-artifacts/{{workflow.name}}/{{pod.name}}"

	// The trigger node uses a consistent name for convenience, even for Gitea triggers.
	// This works since it is assumed there is 1 trigger for each workflow.
	// This is also consistent with the "on-exit" node which uses a consistent name
	// See: https://github.com/jettisonproj/jettison-ui/blob/main/src/utils/workflowUtil.ts
	triggerNodeName = "github-check-start"
)

func getInitialDAGTasks(flowTriggers []v1alpha1base.BaseTrigger, workflowTemplates workflowtemplates.WorkflowTemplates) ([]workflowsv1.DAGTask, string, error) {
	var triggerType string
	var initialDAGTasks []workflowsv1.DAGTask
	for i := range flowTriggers {
		switch trigger := flowTriggers[i].(type) {
		case *v1alpha1.GitHubPullRequestTrigger:

			if triggerType == "" {
				triggerType = prTriggerType
			} else if triggerType != prTriggerType {
				return nil, "", fmt.Errorf("trigger types cannot be both GitHub %s and %s", prTriggerType, commitTriggerType)
			}

			initialDAGTask := workflowsv1.DAGTask{
				Name: triggerNodeName,
				Arguments: workflowsv1.Arguments{
					Parameters: []workflowsv1.Parameter{
						{
							Name:  "repo-short",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo-short}}"),
						},
						{
							Name:  "event-type",
							Value: workflowsv1.AnyStringPtr(triggerType),
						},
						{
							Name:  "revision",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
						},
					},
				},
				TemplateRef: &workflowsv1.TemplateRef{
					Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
					Template:     workflowTemplates.GitHubCheckStartTemplate.Name,
					ClusterScope: true,
				},
			}
			initialDAGTasks = append(initialDAGTasks, initialDAGTask)

		case *v1alpha1.GitHubPushTrigger:

			if triggerType == "" {
				triggerType = commitTriggerType
			} else if triggerType != commitTriggerType {
				return nil, "", fmt.Errorf("trigger types cannot be both GitHub %s and %s", prTriggerType, commitTriggerType)
			}

			initialDAGTask := workflowsv1.DAGTask{
				Name: triggerNodeName,
				Arguments: workflowsv1.Arguments{
					Parameters: []workflowsv1.Parameter{
						{
							Name:  "repo-short",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo-short}}"),
						},
						{
							Name:  "event-type",
							Value: workflowsv1.AnyStringPtr(triggerType),
						},
						{
							Name:  "revision",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
						},
					},
				},
				TemplateRef: &workflowsv1.TemplateRef{
					Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
					Template:     workflowTemplates.GitHubCheckStartTemplate.Name,
					ClusterScope: true,
				},
			}
			initialDAGTasks = append(initialDAGTasks, initialDAGTask)

		case *v1alpha1.GiteaPullRequestTrigger:

			if triggerType == "" {
				triggerType = prTriggerType
			} else if triggerType != prTriggerType {
				return nil, "", fmt.Errorf("trigger types cannot be both Gitea %s and %s", prTriggerType, commitTriggerType)
			}

			initialDAGTask := workflowsv1.DAGTask{
				Name: triggerNodeName,
				Arguments: workflowsv1.Arguments{
					Parameters: []workflowsv1.Parameter{
						{
							Name:  "repo-short",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo-short}}"),
						},
						{
							Name:  "event-type",
							Value: workflowsv1.AnyStringPtr(triggerType),
						},
						{
							Name:  "revision",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
						},
					},
				},
				TemplateRef: &workflowsv1.TemplateRef{
					Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
					Template:     workflowTemplates.GiteaStatusStartTemplate.Name,
					ClusterScope: true,
				},
			}
			initialDAGTasks = append(initialDAGTasks, initialDAGTask)

		case *v1alpha1.GiteaPushTrigger:

			if triggerType == "" {
				triggerType = commitTriggerType
			} else if triggerType != commitTriggerType {
				return nil, "", fmt.Errorf("trigger types cannot be both Gitea %s and %s", prTriggerType, commitTriggerType)
			}

			initialDAGTask := workflowsv1.DAGTask{
				Name: triggerNodeName,
				Arguments: workflowsv1.Arguments{
					Parameters: []workflowsv1.Parameter{
						{
							Name:  "repo-short",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo-short}}"),
						},
						{
							Name:  "event-type",
							Value: workflowsv1.AnyStringPtr(triggerType),
						},
						{
							Name:  "revision",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
						},
					},
				},
				TemplateRef: &workflowsv1.TemplateRef{
					Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
					Template:     workflowTemplates.GiteaStatusStartTemplate.Name,
					ClusterScope: true,
				},
			}
			initialDAGTasks = append(initialDAGTasks, initialDAGTask)

		default:
			return nil, "", fmt.Errorf("unknown trigger type: %T", trigger)
		}
	}
	return initialDAGTasks, triggerType, nil
}

func getWorkflowTemplateDAGTasks(flowTriggers []v1alpha1base.BaseTrigger, flowSteps []v1alpha1base.BaseStep, workflowTemplates workflowtemplates.WorkflowTemplates) ([]workflowsv1.DAGTask, []workflowsv1.Template, string, error) {
	dagTasks, triggerType, err := getInitialDAGTasks(flowTriggers, workflowTemplates)
	if err != nil {
		return nil, nil, "", fmt.Errorf("failed to get initial dag tasks: %s", err)
	}

	stepsByName := make(map[string]v1alpha1base.BaseStep)
	for i := range flowSteps {
		stepsByName[flowSteps[i].GetStepName()] = flowSteps[i]
	}

	additionalTemplates := []workflowsv1.Template{}
	for i := range flowSteps {
		switch step := flowSteps[i].(type) {
		case *v1alpha1.DockerBuildTestStep:
			dagTask := workflowsv1.DAGTask{
				Name: *step.StepName,
				Arguments: workflowsv1.Arguments{
					Parameters: []workflowsv1.Parameter{
						{
							Name:  "repo",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo}}"),
						},
						{
							Name:  "revision",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
						},
						{
							Name:  "dockerfile-path",
							Value: workflowsv1.AnyStringPtr(*step.DockerfilePath),
						},
						{
							Name:  "docker-context-dir",
							Value: workflowsv1.AnyStringPtr(*step.DockerContextDir),
						},
						{
							Name:  "revision-ref",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision-ref}}"),
						},
						{
							Name:  "base-revision",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.base-revision}}"),
						},
						{
							Name:  "base-revision-ref",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.base-revision-ref}}"),
						},
						{
							Name:  "num-artifacts",
							Value: workflowsv1.AnyStringPtr(len(step.Artifacts)),
						},
					},
				},
				Depends: getDepends(step.DependsOn),
			}

			if len(step.Volumes) == 0 && len(step.VolumeMounts) == 0 && len(step.Artifacts) == 0 {
				dagTask.TemplateRef = &workflowsv1.TemplateRef{
					Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
					Template:     workflowTemplates.DockerBuildTestTemplate.Name,
					ClusterScope: true,
				}
				dagTasks = append(dagTasks, dagTask)
			} else {
				// From the Workflow, it is not possible to override the volume and
				// volumeMounts of the WorkflowTemplate, so generate the template here
				// This should be kept in sync with the workflowtemplates
				// See: https://github.com/argoproj/argo-workflows/issues/6677
				template := workflowTemplates.DockerBuildTestTemplate
				templateName := fmt.Sprintf("%s%d", template.Name, i)
				template.Name = templateName

				// Override (append) template volumes
				template.Volumes = slices.Concat(template.Volumes, step.Volumes)

				// Copy container pointer to modify VolumeMounts
				// The mounts should only be added to the "docker-build-diff-check-pr"
				// container, to avoid polluting the "docker-build" container
				templateContainerSetCopy := *template.ContainerSet
				template.ContainerSet = &templateContainerSetCopy

				templateContainersCopy := make([]workflowsv1.ContainerNode, len(template.ContainerSet.Containers))
				copy(templateContainersCopy, template.ContainerSet.Containers)
				template.ContainerSet.Containers = templateContainersCopy

				templateContainerCopy := template.ContainerSet.Containers[0]
				template.ContainerSet.Containers[0] = templateContainerCopy

				// Override (append) volume mounts
				template.ContainerSet.Containers[0].VolumeMounts = slices.Concat(
					template.ContainerSet.Containers[0].VolumeMounts,
					step.VolumeMounts,
				)

				// Override (append) artifacts
				var stepArtifacts []workflowsv1.Artifact
				for i := range step.Artifacts {
					stepArtifact := workflowsv1.Artifact{
						Name: fmt.Sprintf("artifact%d", i),
						Path: fmt.Sprintf("/artifacts%s", step.Artifacts[i].Path),
						S3: &workflowsv1.S3Artifact{
							Key: getArtifactKey(step.Artifacts[i].Key),
						},
						Optional: step.Artifacts[i].Optional != nil && *step.Artifacts[i].Optional,
					}
					stepArtifacts = append(stepArtifacts, stepArtifact)
				}
				template.Outputs.Artifacts = slices.Concat(template.Outputs.Artifacts, stepArtifacts)

				// Add inline template
				additionalTemplates = append(additionalTemplates, template)

				dagTask.Template = templateName
				dagTasks = append(dagTasks, dagTask)
			}
		case *v1alpha1.DockerBuildTestPublishStep:
			dagTask := workflowsv1.DAGTask{
				Name: *step.StepName,
				Arguments: workflowsv1.Arguments{
					Parameters: []workflowsv1.Parameter{
						{
							Name:  "repo",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo}}"),
						},
						{
							Name:  "revision",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
						},
						{
							Name:  "revision-ref",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision-ref}}"),
						},
						{
							Name:  "dockerfile-path",
							Value: workflowsv1.AnyStringPtr(*step.DockerfilePath),
						},
						{
							Name:  "docker-context-dir",
							Value: workflowsv1.AnyStringPtr(*step.DockerContextDir),
						},
						{
							Name:  "image-repo",
							Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo-short}}"),
						},
						{
							Name:  "dockerfile-dir",
							Value: workflowsv1.AnyStringPtr(getDockerfileDir(*step.DockerfilePath)),
						},
						{
							Name:  "num-artifacts",
							Value: workflowsv1.AnyStringPtr(len(step.Artifacts)),
						},
					},
				},
				Depends: getDepends(step.DependsOn),
			}
			if len(step.Volumes) == 0 && len(step.VolumeMounts) == 0 && len(step.Artifacts) == 0 {
				dagTask.TemplateRef = &workflowsv1.TemplateRef{
					Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
					Template:     workflowTemplates.DockerBuildTestPublishTemplate.Name,
					ClusterScope: true,
				}
				dagTasks = append(dagTasks, dagTask)
			} else {
				// From the Workflow, it is not possible to override the volume and
				// volumeMounts of the WorkflowTemplate, so generate the template here
				// This should be kept in sync with the workflowtemplates
				// See: https://github.com/argoproj/argo-workflows/issues/6677
				template := workflowTemplates.DockerBuildTestPublishTemplate
				templateName := fmt.Sprintf("%s%d", template.Name, i)
				template.Name = templateName

				// Override (append) template volumes
				template.Volumes = slices.Concat(template.Volumes, step.Volumes)

				// Copy container pointer to modify VolumeMounts
				// The mounts should only be added to the "docker-build-diff-check-commit"
				// container, to avoid polluting the "docker-build" container
				templateContainerSetCopy := *template.ContainerSet
				template.ContainerSet = &templateContainerSetCopy

				templateContainersCopy := make([]workflowsv1.ContainerNode, len(template.ContainerSet.Containers))
				copy(templateContainersCopy, template.ContainerSet.Containers)
				template.ContainerSet.Containers = templateContainersCopy

				templateContainerCopy := template.ContainerSet.Containers[0]
				template.ContainerSet.Containers[0] = templateContainerCopy

				// Override (append) volume mounts
				template.ContainerSet.Containers[0].VolumeMounts = slices.Concat(
					template.ContainerSet.Containers[0].VolumeMounts,
					step.VolumeMounts,
				)

				// Override (append) artifacts
				var stepArtifacts []workflowsv1.Artifact
				for i := range step.Artifacts {
					stepArtifact := workflowsv1.Artifact{
						Name: fmt.Sprintf("artifact%d", i),
						Path: fmt.Sprintf("/artifacts%s", step.Artifacts[i].Path),
						S3: &workflowsv1.S3Artifact{
							Key: getArtifactKey(step.Artifacts[i].Key),
						},
						Optional: step.Artifacts[i].Optional != nil && *step.Artifacts[i].Optional,
					}
					stepArtifacts = append(stepArtifacts, stepArtifact)
				}
				template.Outputs.Artifacts = slices.Concat(template.Outputs.Artifacts, stepArtifacts)

				// Add inline template
				additionalTemplates = append(additionalTemplates, template)

				dagTask.Template = templateName
				dagTasks = append(dagTasks, dagTask)
			}
		case *v1alpha1.ArgoCDStep:
			dockerfilePath, err := getDockerfilePathDependency(*step.StepName, stepsByName)
			if err != nil {
				return nil, nil, "", fmt.Errorf("error finding dockerfile dependency for step %s: %s", *step.StepName, err)
			}
			dockerfileDir := getDockerfileDir(dockerfilePath)

			repoOrg, repoName, err := gitutil.GetRepoOrgName(step.RepoUrl)
			if err != nil {
				return nil, nil, "", fmt.Errorf("error parsing argocd step repo url %s: %s", step.RepoUrl, err)
			}

			argocdAppName := appbuilder.GetAppName(repoName, step.RepoPath)

			for i := range flowTriggers {
				switch trigger := flowTriggers[i].(type) {
				case *v1alpha1.GitHubPullRequestTrigger, *v1alpha1.GitHubPushTrigger:
					dagTask := workflowsv1.DAGTask{
						Name: *step.StepName,
						Arguments: workflowsv1.Arguments{
							Parameters: []workflowsv1.Parameter{
								{
									Name:  "deploy-repo",
									Value: workflowsv1.AnyStringPtr(step.RepoUrl),
								},
								{
									Name:  "deploy-revision",
									Value: workflowsv1.AnyStringPtr(*step.BaseRef),
								},
								{
									Name:  "resource-path",
									Value: workflowsv1.AnyStringPtr(step.RepoPath),
								},
								{
									Name:  "image-repo",
									Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo-short}}"),
								},
								{
									Name:  "build-revision",
									Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
								},
								{
									Name:  "dockerfile-dir",
									Value: workflowsv1.AnyStringPtr(dockerfileDir),
								},
								{
									Name: "argocd-app-namespace",
									// The repo org and application namespace match
									Value: workflowsv1.AnyStringPtr(repoOrg),
								},
								{
									Name:  "argocd-app-name",
									Value: workflowsv1.AnyStringPtr(argocdAppName),
								},
							},
						},
						TemplateRef: &workflowsv1.TemplateRef{
							Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
							Template:     workflowTemplates.ArgoCDGithubTemplate.Name,
							ClusterScope: true,
						},
						Depends: getDepends(step.DependsOn),
						When:    getWhen(*step.StepName, stepsByName),
					}
					dagTasks = append(dagTasks, dagTask)
				case *v1alpha1.GiteaPullRequestTrigger, *v1alpha1.GiteaPushTrigger:
					dagTask := workflowsv1.DAGTask{
						Name: *step.StepName,
						Arguments: workflowsv1.Arguments{
							Parameters: []workflowsv1.Parameter{
								{
									Name:  "deploy-repo",
									Value: workflowsv1.AnyStringPtr(step.RepoUrl),
								},
								{
									Name:  "deploy-revision",
									Value: workflowsv1.AnyStringPtr(*step.BaseRef),
								},
								{
									Name:  "resource-path",
									Value: workflowsv1.AnyStringPtr(step.RepoPath),
								},
								{
									Name:  "image-repo",
									Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo-short}}"),
								},
								{
									Name:  "build-revision",
									Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
								},
								{
									Name:  "dockerfile-dir",
									Value: workflowsv1.AnyStringPtr(dockerfileDir),
								},
								{
									Name: "argocd-app-namespace",
									// The repo org and application namespace match
									Value: workflowsv1.AnyStringPtr(repoOrg),
								},
								{
									Name:  "argocd-app-name",
									Value: workflowsv1.AnyStringPtr(argocdAppName),
								},
							},
						},
						TemplateRef: &workflowsv1.TemplateRef{
							Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
							Template:     workflowTemplates.ArgoCDGiteaTemplate.Name,
							ClusterScope: true,
						},
						Depends: getDepends(step.DependsOn),
						When:    getWhen(*step.StepName, stepsByName),
					}
					dagTasks = append(dagTasks, dagTask)
				default:
					return nil, nil, "", fmt.Errorf("unknown trigger type for ArgoCDStep %s: %T", *step.StepName, trigger)
				}
			}

		case *v1alpha1.GitHubCreatePrStep:
			dockerfilePath, err := getDockerfilePathDependency(*step.StepName, stepsByName)
			if err != nil {
				return nil, nil, "", fmt.Errorf("error finding dockerfile dependency for step %s: %s", *step.StepName, err)
			}
			dockerfileDir := getDockerfileDir(dockerfilePath)

			repoOrg, repoName, err := gitutil.GetRepoOrgName(step.RepoUrl)
			if err != nil {
				return nil, nil, "", fmt.Errorf("error parsing create pr step repo url %s: %s", step.RepoUrl, err)
			}

			for i := range flowTriggers {
				switch trigger := flowTriggers[i].(type) {
				case *v1alpha1.GitHubPullRequestTrigger, *v1alpha1.GitHubPushTrigger:
					dagTask := workflowsv1.DAGTask{
						Name: *step.StepName,
						Arguments: workflowsv1.Arguments{
							Parameters: []workflowsv1.Parameter{
								{
									Name:  "target-repo",
									Value: workflowsv1.AnyStringPtr(step.RepoUrl),
								},
								{
									Name:  "target-repo-short-name",
									Value: workflowsv1.AnyStringPtr(fmt.Sprintf("%s/%s", repoOrg, repoName)),
								},
								{
									Name:  "target-branch",
									Value: workflowsv1.AnyStringPtr(*step.BaseRef),
								},
								{
									Name:  "file-paths",
									Value: workflowsv1.AnyStringPtr(strings.Join(step.FilePaths, " ")),
								},
								{
									Name:  "image-repo",
									Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo-short}}"),
								},
								{
									Name:  "build-revision",
									Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
								},
								{
									Name:  "dockerfile-dir",
									Value: workflowsv1.AnyStringPtr(dockerfileDir),
								},
							},
						},
						TemplateRef: &workflowsv1.TemplateRef{
							Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
							Template:     workflowTemplates.GitHubCreatePrTemplate.Name,
							ClusterScope: true,
						},
						Depends: getDepends(step.DependsOn),
						When:    getWhen(*step.StepName, stepsByName),
					}
					dagTasks = append(dagTasks, dagTask)
				case *v1alpha1.GiteaPullRequestTrigger, *v1alpha1.GiteaPushTrigger:
					dagTask := workflowsv1.DAGTask{
						Name: *step.StepName,
						Arguments: workflowsv1.Arguments{
							Parameters: []workflowsv1.Parameter{
								{
									Name:  "target-repo",
									Value: workflowsv1.AnyStringPtr(step.RepoUrl),
								},
								{
									Name:  "target-repo-short-name",
									Value: workflowsv1.AnyStringPtr(fmt.Sprintf("%s/%s", repoOrg, repoName)),
								},
								{
									Name:  "target-branch",
									Value: workflowsv1.AnyStringPtr(*step.BaseRef),
								},
								{
									Name:  "file-paths",
									Value: workflowsv1.AnyStringPtr(strings.Join(step.FilePaths, " ")),
								},
								{
									Name:  "image-repo",
									Value: workflowsv1.AnyStringPtr("{{inputs.parameters.repo-short}}"),
								},
								{
									Name:  "build-revision",
									Value: workflowsv1.AnyStringPtr("{{inputs.parameters.revision}}"),
								},
								{
									Name:  "dockerfile-dir",
									Value: workflowsv1.AnyStringPtr(dockerfileDir),
								},
							},
						},
						TemplateRef: &workflowsv1.TemplateRef{
							Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
							Template:     workflowTemplates.GiteaCreatePrTemplate.Name,
							ClusterScope: true,
						},
						Depends: getDepends(step.DependsOn),
						When:    getWhen(*step.StepName, stepsByName),
					}
					dagTasks = append(dagTasks, dagTask)
				default:
					return nil, nil, "", fmt.Errorf("unknown trigger type for GitHubCreatePrStep %s: %T", *step.StepName, trigger)
				}
			}
		default:
			return nil, nil, "", fmt.Errorf("unknown Flow step type: %T", step)
		}
	}
	return dagTasks, additionalTemplates, triggerType, nil
}

func getFinalDAGTask(flowTriggers []v1alpha1base.BaseTrigger, triggerType string, workflowTemplates workflowtemplates.WorkflowTemplates) (workflowsv1.LifecycleHook, error) {
	if len(flowTriggers) != 1 {
		return workflowsv1.LifecycleHook{}, fmt.Errorf("unsupported number of triggers: %d", len(flowTriggers))
	}

	for i := range flowTriggers {
		switch trigger := flowTriggers[i].(type) {
		case *v1alpha1.GitHubPullRequestTrigger, *v1alpha1.GitHubPushTrigger:
			return workflowsv1.LifecycleHook{
				Arguments: workflowsv1.Arguments{
					Parameters: []workflowsv1.Parameter{
						{
							Name:  "repo-short",
							Value: workflowsv1.AnyStringPtr("{{workflow.parameters.repo-short}}"),
						},
						{
							Name:  "event-type",
							Value: workflowsv1.AnyStringPtr(triggerType),
						},
						{
							Name:  "check-run-id",
							Value: workflowsv1.AnyStringPtr("{{workflow.outputs.parameters.check-run-id}}"),
						},
						{
							Name:  "workflow-status",
							Value: workflowsv1.AnyStringPtr("{{workflow.status}}"),
						},
					},
				},
				TemplateRef: &workflowsv1.TemplateRef{
					Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
					Template:     workflowTemplates.GitHubCheckCompleteTemplate.Name,
					ClusterScope: true,
				},
			}, nil
		case *v1alpha1.GiteaPullRequestTrigger, *v1alpha1.GiteaPushTrigger:
			return workflowsv1.LifecycleHook{
				Arguments: workflowsv1.Arguments{
					Parameters: []workflowsv1.Parameter{
						{
							Name:  "repo-short",
							Value: workflowsv1.AnyStringPtr("{{workflow.parameters.repo-short}}"),
						},
						{
							Name:  "event-type",
							Value: workflowsv1.AnyStringPtr(triggerType),
						},
						{
							Name:  "revision",
							Value: workflowsv1.AnyStringPtr("{{workflow.parameters.revision}}"),
						},
						{
							Name:  "workflow-status",
							Value: workflowsv1.AnyStringPtr("{{workflow.status}}"),
						},
					},
				},
				TemplateRef: &workflowsv1.TemplateRef{
					Name:         workflowTemplates.CICDTemplate.ObjectMeta.Name,
					Template:     workflowTemplates.GiteaCheckCompleteTemplate.Name,
					ClusterScope: true,
				},
			}, nil
		default:
			return workflowsv1.LifecycleHook{}, fmt.Errorf("unknown trigger type: %T", trigger)
		}
	}
	return workflowsv1.LifecycleHook{}, fmt.Errorf("unsupported number of triggers (unreachable): %d", len(flowTriggers))
}

// Get the dockerfile dependency for the specified step.
// In the long term, there may be a more efficient solution
func getDockerfilePathDependency(initialStepName string, stepsByName map[string]v1alpha1base.BaseStep) (string, error) {
	initialStep := stepsByName[initialStepName]

	dependencies := make([]string, len(initialStep.GetDependsOn()))
	copy(dependencies, initialStep.GetDependsOn())

	visited := make(map[string]bool)
	dockerfilePath := ""
	for len(dependencies) > 0 {
		dependency := dependencies[0]
		dependencies = dependencies[1:]

		if !visited[dependency] {
			visited[dependency] = true
			switch step := stepsByName[dependency].(type) {
			case *v1alpha1.DockerBuildTestPublishStep:
				if dockerfilePath != "" {
					return "", fmt.Errorf("found multiple dockerfile paths for step: %s", initialStepName)
				}
				dockerfilePath = *step.DockerfilePath
			}
			dependencies = append(dependencies, stepsByName[dependency].GetDependsOn()...)
		}
	}

	if dockerfilePath == "" {
		return "", fmt.Errorf("did not find dockerfile path for step: %s", initialStepName)
	}

	return dockerfilePath, nil
}

// The dockerfileDir is used as a suffix in the image repo. The full image
// format is: <registry><repo-short><dockerfile-dir>:<revision>
func getDockerfileDir(dockerfilePath string) string {
	dir, file := filepath.Split(dockerfilePath)
	// Usually, file is simply "Dockerfile", but attempt to handle other conventions
	file = strings.ToLower(file)
	file = strings.ReplaceAll(file, "dockerfile", "")
	file = strings.Trim(file, " .-_")
	if file == "" && dir == "" {
		return ""
	}
	if dir == "" {
		return "/" + file
	}
	if !strings.HasPrefix(dir, "/") {
		dir = "/" + dir
	}
	if file == "" {
		return strings.TrimRight(dir, "/")
	}
	return dir + file
}

// Get the "when" field for the specified step.
// In the long term, there may be a more efficient solution
func getWhen(initialStepName string, stepsByName map[string]v1alpha1base.BaseStep) string {
	initialStep := stepsByName[initialStepName]
	initialDependsOn := initialStep.GetDependsOn()
	whenDeps := make([]string, 0, len(initialDependsOn))
	for _, dependency := range initialDependsOn {
		switch step := stepsByName[dependency].(type) {
		case *v1alpha1.DockerBuildTestPublishStep:
			whenDeps = append(whenDeps, fmt.Sprintf(
				"{{tasks.%s.outputs.parameters.jettison-deploy-step-status}} != Skipped",
				*step.StepName,
			))
		case *v1alpha1.DockerBuildTestStep:
			whenDeps = append(whenDeps, fmt.Sprintf(
				"{{tasks.%s.outputs.parameters.jettison-deploy-step-status}} != Skipped",
				*step.StepName,
			))
		case *v1alpha1.ArgoCDStep:
			whenDeps = append(whenDeps, fmt.Sprintf(
				"{{tasks.%s.outputs.parameters.jettison-deploy-step-status}} != Skipped",
				*step.StepName,
			))
		}
	}
	return strings.Join(whenDeps, " && ")
}

// Convert the "dependsOn" field set in the Flow to the "depends" field
// set in the Workflow. See:
// https://argo-workflows.readthedocs.io/en/latest/enhanced-depends-logic/
func getDepends(dependsOn []string) string {
	n := len(dependsOn)
	if n == 0 {
		return ""
	}

	succeededDependsOn := make([]string, n)
	for i, d := range dependsOn {
		succeededDependsOn[i] = fmt.Sprintf("%s.Succeeded", d)
	}

	return strings.Join(succeededDependsOn, " && ")
}

// Get the key that will be specified for the artifact
// See https://argo-workflows.readthedocs.io/en/latest/key-only-artifacts/
func getArtifactKey(key string) string {
	return fmt.Sprintf("%s/%s", artifactKeyPrefix, key)
}
