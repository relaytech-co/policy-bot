// Copyright 2018 Palantir Technologies, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package pull

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"testing"
	"time"

	"github.com/google/go-github/v92/github"
	"github.com/shurcooL/githubv4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChangedFiles(t *testing.T) {
	rp := &ResponsePlayer{}
	filesRule := rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/pulls/123/files"),
		"testdata/responses/pull_files.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	files, err := ctx.ChangedFiles()
	require.NoError(t, err)

	require.Len(t, files, 5, "incorrect number of files")
	assert.Equal(t, 2, filesRule.Count, "no http request was made")

	assert.Equal(t, "path/foo.txt", files[0].Filename)
	assert.Equal(t, FileAdded, files[0].Status)

	assert.Equal(t, "path/bar.txt", files[1].Filename)
	assert.Equal(t, FileDeleted, files[1].Status)

	assert.Equal(t, "README.md", files[2].Filename)
	assert.Equal(t, FileModified, files[2].Status)

	assert.Equal(t, "path/old.txt", files[3].Filename)
	assert.Equal(t, FileDeleted, files[3].Status)
	assert.Equal(t, 0, files[3].Additions)
	assert.Equal(t, 0, files[3].Deletions)

	assert.Equal(t, "path/new.txt", files[4].Filename)
	assert.Equal(t, FileAdded, files[4].Status)
	assert.Equal(t, 2, files[4].Additions)
	assert.Equal(t, 4, files[4].Deletions)

	// verify that the file list is cached
	files, err = ctx.ChangedFiles()
	require.NoError(t, err)

	require.Len(t, files, 5, "incorrect number of files")
	assert.Equal(t, 2, filesRule.Count, "cached files were not used")
}

func TestChangedFilesExceedsLimit(t *testing.T) {
	rp := &ResponsePlayer{}
	rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/pulls/123/files"),
		"testdata/responses/pull_files.yml",
	)
	rp.AddRule(
		GraphQLNodePrefixMatcher("repository.pullRequest.changedFiles"),
		"testdata/responses/pull_changed_files_exceeds_limit.yml",
	)

	pr := defaultTestPR()
	*pr.ChangedFiles = 3001

	ctx := makeContext(t, rp, pr, nil)

	_, err := ctx.ChangedFiles()
	assert.Equal(t, 3001, pr.GetChangedFiles())
	assert.Contains(t, err.Error(), "number of changed files (3001) exceeds limit (3000)")
}

func TestChangedFilesNoFiles(t *testing.T) {
	rp := &ResponsePlayer{}
	filesRule := rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/pulls/123/files"),
		"testdata/responses/pull_no_files.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	files, err := ctx.ChangedFiles()
	require.NoError(t, err)

	require.Len(t, files, 0, "incorrect number of files")
	assert.Equal(t, 1, filesRule.Count, "no http request was made")

	// verify that the file list is cached
	files, err = ctx.ChangedFiles()
	require.NoError(t, err)

	require.Len(t, files, 0, "incorrect number of files")
	assert.Equal(t, 1, filesRule.Count, "cached files were not used")
}

func TestCommits(t *testing.T) {
	rp := &ResponsePlayer{}
	dataRule := rp.AddRule(
		GraphQLNodePrefixMatcher("repository.pullRequest.commits"),
		"testdata/responses/pull_commits_comments_reviews.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	commits, err := ctx.Commits()
	require.NoError(t, err)

	require.Len(t, commits, 3, "incorrect number of commits")
	assert.Equal(t, 2, dataRule.Count, "incorrect number of http requests")

	assert.Equal(t, "a6f3f69b64eaafece5a0d854eb4af11c0d64394c", commits[0].SHA)
	assert.Equal(t, "mhaypenny", commits[0].Author)
	assert.Equal(t, "mhaypenny", commits[0].Committer)
	assert.Nil(t, commits[0].Signature)

	assert.Equal(t, "1fc89f1cedf8e3f3ce516ab75b5952295c8ea5e9", commits[1].SHA)
	assert.Equal(t, "mhaypenny", commits[1].Author)
	assert.Equal(t, "mhaypenny", commits[1].Committer)
	assert.Nil(t, commits[1].Signature)

	assert.Equal(t, "e05fcae367230ee709313dd2720da527d178ce43", commits[2].SHA)
	assert.Equal(t, "ttest", commits[2].Author)
	assert.Equal(t, "mhaypenny", commits[2].Committer)

	// verify that the signature was handled correctly
	assert.NotNil(t, commits[2].Signature)
	assert.Equal(t, "3AA5C34371567BD2", commits[2].Signature.KeyID)
	assert.Equal(t, "mhaypenny", commits[2].Signature.Signer)
	assert.True(t, commits[2].Signature.IsValid)

	// verify that the commit list is cached
	commits, err = ctx.Commits()
	require.NoError(t, err)

	require.Len(t, commits, 3, "incorrect number of commits")
	assert.Equal(t, 2, dataRule.Count, "cached commits were not used")
}

func TestReviews(t *testing.T) {
	rp := &ResponsePlayer{}
	dataRule := rp.AddRule(
		GraphQLNodePrefixMatcher("repository.pullRequest.reviews"),
		"testdata/responses/pull_commits_comments_reviews.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	reviews, err := ctx.Reviews()
	require.NoError(t, err)

	require.Len(t, reviews, 3, "incorrect number of reviews")
	assert.Equal(t, 2, dataRule.Count, "no http request was made")

	expectedTime, err := time.Parse(time.RFC3339, "2018-06-27T20:33:26Z")
	assert.NoError(t, err)

	assert.Equal(t, "mhaypenny", reviews[0].Author)
	assert.Equal(t, expectedTime, reviews[0].CreatedAt)
	assert.Equal(t, expectedTime, reviews[0].LastEditedAt)
	assert.Equal(t, ReviewChangesRequested, reviews[0].State)
	assert.Equal(t, "", reviews[0].Body)

	assert.Equal(t, "bkeyes", reviews[1].Author)
	assert.Equal(t, expectedTime.Add(time.Second), reviews[1].CreatedAt)
	assert.Equal(t, expectedTime.Add(time.Second), reviews[1].LastEditedAt)
	assert.Equal(t, ReviewApproved, reviews[1].State)
	assert.Equal(t, "the body", reviews[1].Body)

	assert.Equal(t, "jgiannuzzi", reviews[2].Author)
	assert.Equal(t, expectedTime.Add(-4*time.Second).Add(5*time.Minute), reviews[2].CreatedAt)
	assert.Equal(t, expectedTime.Add(-4*time.Second).Add(5*time.Minute), reviews[2].LastEditedAt)
	assert.Equal(t, ReviewCommented, reviews[2].State)
	assert.Equal(t, "A review comment", reviews[2].Body)

	// verify that the review list is cached
	reviews, err = ctx.Reviews()
	require.NoError(t, err)

	require.Len(t, reviews, 3, "incorrect number of reviews")
	assert.Equal(t, 2, dataRule.Count, "cached reviews were not used")
}

func TestNoReviews(t *testing.T) {
	rp := &ResponsePlayer{}
	dataRule := rp.AddRule(
		GraphQLNodePrefixMatcher("repository.pullRequest.reviews"),
		"testdata/responses/pull_no_reviews.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	reviews, err := ctx.Reviews()
	require.NoError(t, err)
	require.Empty(t, reviews, "incorrect number of reviews")
	assert.Equal(t, 2, dataRule.Count, "incorrect number of queries")

	// verify that the review list is cached
	reviews, err = ctx.Reviews()
	require.NoError(t, err)

	assert.Empty(t, reviews, "incorrect number of reviews")
	assert.Equal(t, 2, dataRule.Count, "cached reviews were not used")
}

func TestBody(t *testing.T) {
	rp := &ResponsePlayer{}
	rp.AddRule(
		GraphQLNodePrefixMatcher("repository.pullRequest"),
		"testdata/responses/pull_body.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	prBody, err := ctx.Body()
	require.NoError(t, err)

	expectedTime, err := time.Parse(time.RFC3339, "2018-01-12T00:11:50Z")
	assert.NoError(t, err)

	assert.Equal(t, "/no-platform", prBody.Body)
	assert.Equal(t, "agirlnamedsophia", prBody.Author)
	assert.Equal(t, expectedTime, prBody.CreatedAt)
	assert.Equal(t, expectedTime, prBody.LastEditedAt)
}

func TestComments(t *testing.T) {
	rp := &ResponsePlayer{}
	dataRule := rp.AddRule(
		GraphQLNodePrefixMatcher("repository.pullRequest.comments"),
		"testdata/responses/pull_commits_comments_reviews.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	comments, err := ctx.Comments()
	require.NoError(t, err)

	require.Len(t, comments, 4, "incorrect number of comments")
	assert.Equal(t, 2, dataRule.Count, "incorrect number of queries")

	expectedTime, err := time.Parse(time.RFC3339, "2018-06-27T20:28:22Z")
	assert.NoError(t, err)

	assert.Equal(t, "bkeyes", comments[0].Author)
	assert.Equal(t, expectedTime, comments[0].CreatedAt)
	assert.Equal(t, expectedTime, comments[0].LastEditedAt)
	assert.Equal(t, ":+1:", comments[0].Body)

	assert.Equal(t, "mhaypenny", comments[1].Author)
	assert.Equal(t, expectedTime.Add(30*time.Second), comments[1].CreatedAt)
	assert.Equal(t, expectedTime.Add(30*time.Second), comments[1].LastEditedAt)
	assert.Equal(t, "I comment!", comments[1].Body)

	assert.Equal(t, "bulldozer[bot]", comments[2].Author)
	assert.Equal(t, expectedTime.Add(time.Minute), comments[2].CreatedAt)
	assert.Equal(t, expectedTime.Add(time.Minute), comments[2].LastEditedAt)
	assert.Equal(t, "I merge!", comments[2].Body)

	assert.Equal(t, "jgiannuzzi", comments[3].Author)
	assert.Equal(t, expectedTime.Add(10*time.Minute), comments[3].CreatedAt)
	assert.Equal(t, expectedTime.Add(10*time.Minute), comments[3].LastEditedAt)
	assert.Equal(t, "A review comment", comments[3].Body)

	// verify that the commit list is cached
	comments, err = ctx.Comments()
	require.NoError(t, err)

	require.Len(t, comments, 4, "incorrect number of comments")
	assert.Equal(t, 2, dataRule.Count, "cached comments were not used")
}

func TestNoComments(t *testing.T) {
	rp := &ResponsePlayer{}
	dataRule := rp.AddRule(
		GraphQLNodePrefixMatcher("repository.pullRequest.comments"),
		"testdata/responses/pull_no_comments.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	comments, err := ctx.Comments()
	require.NoError(t, err)
	require.Empty(t, comments, "incorrect number of comments")
	assert.Equal(t, 2, dataRule.Count, "incorrect number of queries")

	// verify that the commit list is cached
	comments, err = ctx.Comments()
	require.NoError(t, err)

	assert.Empty(t, comments, "incorrect number of comments")
	assert.Equal(t, 2, dataRule.Count, "cached comments were not used")
}

func TestIsTeamMember(t *testing.T) {
	rp := &ResponsePlayer{}
	yesRule1 := rp.AddRule(
		ExactPathMatcher("/orgs/testorg/teams/yes-team/memberships/mhaypenny"),
		"testdata/responses/membership_team123_mhaypenny.yml",
	)
	yesRule2 := rp.AddRule(
		ExactPathMatcher("/orgs/testorg/teams/yes-team/memberships/ttest"),
		"testdata/responses/membership_team123_ttest.yml",
	)
	noRule1 := rp.AddRule(
		ExactPathMatcher("/orgs/testorg/teams/no-team/memberships/mhaypenny"),
		"testdata/responses/membership_team456_mhaypenny.yml",
	)
	noRule2 := rp.AddRule(
		ExactPathMatcher("/orgs/testorg/teams/no-team/memberships/ttest"),
		"testdata/responses/membership_team456_ttest.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	isMember, err := ctx.IsTeamMember("testorg/yes-team", "mhaypenny")
	require.NoError(t, err)

	assert.True(t, isMember, "user is not a member")
	assert.Equal(t, 1, yesRule1.Count, "no http request was made")

	isMember, err = ctx.IsTeamMember("testorg/yes-team", "ttest")
	require.NoError(t, err)

	assert.True(t, isMember, "user is not a member")
	assert.Equal(t, 1, yesRule2.Count, "no http request was made")

	// not a member because missing from team
	isMember, err = ctx.IsTeamMember("testorg/no-team", "mhaypenny")
	require.NoError(t, err)

	assert.False(t, isMember, "user is a member")
	assert.Equal(t, 1, noRule1.Count, "no http request was made")

	// not a member because membership state is pending
	isMember, err = ctx.IsTeamMember("testorg/no-team", "ttest")
	require.NoError(t, err)

	assert.False(t, isMember, "user is a member")
	assert.Equal(t, 1, noRule2.Count, "no http request was made")

	// verify that team membership is cached
	isMember, err = ctx.IsTeamMember("testorg/yes-team", "mhaypenny")
	require.NoError(t, err)

	assert.True(t, isMember, "user is not a member")
	assert.Equal(t, 1, yesRule1.Count, "cached membership was not used")
}

func TestMixedCommitCommentReviewPaging(t *testing.T) {
	rp := &ResponsePlayer{}
	rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/pulls/123"),
		"testdata/responses/pull.yml",
	)
	dataRule := rp.AddRule(
		GraphQLNodePrefixMatcher("repository.pullRequest"),
		"testdata/responses/pull_commits_comments_reviews.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	commits, err := ctx.Commits()
	require.NoError(t, err)

	comments, err := ctx.Comments()
	require.NoError(t, err)

	reviews, err := ctx.Reviews()
	require.NoError(t, err)

	assert.Equal(t, 2, dataRule.Count, "too many requests were made loading paged data")
	assert.Len(t, commits, 3, "incorrect number of commits")
	assert.Len(t, comments, 4, "incorrect number of comments")
	assert.Len(t, reviews, 3, "incorrect number of reviews")
}

func TestIsOrgMember(t *testing.T) {
	rp := &ResponsePlayer{}
	yesRule := rp.AddRule(
		ExactPathMatcher("/orgs/testorg/members/mhaypenny"),
		"testdata/responses/membership_testorg_mhaypenny.yml",
	)
	noRule := rp.AddRule(
		ExactPathMatcher("/orgs/testorg/members/ttest"),
		"testdata/responses/membership_testorg_ttest.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	isMember, err := ctx.IsOrgMember("testorg", "mhaypenny")
	require.NoError(t, err)

	assert.True(t, isMember, "user is not a member")
	assert.Equal(t, 1, yesRule.Count, "no http request was made")

	isMember, err = ctx.IsOrgMember("testorg", "ttest")
	require.NoError(t, err)

	assert.False(t, isMember, "user is a member")
	assert.Equal(t, 1, noRule.Count, "no http request was made")

	// verify that org membership is cached
	isMember, err = ctx.IsOrgMember("testorg", "mhaypenny")
	require.NoError(t, err)

	assert.True(t, isMember, "user is not a member")
	assert.Equal(t, 1, yesRule.Count, "cached membership was not used")
}

func TestBranches(t *testing.T) {
	rp := &ResponsePlayer{}
	ctx := makeContext(t, rp, nil, nil)

	base, head := ctx.Branches()
	assert.Equal(t, "develop", base, "base branch was not correctly set")
	assert.Equal(t, "test-branch", head, "head branch was not correctly set")
}

func TestCrossRepoBranches(t *testing.T) {
	rp := &ResponsePlayer{}

	// change the source repo to a forked repo
	crossRepoPr := defaultTestPR()
	crossRepoPr.Head.Repo = &github.Repository{
		ID: new(int64(12345)),
		Owner: &github.User{
			Login: new("testorg2"),
		},
		Name: new("testrepofork"),
	}

	ctx := makeContext(t, rp, crossRepoPr, nil)

	base, head := ctx.Branches()
	assert.Equal(t, "develop", base, "cross-repo base branch was not correctly set")
	assert.Equal(t, "testorg2:test-branch", head, "cross-repo head branch was not correctly set")
}

func TestCollaboratorPermission(t *testing.T) {
	rp := &ResponsePlayer{}
	rule := rp.AddRule(
		GraphQLNodePrefixMatcher("repository.collaborators"),
		"testdata/responses/repo_collaborator_permission.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	p, err := ctx.CollaboratorPermission("direct-admin")
	require.NoError(t, err)
	assert.Equal(t, PermissionAdmin, p, "incorrect permission for direct-admin")
	assert.Equal(t, 1, rule.Count, "incorrect http request count")

	rule.Count = 0

	p, err = ctx.CollaboratorPermission("direct")
	require.NoError(t, err)
	assert.Equal(t, PermissionNone, p, "incorrect permission for missing user")
	assert.Equal(t, 2, rule.Count, "incorrect http request count")

	p, err = ctx.CollaboratorPermission("direct-admin")
	require.NoError(t, err)
	assert.Equal(t, PermissionAdmin, p, "incorrect permission for direct-admin")
	assert.Equal(t, 2, rule.Count, "cached data was not used on second request")

	p, err = ctx.CollaboratorPermission("team-maintain")
	require.NoError(t, err)
	assert.Equal(t, PermissionMaintain, p, "incorrect permission for team-maintain")
}

func TestRepositoryCollaborators(t *testing.T) {
	rp := &ResponsePlayer{}
	rp.AddRule(
		PathAndQueryMatcher{
			Path:  "/repos/testorg/testrepo/collaborators",
			Query: url.Values{"affiliation": []string{"direct"}, "per_page": []string{"100"}},
		},
		"testdata/responses/repo_collaborators_direct.yml",
	)
	rp.AddRule(
		PathAndQueryMatcher{
			Path:  "/repos/testorg/testrepo/collaborators",
			Query: url.Values{"affiliation": []string{"all"}, "per_page": []string{"100"}},
		},
		"testdata/responses/repo_collaborators_all.yml",
	)
	rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/teams"),
		"testdata/responses/repo_teams.yml",
	)
	rp.AddRule(
		ExactPathMatcher("/orgs/testorg/teams/maintainers/members"),
		"testdata/responses/repo_team_members_maintainers.yml",
	)
	rp.AddRule(
		ExactPathMatcher("/orgs/testorg/teams/admins/members"),
		"testdata/responses/repo_team_members_admins.yml",
	)

	ctx := makeContext(t, rp, nil, nil)

	collaborators, err := ctx.RepositoryCollaborators(PermissionNone)
	require.NoError(t, err)

	require.Len(t, collaborators, 8, "incorrect number of collaborators")
	sort.Slice(collaborators, func(i, j int) bool { return collaborators[i].Name < collaborators[j].Name })

	c0 := collaborators[0]
	assert.Equal(t, "direct-admin", c0.Name)
	assert.Equal(t, []CollaboratorPermission{
		{Permission: PermissionAdmin, ViaRepo: true},
	}, c0.Permissions)

	c1 := collaborators[1]
	assert.Equal(t, "direct-triage", c1.Name)
	assert.Equal(t, []CollaboratorPermission{
		{Permission: PermissionTriage, ViaRepo: true},
	}, c1.Permissions)

	c2 := collaborators[2]
	assert.Equal(t, "direct-write-team-maintain", c2.Name)
	assert.Equal(t, []CollaboratorPermission{
		{Permission: PermissionMaintain, ViaRepo: true},
		{Permission: PermissionWrite, ViaRepo: true},
	}, c2.Permissions)

	c3 := collaborators[3]
	assert.Equal(t, "org-owner", c3.Name)
	assert.Equal(t, []CollaboratorPermission{
		{Permission: PermissionAdmin, ViaRepo: false},
	}, c3.Permissions)

	c4 := collaborators[4]
	assert.Equal(t, "org-owner-team-maintain", c4.Name)
	assert.Equal(t, []CollaboratorPermission{
		{Permission: PermissionAdmin, ViaRepo: false},
		{Permission: PermissionMaintain, ViaRepo: true},
	}, c4.Permissions)

	c5 := collaborators[5]
	assert.Equal(t, "org-read", c5.Name)
	assert.Equal(t, []CollaboratorPermission{
		{Permission: PermissionRead, ViaRepo: false},
	}, c5.Permissions)

	c6 := collaborators[6]
	assert.Equal(t, "team-admin", c6.Name)
	assert.Equal(t, []CollaboratorPermission{
		{Permission: PermissionAdmin, ViaRepo: true},
	}, c6.Permissions)

	c7 := collaborators[7]
	assert.Equal(t, "team-maintain", c7.Name)
	assert.Equal(t, []CollaboratorPermission{
		{Permission: PermissionMaintain, ViaRepo: true},
	}, c7.Permissions)
}

func TestPushedAt(t *testing.T) {
	rp := &ResponsePlayer{}
	commitsRule := rp.AddRule(
		GraphQLNodePrefixMatcher("repository.pullRequest.commits"),
		"testdata/responses/pull_commits_comments_reviews.yml",
	)
	statusRuleA6F := rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/commits/a6f3f69b64eaafece5a0d854eb4af11c0d64394c/statuses"),
		"testdata/responses/repo_statuses_none.yml",
	)
	statusRule1FC := rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/commits/1fc89f1cedf8e3f3ce516ab75b5952295c8ea5e9/statuses"),
		"testdata/responses/repo_statuses_none.yml",
	)
	statusRuleE05 := rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/commits/e05fcae367230ee709313dd2720da527d178ce43/statuses"),
		"testdata/responses/repo_statuses_e05fcae367230ee709313dd2720da527d178ce43.yml",
	)

	expectedTime := time.Date(2020, 9, 30, 17, 30, 0, 0, time.UTC)

	gc := NewMockGlobalCache()
	ctx := makeContext(t, rp, nil, gc)

	t.Run("fromStatus", func(t *testing.T) {
		pushedAt, err := ctx.PushedAt("e05fcae367230ee709313dd2720da527d178ce43")
		require.NoError(t, err)

		assert.Equal(t, expectedTime, pushedAt, "incorrect pushed at for commit")
		assert.Equal(t, 3, statusRuleE05.Count, "incorrect http request count")
	})

	t.Run("fromCache", func(t *testing.T) {
		pushedAt, err := ctx.PushedAt("e05fcae367230ee709313dd2720da527d178ce43")
		require.NoError(t, err)

		assert.Equal(t, expectedTime, pushedAt, "incorrect pushed at for commit")
		assert.Equal(t, 3, statusRuleE05.Count, "incorrect http request count")

		cachedPushedAt := gc.PushedAt["1234:e05fcae367230ee709313dd2720da527d178ce43"]
		assert.Equal(t, expectedTime, cachedPushedAt, "incorrect value in global cache")
	})

	t.Run("fromBatch", func(t *testing.T) {
		pushedAt, err := ctx.PushedAt("a6f3f69b64eaafece5a0d854eb4af11c0d64394c")
		require.NoError(t, err)

		assert.Equal(t, expectedTime, pushedAt, "incorrect pushed at for commit")
		assert.Equal(t, 2, commitsRule.Count, "incorrect http request count")
		assert.Equal(t, 1, statusRuleA6F.Count, "incorrect http request count")
		assert.Equal(t, 1, statusRule1FC.Count, "incorrect http request count")
		assert.Equal(t, 3, statusRuleE05.Count, "incorrect http request count")
	})

	t.Run("fromBatchCache", func(t *testing.T) {
		pushedAt, err := ctx.PushedAt("a6f3f69b64eaafece5a0d854eb4af11c0d64394c")
		require.NoError(t, err)

		assert.Equal(t, expectedTime, pushedAt, "incorrect pushed at for commit")
		assert.Equal(t, 2, commitsRule.Count, "incorrect http request count")
		assert.Equal(t, 1, statusRuleA6F.Count, "incorrect http request count")
		assert.Equal(t, 1, statusRule1FC.Count, "incorrect http request count")
		assert.Equal(t, 3, statusRuleE05.Count, "incorrect http request count")
	})

	t.Run("fromGlobalCache", func(t *testing.T) {
		ctx := makeContext(t, rp, nil, gc)

		pushedAt, err := ctx.PushedAt("e05fcae367230ee709313dd2720da527d178ce43")
		require.NoError(t, err)

		assert.Equal(t, expectedTime, pushedAt, "incorrect pushed at for commit")
		assert.Equal(t, 3, statusRuleE05.Count, "incorrect http request count")
	})
}

func TestLatestWorkflowRunsNoRuns(t *testing.T) {
	rp := &ResponsePlayer{}
	noRunsRule := rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/actions/runs"),
		"testdata/responses/pull_no_workflow_runs.yml",
	)

	ctx := makeContext(t, rp, nil, nil)
	runs, err := ctx.LatestWorkflowRuns()
	require.NoError(t, err)

	assert.Len(t, runs, 0, "incorrect number of workflow runs")
	assert.Equal(t, 1, noRunsRule.Count, "incorrect http request count")
}

func TestLatestWorkflowRuns(t *testing.T) {
	rp := &ResponsePlayer{}
	runsRule := rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/actions/runs"),
		"testdata/responses/pull_workflow_runs.yml",
	)

	ctx := makeContext(t, rp, nil, nil)
	runs, err := ctx.LatestWorkflowRuns()
	require.NoError(t, err)

	assert.Len(t, runs, 3, "incorrect number of workflow runs")
	assert.ElementsMatch(t, runs[".github/workflows/a.yml"], []string{"success", "skipped"}, "incorrect conclusion for workflow run a")
	assert.ElementsMatch(t, runs[".github/workflows/b.yml"], []string{"failure"}, "incorrect conclusion for workflow run b")
	assert.ElementsMatch(t, runs[".github/workflows/c.yml"], []string{"cancelled"}, "incorrect conclusion for workflow run c")
	assert.Equal(t, 2, runsRule.Count, "incorrect http request count")

	// verify that workflow runs are cached
	runs, err = ctx.LatestWorkflowRuns()
	require.NoError(t, err)

	assert.Len(t, runs, 3, "incorrect number of workflow runs")
	assert.Equal(t, 2, runsRule.Count, "incorrect http request count")
}

func TestNewestWorkflowRuns(t *testing.T) {
	rp := &ResponsePlayer{}
	rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/actions/runs"),
		"testdata/responses/pull_workflow_runs.yml",
	)

	ctx := makeContext(t, rp, nil, nil)
	runs, err := ctx.NewestWorkflowRuns()
	require.NoError(t, err)

	conclusions := make(map[string][]string)
	for _, run := range runs {
		assert.NotZero(t, run.ID, "run of %s has no id", run.Path)
		conclusions[run.Path] = append(conclusions[run.Path], run.Conclusion)
	}
	assert.ElementsMatch(t, conclusions[".github/workflows/a.yml"], []string{"success", "skipped"})
	assert.ElementsMatch(t, conclusions[".github/workflows/b.yml"], []string{"failure"})
	assert.ElementsMatch(t, conclusions[".github/workflows/c.yml"], []string{"cancelled"})
}

func TestNewestWorkflowRunsKeepsUnfinishedRuns(t *testing.T) {
	rp := &ResponsePlayer{}
	rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/actions/runs"),
		"testdata/responses/pull_no_workflow_runs.yml",
	)

	ctx := makeContext(t, rp, nil, nil)
	ghc := ctx.(*GitHubContext)
	ghc.AddWorkflowRun(&github.WorkflowRun{
		ID: github.Ptr(int64(7)), HeadSHA: github.Ptr(ghc.HeadSHA()), Path: github.Ptr(".github/workflows/d.yml"),
		Event: github.Ptr("pull_request"), Status: github.Ptr("in_progress"),
	})

	conclusions, err := ghc.LatestWorkflowRuns()
	require.NoError(t, err)
	assert.Empty(t, conclusions, "an unfinished workflow is left out of the conclusions")

	runs, err := ghc.NewestWorkflowRuns()
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, int64(7), runs[0].ID)
	assert.Equal(t, "in_progress", runs[0].Status)
}

func TestLatestStatuses(t *testing.T) {
	pr := defaultTestPR()

	rp := &ResponsePlayer{}
	rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/commits/"+pr.Head.GetSHA()+"/status"),
		"testdata/responses/combined_status_for_ref.yml",
	)
	rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/commits/"+pr.Head.GetSHA()+"/check-runs"),
		"testdata/responses/check_runs_for_ref.yml",
	)

	ctx := makeContext(t, rp, pr, nil)
	statuses, err := ctx.LatestStatuses()
	require.NoError(t, err)

	assert.Len(t, statuses, 4, "incorrect number of statuses")
	assert.Equal(t, statuses["commit-status-a"], "success", "incorrect conclusion for 'commit-status-a' status")
	assert.Equal(t, statuses["commit-status-b"], "pending", "incorrect conclusion for 'commit-status-a' status")
	assert.Equal(t, statuses["check-run-a"], "success", "incorrect conclusion for 'check-run-a' status")
	assert.Equal(t, statuses["check-run-b"], "failure", "incorrect conclusion for 'check-run-b' status")
}

func makeContext(t *testing.T, rp *ResponsePlayer, pr *github.PullRequest, gc GlobalCache) Context {
	ctx := context.Background()
	baseURL := "http://github.localhost/"
	client, err := github.NewClient(
		github.WithHTTPClient(&http.Client{Transport: rp}),
		github.WithURLs(&baseURL, nil),
	)
	require.NoError(t, err, "failed to create github client")
	v4client := githubv4.NewClient(&http.Client{Transport: rp})

	mbrCtx := NewGitHubMembershipContext(ctx, client)
	if pr == nil {
		pr = defaultTestPR()
	}

	prctx, err := NewGitHubContext(ctx, mbrCtx, gc, client, v4client, Locator{
		Owner:  pr.GetBase().GetRepo().GetOwner().GetLogin(),
		Repo:   pr.GetBase().GetRepo().GetName(),
		Number: pr.GetNumber(),
		Value:  pr,
	})
	require.NoError(t, err, "failed to create github context")

	return prctx
}

func defaultTestPR() *github.PullRequest {
	return &github.PullRequest{
		Title:     new("test title"),
		State:     new("open"),
		Number:    new(123),
		CreatedAt: &github.Timestamp{Time: time.Date(2020, 9, 30, 17, 42, 10, 0, time.UTC)},
		Draft:     new(false),
		User: &github.User{
			Login: new("mhaypenny"),
		},
		Head: &github.PullRequestBranch{
			Ref: new("test-branch"),
			SHA: new("e05fcae367230ee709313dd2720da527d178ce43"),
			Repo: &github.Repository{
				ID: new(int64(1234)),
				Owner: &github.User{
					Login: new("testorg"),
				},
				Name: new("testrepo"),
			},
		},
		Base: &github.PullRequestBranch{
			Ref: new("develop"),
			Repo: &github.Repository{
				ID: new(int64(1234)),
				Owner: &github.User{
					Login: new("testorg"),
				},
				Name: new("testrepo"),
			},
		},
		ChangedFiles: new(1),
	}
}

type MockGlobalCache struct {
	PushedAt map[string]time.Time
}

func NewMockGlobalCache() *MockGlobalCache {
	return &MockGlobalCache{
		PushedAt: make(map[string]time.Time),
	}
}

func (c *MockGlobalCache) GetPushedAt(repoID int64, sha string) (time.Time, bool) {
	t, ok := c.PushedAt[fmt.Sprintf("%d:%s", repoID, sha)]
	return t, ok
}

func (c *MockGlobalCache) SetPushedAt(repoID int64, sha string, t time.Time) {
	c.PushedAt[fmt.Sprintf("%d:%s", repoID, sha)] = t
}

func TestLatestWorkflowRunsWithKnownRun(t *testing.T) {
	rp := &ResponsePlayer{}
	rp.AddRule(
		ExactPathMatcher("/repos/testorg/testrepo/actions/runs"),
		"testdata/responses/pull_no_workflow_runs.yml",
	)

	ctx := makeContext(t, rp, nil, nil)
	ghc := ctx.(*GitHubContext)

	// The API has not listed the run yet, but the event said it finished
	ghc.AddWorkflowRun(&github.WorkflowRun{
		ID: github.Ptr(int64(7)), HeadSHA: github.Ptr(ghc.HeadSHA()), Path: github.Ptr(".github/workflows/d.yml"),
		Event: github.Ptr("pull_request"), Status: github.Ptr("completed"), Conclusion: github.Ptr("success"),
	})
	// A run for another commit is not this pull request's
	ghc.AddWorkflowRun(&github.WorkflowRun{
		ID: github.Ptr(int64(8)), HeadSHA: github.Ptr("other"), Path: github.Ptr(".github/workflows/e.yml"),
		Event: github.Ptr("pull_request"), Status: github.Ptr("completed"), Conclusion: github.Ptr("success"),
	})

	runs, err := ghc.LatestWorkflowRuns()
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{".github/workflows/d.yml": {"success"}}, runs)
}

func TestMergeWorkflowRuns(t *testing.T) {
	run := func(id int64, status string) *github.WorkflowRun {
		return &github.WorkflowRun{ID: github.Ptr(id), Status: github.Ptr(status)}
	}
	listed := []*github.WorkflowRun{run(1, "in_progress"), run(2, "completed")}
	known := []*github.WorkflowRun{run(1, "completed"), run(3, "completed")}

	merged := mergeWorkflowRuns(listed, known)

	require.Len(t, merged, 3)
	assert.Same(t, known[0], merged[0], "the known run replaces the stale listed one")
	assert.Same(t, listed[1], merged[1])
	assert.Same(t, known[1], merged[2], "a known run the listing missed is added")
}

func TestMergeWorkflowRunsKeepsTheRunFurthestAlong(t *testing.T) {
	run := func(attempt int, status string) *github.WorkflowRun {
		return &github.WorkflowRun{ID: github.Ptr(int64(1)), RunAttempt: github.Ptr(attempt), Status: github.Ptr(status)}
	}

	t.Run("completedEventAfterRequested", func(t *testing.T) {
		requested, completed := run(2, "queued"), run(2, "completed")
		merged := mergeWorkflowRuns(nil, []*github.WorkflowRun{requested, completed})
		assert.Equal(t, []*github.WorkflowRun{completed}, merged)
	})

	t.Run("requestedEventAfterCompleted", func(t *testing.T) {
		// Held together, but handled in the other order
		requested, completed := run(2, "queued"), run(2, "completed")
		merged := mergeWorkflowRuns(nil, []*github.WorkflowRun{completed, requested})
		assert.Equal(t, []*github.WorkflowRun{completed}, merged)
	})

	t.Run("staleKnownRunAfterListedCompletion", func(t *testing.T) {
		// A requested event's evaluation retried after the run finished
		listed, known := run(2, "completed"), run(2, "queued")
		merged := mergeWorkflowRuns([]*github.WorkflowRun{listed}, []*github.WorkflowRun{known})
		assert.Equal(t, []*github.WorkflowRun{listed}, merged)
	})

	t.Run("reRunAfterKnownCompletion", func(t *testing.T) {
		// A completed event's evaluation run after the workflow was re-run
		listed, known := run(2, "queued"), run(1, "completed")
		merged := mergeWorkflowRuns([]*github.WorkflowRun{listed}, []*github.WorkflowRun{known})
		assert.Equal(t, []*github.WorkflowRun{listed}, merged)
	})
}

func TestLatestConclusions(t *testing.T) {
	at := func(minute int) *github.Timestamp {
		return &github.Timestamp{Time: time.Date(2026, 11, 9, 18, minute, 0, 0, time.UTC)}
	}
	run := func(path, event, status, conclusion string, started *github.Timestamp) *github.WorkflowRun {
		r := &github.WorkflowRun{
			Path: github.Ptr(path), Event: github.Ptr(event), Status: github.Ptr(status), RunStartedAt: started,
		}
		if conclusion != "" {
			r.Conclusion = github.Ptr(conclusion)
		}
		return r
	}

	t.Run("newerRunInProgressHidesOlderFailure", func(t *testing.T) {
		// The pull request was closed and reopened on the same head, which starts a new run
		conclusions := latestConclusions([]*github.WorkflowRun{
			run("a.yml", "pull_request", "in_progress", "", at(32)),
			run("a.yml", "pull_request", "completed", "cancelled", at(23)),
		})
		assert.Empty(t, conclusions)
	})

	t.Run("newerRunCompletedReplacesOlderFailure", func(t *testing.T) {
		conclusions := latestConclusions([]*github.WorkflowRun{
			run("a.yml", "pull_request", "completed", "success", at(32)),
			run("a.yml", "pull_request", "completed", "cancelled", at(23)),
		})
		assert.Equal(t, map[string][]string{"a.yml": {"success"}}, conclusions)
	})

	t.Run("olderRunInProgressDoesNotHideNewerResult", func(t *testing.T) {
		conclusions := latestConclusions([]*github.WorkflowRun{
			run("a.yml", "pull_request", "queued", "", at(10)),
			run("a.yml", "pull_request", "completed", "failure", at(20)),
		})
		assert.Equal(t, map[string][]string{"a.yml": {"failure"}}, conclusions)
	})

	t.Run("unfinishedEventHidesTheWholeWorkflow", func(t *testing.T) {
		// Otherwise a finished push run would satisfy the policy while the pull_request run is still going
		conclusions := latestConclusions([]*github.WorkflowRun{
			run("a.yml", "push", "completed", "success", at(10)),
			run("a.yml", "pull_request", "in_progress", "", at(20)),
			run("b.yml", "pull_request", "completed", "success", at(10)),
		})
		assert.Equal(t, map[string][]string{"b.yml": {"success"}}, conclusions)
	})

	t.Run("sameStartTimeKeepsTheHigherID", func(t *testing.T) {
		// One push can start a workflow twice in the same second, with the first run cancelled by the second
		older := run("a.yml", "pull_request", "completed", "cancelled", at(20))
		older.ID = github.Ptr(int64(1))
		newer := run("a.yml", "pull_request", "completed", "success", at(20))
		newer.ID = github.Ptr(int64(2))

		expected := map[string][]string{"a.yml": {"success"}}
		assert.Equal(t, expected, latestConclusions([]*github.WorkflowRun{older, newer}), "older run listed first")
		assert.Equal(t, expected, latestConclusions([]*github.WorkflowRun{newer, older}), "newer run listed first")
	})

	t.Run("reRunOfLowerIDReplacesHigherID", func(t *testing.T) {
		// A re-run keeps its ID and starts later
		reRun := run("a.yml", "pull_request", "completed", "success", at(30))
		reRun.ID = github.Ptr(int64(1))
		other := run("a.yml", "pull_request", "completed", "failure", at(20))
		other.ID = github.Ptr(int64(2))

		conclusions := latestConclusions([]*github.WorkflowRun{reRun, other})
		assert.Equal(t, map[string][]string{"a.yml": {"success"}}, conclusions)
	})

	t.Run("queuedRunFallsBackToCreatedAt", func(t *testing.T) {
		queued := run("a.yml", "pull_request", "queued", "", nil)
		queued.CreatedAt = at(30)
		conclusions := latestConclusions([]*github.WorkflowRun{
			run("a.yml", "pull_request", "completed", "failure", at(20)),
			queued,
		})
		assert.Empty(t, conclusions)
	})
}
