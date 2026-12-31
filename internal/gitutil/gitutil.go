package gitutil

import (
	"fmt"
	"strings"
)

const (
	githubPrefix = "https://github.com/"
	giteaPrefix  = "http://gitea.gitea:3000/"
	gitSuffix    = ".git"
)

func GetRepoOrgName(repoUrl string) (string, string, error) {

	repoUrl, found := strings.CutSuffix(repoUrl, gitSuffix)
	if !found {
		return "", "", fmt.Errorf("invalid repoUrl suffix: %s", repoUrl)
	}

	// Currently, only GitHub and Gitea urls are supported
	repoPath, found := strings.CutPrefix(repoUrl, githubPrefix)
	if !found {
		repoPath, found = strings.CutPrefix(repoUrl, giteaPrefix)
		if !found {
			return "", "", fmt.Errorf("invalid repoUrl prefix: %s", repoUrl)
		}
	}

	repoUrlParts := strings.Split(repoPath, "/")
	if len(repoUrlParts) != 2 {
		return "", "", fmt.Errorf("invalid repoUrl path: %s", repoUrl)
	}
	repoOrg := repoUrlParts[0]
	repoName := repoUrlParts[1]
	return repoOrg, repoName, nil
}

func GetSourceRepoGlobs(repoOrg string) []string {
	githubSourceRepoGlob := fmt.Sprintf("%s%s/*", githubPrefix, repoOrg)
	giteaSourceRepoGlob := fmt.Sprintf("%s%s/*", giteaPrefix, repoOrg)
	sourceRepoGlobs := []string{githubSourceRepoGlob, giteaSourceRepoGlob}
	return sourceRepoGlobs
}

func ValidateGithubRepoUrl(repoUrl string) error {
	repoUrl, found := strings.CutSuffix(repoUrl, gitSuffix)
	if !found {
		return fmt.Errorf("invalid repoUrl suffix: %s", repoUrl)
	}
	repoPath, found := strings.CutPrefix(repoUrl, githubPrefix)
	if !found {
		return fmt.Errorf("invalid repoUrl prefix: %s", repoUrl)
	}

	repoUrlParts := strings.Split(repoPath, "/")
	if len(repoUrlParts) != 2 {
		return fmt.Errorf("invalid repoUrl path: %s", repoUrl)
	}

	return nil
}

func ValidateGiteaRepoUrl(repoUrl string) error {
	repoUrl, found := strings.CutSuffix(repoUrl, gitSuffix)
	if !found {
		return fmt.Errorf("invalid repoUrl suffix: %s", repoUrl)
	}
	repoPath, found := strings.CutPrefix(repoUrl, giteaPrefix)
	if !found {
		return fmt.Errorf("invalid repoUrl prefix: %s", repoUrl)
	}

	repoUrlParts := strings.Split(repoPath, "/")
	if len(repoUrlParts) != 2 {
		return fmt.Errorf("invalid repoUrl path: %s", repoUrl)
	}

	return nil
}
