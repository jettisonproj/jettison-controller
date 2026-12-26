package gitutil_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jettisonproj/jettison-controller/internal/gitutil"
)

func TestGetGithubRepoOrgName(t *testing.T) {
	testCases := []struct {
		name             string
		repoUrl          string
		expectedRepoOrg  string
		expectedRepoName string
	}{
		{
			"TestGetGithubRepoOrgNameWithSuffix",
			"https://github.com/jettisonproj/jettison-controller.git",
			"jettisonproj",
			"jettison-controller",
		},
		{
			"TestGetGithubRepoOrgNameWithoutSuffix",
			"https://github.com/jettisonproj/jettison-controller",
			"jettisonproj",
			"jettison-controller",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			repoOrg, repoName, err := gitutil.GetGithubRepoOrgName(tc.repoUrl)
			require.Nilf(t, err, "error getting repo org name")
			require.Equalf(t, tc.expectedRepoOrg, repoOrg, "unexpected repo org")
			require.Equalf(t, tc.expectedRepoName, repoName, "unexpected repo name")
		})
	}
}

func TestGetSourceRepoGlobs(t *testing.T) {
	sourceRepoGlobs := gitutil.GetSourceRepoGlobs("jettisonproj")
	require.Equalf(
		t,
		[]string{
			"https://github.com/jettisonproj/*",
			"http://gitea.gitea:3000/jettisonproj/*",
		},
		sourceRepoGlobs,
		"unexpected source repo globs",
	)
}
