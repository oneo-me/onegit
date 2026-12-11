package hosting

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParseRemoteURL(t *testing.T) {
	customHosts := HostMapping{
		"GitHub.Corp.Example.com": ProviderGitHub,
		"gitlab.internal.net":     ProviderGitLab,
		"bitbucket.corp.com":      ProviderBitbucket,
		"devops.corp.com":         ProviderAzureDevOps,
	}

	tests := []struct {
		name  string
		raw   string
		hosts HostMapping
		want  RepoRef
		ok    bool
	}{
		// GitHub
		{
			name: "github https with .git",
			raw:  "https://github.com/oneo-me/onegit.git",
			want: RepoRef{
				Provider: ProviderGitHub,
				Host:     "github.com",
				Owner:    "oneo-me",
				Name:     "onegit",
				WebURL:   "https://github.com/oneo-me/onegit",
			},
			ok: true,
		},
		{
			name: "github https without .git and trailing slash",
			raw:  "https://www.github.com/oneo-me/onegit/",
			want: RepoRef{
				Provider: ProviderGitHub,
				Host:     "github.com",
				Owner:    "oneo-me",
				Name:     "onegit",
				WebURL:   "https://github.com/oneo-me/onegit",
			},
			ok: true,
		},
		{
			name: "github https strips credentials",
			raw:  "https://x-access-token:secret@github.com/owner/repo.git",
			want: RepoRef{
				Provider: ProviderGitHub,
				Host:     "github.com",
				Owner:    "owner",
				Name:     "repo",
				WebURL:   "https://github.com/owner/repo",
			},
			ok: true,
		},
		{
			name: "github scp ssh",
			raw:  "git@github.com:oneo-me/onegit.git",
			want: RepoRef{
				Provider: ProviderGitHub,
				Host:     "github.com",
				Owner:    "oneo-me",
				Name:     "onegit",
				WebURL:   "https://github.com/oneo-me/onegit",
			},
			ok: true,
		},
		{
			name: "github scp ssh with leading slash",
			raw:  "git@github.com:/oneo-me/my.dotted.repo.git",
			want: RepoRef{
				Provider: ProviderGitHub,
				Host:     "github.com",
				Owner:    "oneo-me",
				Name:     "my.dotted.repo",
				WebURL:   "https://github.com/oneo-me/my.dotted.repo",
			},
			ok: true,
		},
		{
			name: "github ssh scheme with port",
			raw:  "ssh://git@github.com:22/oneo-me/onegit.git",
			want: RepoRef{
				Provider: ProviderGitHub,
				Host:     "github.com",
				Owner:    "oneo-me",
				Name:     "onegit",
				WebURL:   "https://github.com/oneo-me/onegit",
			},
			ok: true,
		},
		{
			name: "github git scheme",
			raw:  "git://github.com/oneo-me/onegit.git",
			want: RepoRef{
				Provider: ProviderGitHub,
				Host:     "github.com",
				Owner:    "oneo-me",
				Name:     "onegit",
				WebURL:   "https://github.com/oneo-me/onegit",
			},
			ok: true,
		},
		{
			name:  "github enterprise custom host",
			raw:   "git@github.corp.example.com:platform/app.git",
			hosts: customHosts,
			want: RepoRef{
				Provider: ProviderGitHub,
				Host:     "github.corp.example.com",
				Owner:    "platform",
				Name:     "app",
				WebURL:   "https://github.corp.example.com/platform/app",
			},
			ok: true,
		},

		// GitLab (including nested subgroups)
		{
			name: "gitlab https simple",
			raw:  "https://gitlab.com/group/project.git",
			want: RepoRef{
				Provider: ProviderGitLab,
				Host:     "gitlab.com",
				Owner:    "group",
				Name:     "project",
				WebURL:   "https://gitlab.com/group/project",
			},
			ok: true,
		},
		{
			name: "gitlab ssh nested subgroups",
			raw:  "git@gitlab.com:org/team/subteam/service.git",
			want: RepoRef{
				Provider: ProviderGitLab,
				Host:     "gitlab.com",
				Owner:    "org/team/subteam",
				Name:     "service",
				WebURL:   "https://gitlab.com/org/team/subteam/service",
			},
			ok: true,
		},
		{
			name:  "gitlab self-hosted http with port and subgroup",
			raw:   "http://gitlab.internal.net:8080/eng/core/api.git",
			hosts: customHosts,
			want: RepoRef{
				Provider: ProviderGitLab,
				Host:     "gitlab.internal.net",
				Owner:    "eng/core",
				Name:     "api",
				WebURL:   "http://gitlab.internal.net:8080/eng/core/api",
			},
			ok: true,
		},

		// Bitbucket
		{
			name: "bitbucket cloud https with username",
			raw:  "https://alice@bitbucket.org/myteam/myrepo.git",
			want: RepoRef{
				Provider: ProviderBitbucket,
				Host:     "bitbucket.org",
				Owner:    "myteam",
				Name:     "myrepo",
				WebURL:   "https://bitbucket.org/myteam/myrepo",
			},
			ok: true,
		},
		{
			name: "bitbucket cloud ssh",
			raw:  "git@bitbucket.org:myteam/myrepo.git",
			want: RepoRef{
				Provider: ProviderBitbucket,
				Host:     "bitbucket.org",
				Owner:    "myteam",
				Name:     "myrepo",
				WebURL:   "https://bitbucket.org/myteam/myrepo",
			},
			ok: true,
		},
		{
			name:  "bitbucket server https with scm prefix",
			raw:   "https://bitbucket.corp.com/scm/PROJ/widget.git",
			hosts: customHosts,
			want: RepoRef{
				Provider: ProviderBitbucket,
				Host:     "bitbucket.corp.com",
				Owner:    "PROJ",
				Name:     "widget",
				WebURL:   "https://bitbucket.corp.com/projects/PROJ/repos/widget",
			},
			ok: true,
		},
		{
			name:  "bitbucket server personal repo",
			raw:   "https://bitbucket.corp.com/scm/~alice/notes.git",
			hosts: customHosts,
			want: RepoRef{
				Provider: ProviderBitbucket,
				Host:     "bitbucket.corp.com",
				Owner:    "~alice",
				Name:     "notes",
				WebURL:   "https://bitbucket.corp.com/users/alice/repos/notes",
			},
			ok: true,
		},

		// Azure DevOps
		{
			name: "azure devops cloud https",
			raw:  "https://myorg@dev.azure.com/myorg/myproj/_git/myrepo",
			want: RepoRef{
				Provider: ProviderAzureDevOps,
				Host:     "dev.azure.com",
				Owner:    "myorg/myproj",
				Name:     "myrepo",
				WebURL:   "https://dev.azure.com/myorg/myproj/_git/myrepo",
			},
			ok: true,
		},
		{
			name: "azure devops cloud https short form",
			raw:  "https://dev.azure.com/myorg/_git/myrepo.git",
			want: RepoRef{
				Provider: ProviderAzureDevOps,
				Host:     "dev.azure.com",
				Owner:    "myorg/myrepo",
				Name:     "myrepo",
				WebURL:   "https://dev.azure.com/myorg/myrepo/_git/myrepo",
			},
			ok: true,
		},
		{
			name: "azure devops cloud scp ssh",
			raw:  "git@ssh.dev.azure.com:v3/myorg/myproj/myrepo",
			want: RepoRef{
				Provider: ProviderAzureDevOps,
				Host:     "dev.azure.com",
				Owner:    "myorg/myproj",
				Name:     "myrepo",
				WebURL:   "https://dev.azure.com/myorg/myproj/_git/myrepo",
			},
			ok: true,
		},
		{
			name: "azure devops cloud ssh scheme",
			raw:  "ssh://git@ssh.dev.azure.com:22/v3/myorg/myproj/myrepo",
			want: RepoRef{
				Provider: ProviderAzureDevOps,
				Host:     "dev.azure.com",
				Owner:    "myorg/myproj",
				Name:     "myrepo",
				WebURL:   "https://dev.azure.com/myorg/myproj/_git/myrepo",
			},
			ok: true,
		},
		{
			name: "azure devops legacy visualstudio https",
			raw:  "https://myorg.visualstudio.com/DefaultCollection/myproj/_git/myrepo",
			want: RepoRef{
				Provider: ProviderAzureDevOps,
				Host:     "dev.azure.com",
				Owner:    "myorg/myproj",
				Name:     "myrepo",
				WebURL:   "https://dev.azure.com/myorg/myproj/_git/myrepo",
			},
			ok: true,
		},
		{
			name: "azure devops legacy visualstudio ssh",
			raw:  "myorg@vs-ssh.visualstudio.com:v3/myorg/myproj/myrepo",
			want: RepoRef{
				Provider: ProviderAzureDevOps,
				Host:     "dev.azure.com",
				Owner:    "myorg/myproj",
				Name:     "myrepo",
				WebURL:   "https://dev.azure.com/myorg/myproj/_git/myrepo",
			},
			ok: true,
		},
		{
			name: "azure devops self-hosted auto-detected via _git",
			raw:  "https://tfs.example.com/DefaultCollection/AppProj/_git/AppRepo",
			want: RepoRef{
				Provider: ProviderAzureDevOps,
				Host:     "tfs.example.com",
				Owner:    "DefaultCollection/AppProj",
				Name:     "AppRepo",
				WebURL:   "https://tfs.example.com/DefaultCollection/AppProj/_git/AppRepo",
			},
			ok: true,
		},

		// Unknown host
		{
			name: "unknown provider parsed cleanly",
			raw:  "git@codeberg.org:owner/tool.git",
			want: RepoRef{
				Provider: ProviderUnknown,
				Host:     "codeberg.org",
				Owner:    "owner",
				Name:     "tool",
				WebURL:   "https://codeberg.org/owner/tool",
			},
			ok: true,
		},

		// Invalid / local paths
		{name: "empty string", raw: "", ok: false},
		{name: "local unix path", raw: "/tmp/repo.git", ok: false},
		{name: "local relative path", raw: "../other-repo", ok: false},
		{name: "file url", raw: "file:///Users/dev/repo", ok: false},
		{name: "windows backslash path", raw: `C:\Users\dev\repo`, ok: false},
		{name: "windows forward-slash path", raw: "C:/Users/dev/repo", ok: false},
		{name: "github missing repo segment", raw: "https://github.com/only-owner", ok: false},
		{name: "github too many segments", raw: "https://github.com/a/b/c", ok: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseRemoteURLWithHosts(tc.raw, tc.hosts)
			if ok != tc.ok {
				t.Fatalf("ParseRemoteURLWithHosts(%q) ok = %v, want %v (got %+v)", tc.raw, ok, tc.ok, got)
			}
			if !ok {
				return
			}
			if got != tc.want {
				t.Fatalf("ParseRemoteURLWithHosts(%q) =\n  %+v\nwant:\n  %+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestProviderMetadata(t *testing.T) {
	if got := ProviderGitHub.DisplayName(); got != "GitHub" {
		t.Fatalf("GitHub DisplayName = %q", got)
	}
	if got := ProviderGitLab.PRTerm(); got != "Merge Request" {
		t.Fatalf("GitLab PRTerm = %q", got)
	}
	if got := ProviderGitHub.PRTerm(); got != "Pull Request" {
		t.Fatalf("GitHub PRTerm = %q", got)
	}
	if !ProviderAzureDevOps.Valid() || ProviderUnknown.Valid() {
		t.Fatalf("unexpected Valid() results")
	}
}

func TestRepoRefURLBuilders(t *testing.T) {
	gh, _ := ParseRemoteURL("https://github.com/oneo-me/onegit.git")
	gl, _ := ParseRemoteURL("git@gitlab.com:org/sub/app.git")
	bb, _ := ParseRemoteURL("git@bitbucket.org:team/service.git")
	az, _ := ParseRemoteURL("https://dev.azure.com/myorg/myproj/_git/myrepo")

	// HomeURL
	if got := gh.HomeURL(); got != "https://github.com/oneo-me/onegit" {
		t.Errorf("gh.HomeURL() = %q", got)
	}

	// CommitURL
	if got := gh.CommitURL("abc1234"); got != "https://github.com/oneo-me/onegit/commit/abc1234" {
		t.Errorf("gh.CommitURL = %q", got)
	}
	if got := gl.CommitURL("abc1234"); got != "https://gitlab.com/org/sub/app/-/commit/abc1234" {
		t.Errorf("gl.CommitURL = %q", got)
	}
	if got := bb.CommitURL("abc1234"); got != "https://bitbucket.org/team/service/commits/abc1234" {
		t.Errorf("bb.CommitURL = %q", got)
	}
	if got := az.CommitURL("abc1234"); got != "https://dev.azure.com/myorg/myproj/_git/myrepo/commit/abc1234" {
		t.Errorf("az.CommitURL = %q", got)
	}

	// BranchURL
	if got := gh.BranchURL("feat/ui polish"); got != "https://github.com/oneo-me/onegit/tree/feat/ui%20polish" {
		t.Errorf("gh.BranchURL = %q", got)
	}
	if got := gl.BranchURL("feat/login"); got != "https://gitlab.com/org/sub/app/-/tree/feat/login" {
		t.Errorf("gl.BranchURL = %q", got)
	}
	if got := bb.BranchURL("feat/login"); got != "https://bitbucket.org/team/service/src/feat/login" {
		t.Errorf("bb.BranchURL = %q", got)
	}
	if got := az.BranchURL("feat/login"); got != "https://dev.azure.com/myorg/myproj/_git/myrepo?version=GBfeat%2Flogin" {
		t.Errorf("az.BranchURL = %q", got)
	}

	// TagURL
	if got := gh.TagURL("v1.2.3"); got != "https://github.com/oneo-me/onegit/releases/tag/v1.2.3" {
		t.Errorf("gh.TagURL = %q", got)
	}
	if got := gl.TagURL("v1.2.3"); got != "https://gitlab.com/org/sub/app/-/tags/v1.2.3" {
		t.Errorf("gl.TagURL = %q", got)
	}
	if got := bb.TagURL("v1.2.3"); got != "https://bitbucket.org/team/service/src/v1.2.3" {
		t.Errorf("bb.TagURL = %q", got)
	}
	if got := az.TagURL("v1.2.3"); got != "https://dev.azure.com/myorg/myproj/_git/myrepo?version=GTv1.2.3" {
		t.Errorf("az.TagURL = %q", got)
	}

	// FileURL & BlameURL
	if got := gh.FileURL("main", "/cmd/app/main.go", 42); got != "https://github.com/oneo-me/onegit/blob/main/cmd/app/main.go#L42" {
		t.Errorf("gh.FileURL = %q", got)
	}
	if got := gh.BlameURL("main", "cmd/app/main.go", 0); got != "https://github.com/oneo-me/onegit/blame/main/cmd/app/main.go" {
		t.Errorf("gh.BlameURL = %q", got)
	}
	if got := gl.FileURL("main", "README.md", 10); got != "https://gitlab.com/org/sub/app/-/blob/main/README.md#L10" {
		t.Errorf("gl.FileURL = %q", got)
	}
	if got := gl.BlameURL("main", "README.md", 10); got != "https://gitlab.com/org/sub/app/-/blame/main/README.md#L10" {
		t.Errorf("gl.BlameURL = %q", got)
	}
	if got := bb.FileURL("main", "src/app.go", 7); got != "https://bitbucket.org/team/service/src/main/src/app.go#lines-7" {
		t.Errorf("bb.FileURL = %q", got)
	}
	if got := bb.BlameURL("main", "src/app.go", 7); got != "https://bitbucket.org/team/service/annotate/main/src/app.go#lines-7" {
		t.Errorf("bb.BlameURL = %q", got)
	}
	if got := az.FileURL("deadbeef1234", "src/app.go", 9); got != "https://dev.azure.com/myorg/myproj/_git/myrepo?path=%2Fsrc%2Fapp.go&version=GCdeadbeef1234&line=9" {
		t.Errorf("az.FileURL(sha) = %q", got)
	}
	if got := az.BlameURL("main", "src/app.go", 9); got != "https://dev.azure.com/myorg/myproj/_git/myrepo?path=%2Fsrc%2Fapp.go&version=GBmain&_a=annotate&line=9" {
		t.Errorf("az.BlameURL(branch) = %q", got)
	}

	// CompareURL
	if got := gh.CompareURL("main", "feat/x"); got != "https://github.com/oneo-me/onegit/compare/main...feat/x" {
		t.Errorf("gh.CompareURL = %q", got)
	}
	if got := gl.CompareURL("main", "feat/x"); got != "https://gitlab.com/org/sub/app/-/compare/main...feat/x" {
		t.Errorf("gl.CompareURL = %q", got)
	}
	if got := bb.CompareURL("main", "feat/x"); got != "https://bitbucket.org/team/service/branches/compare/feat%2Fx%0Dmain" {
		t.Errorf("bb.CompareURL = %q", got)
	}
	if got := az.CompareURL("main", "feat/x"); got != "https://dev.azure.com/myorg/myproj/_git/myrepo/branchCompare?baseVersion=GBmain&targetVersion=GBfeat%2Fx" {
		t.Errorf("az.CompareURL = %q", got)
	}

	// ComparePRURL & ListPRsURL & PullRequestURL
	if got := gh.ComparePRURL("main", "feat/pr"); got != "https://github.com/oneo-me/onegit/compare/main...feat/pr?expand=1" {
		t.Errorf("gh.ComparePRURL = %q", got)
	}
	if got := gh.ComparePRURL("", "feat/pr"); got != "https://github.com/oneo-me/onegit/compare/feat/pr?expand=1" {
		t.Errorf("gh.ComparePRURL(head only) = %q", got)
	}
	if got := gl.ComparePRURL("main", "feat/mr"); got != "https://gitlab.com/org/sub/app/-/merge_requests/new?merge_request%5Bsource_branch%5D=feat%2Fmr&merge_request%5Btarget_branch%5D=main" {
		t.Errorf("gl.ComparePRURL = %q", got)
	}
	if got := bb.ComparePRURL("main", "feat/pr"); got != "https://bitbucket.org/team/service/pull-requests/new?dest=main&source=feat%2Fpr" {
		t.Errorf("bb.ComparePRURL = %q", got)
	}
	if got := az.ComparePRURL("main", "feat/pr"); got != "https://dev.azure.com/myorg/myproj/_git/myrepo/pullrequestcreate?sourceRef=feat%2Fpr&targetRef=main" {
		t.Errorf("az.ComparePRURL = %q", got)
	}
	if got := gh.ListPRsURL(); got != "https://github.com/oneo-me/onegit/pulls" {
		t.Errorf("gh.ListPRsURL = %q", got)
	}
	if got := gl.ListPRsURL(); got != "https://gitlab.com/org/sub/app/-/merge_requests" {
		t.Errorf("gl.ListPRsURL = %q", got)
	}
	if got := bb.ListPRsURL(); got != "https://bitbucket.org/team/service/pull-requests" {
		t.Errorf("bb.ListPRsURL = %q", got)
	}
	if got := az.ListPRsURL(); got != "https://dev.azure.com/myorg/myproj/_git/myrepo/pullrequests" {
		t.Errorf("az.ListPRsURL = %q", got)
	}
	if got := gh.PullRequestURL(42); got != "https://github.com/oneo-me/onegit/pull/42" {
		t.Errorf("gh.PullRequestURL = %q", got)
	}
	if got := gl.PullRequestURL(7); got != "https://gitlab.com/org/sub/app/-/merge_requests/7" {
		t.Errorf("gl.PullRequestURL = %q", got)
	}

	// Bitbucket Server URL builders
	bbs, _ := ParseRemoteURLWithHosts("https://bitbucket.corp.com/scm/PROJ/widget.git", HostMapping{"bitbucket.corp.com": ProviderBitbucket})
	if got := bbs.BranchURL("main"); got != "https://bitbucket.corp.com/projects/PROJ/repos/widget/browse?at=refs%2Fheads%2Fmain" {
		t.Errorf("bbs.BranchURL = %q", got)
	}
	if got := bbs.TagURL("v1.0"); got != "https://bitbucket.corp.com/projects/PROJ/repos/widget/browse?at=refs%2Ftags%2Fv1.0" {
		t.Errorf("bbs.TagURL = %q", got)
	}
	if got := bbs.FileURL("main", "cmd/main.go", 5); got != "https://bitbucket.corp.com/projects/PROJ/repos/widget/browse/cmd/main.go?at=main#5" {
		t.Errorf("bbs.FileURL = %q", got)
	}
	if got := bbs.BlameURL("main", "cmd/main.go", 5); got != "https://bitbucket.corp.com/projects/PROJ/repos/widget/browse/cmd/main.go?at=main&blame=1#5" {
		t.Errorf("bbs.BlameURL = %q", got)
	}
	if got := bbs.CompareURL("main", "feat"); got != "https://bitbucket.corp.com/projects/PROJ/repos/widget/compare/commits?sourceBranch=feat&targetBranch=main" {
		t.Errorf("bbs.CompareURL = %q", got)
	}
	if got := bbs.ComparePRURL("main", "feat"); got != "https://bitbucket.corp.com/projects/PROJ/repos/widget/pull-requests?create&sourceBranch=feat&targetBranch=main" {
		t.Errorf("bbs.ComparePRURL = %q", got)
	}

	// Unknown provider returns empty strings for provider-specific URLs.
	unk, _ := ParseRemoteURL("https://codeberg.org/a/b.git")
	if unk.CommitURL("abc") != "" || unk.ComparePRURL("main", "dev") != "" || unk.ListPRsURL() != "" {
		t.Errorf("expected empty provider-specific URLs for unknown provider")
	}
}

// mockRunner records CLI invocations and returns canned responses.
type mockRunner struct {
	bins     map[string]string
	lastDir  string
	lastBin  string
	lastArgs []string
	stdout   []byte
	err      error
}

func (m *mockRunner) LookPath(name string) string {
	return m.bins[name]
}

func (m *mockRunner) Run(_ context.Context, dir, bin string, args ...string) ([]byte, error) {
	m.lastDir = dir
	m.lastBin = bin
	m.lastArgs = append([]string(nil), args...)
	return m.stdout, m.err
}

func TestGitHubClientPRs(t *testing.T) {
	repo, _ := ParseRemoteURL("git@github.com:oneo-me/onegit.git")
	runner := &mockRunner{
		bins: map[string]string{"gh": "/opt/homebrew/bin/gh"},
		stdout: []byte(`[
			{
				"number": 101,
				"title": "Add split diff toggle",
				"author": {"login": "alice", "name": "Alice"},
				"state": "OPEN",
				"headRefName": "feat/split-diff",
				"baseRefName": "main",
				"url": "https://github.com/oneo-me/onegit/pull/101",
				"updatedAt": "2026-05-01T10:30:00Z",
				"isDraft": false,
				"reviewDecision": "APPROVED",
				"statusCheckRollup": [
					{"status": "COMPLETED", "conclusion": "SUCCESS"},
					{"state": "SUCCESS"}
				]
			},
			{
				"number": 102,
				"title": "WIP: Hosting client",
				"author": {"login": "", "name": "Bob"},
				"state": "OPEN",
				"headRefName": "feat/hosting",
				"baseRefName": "main",
				"url": "https://github.com/oneo-me/onegit/pull/102",
				"updatedAt": "2026-05-02T08:00:00Z",
				"isDraft": true,
				"reviewDecision": "REVIEW_REQUIRED",
				"statusCheckRollup": [
					{"status": "COMPLETED", "conclusion": "SUCCESS"},
					{"status": "IN_PROGRESS", "conclusion": ""}
				]
			},
			{
				"number": 99,
				"title": "Fix flaky build",
				"author": {"login": "carol"},
				"state": "MERGED",
				"headRefName": "fix/build",
				"baseRefName": "main",
				"url": "https://github.com/oneo-me/onegit/pull/99",
				"updatedAt": "2026-04-30T12:00:00Z",
				"isDraft": false,
				"reviewDecision": "CHANGES_REQUESTED",
				"statusCheckRollup": [
					{"status": "IN_PROGRESS"},
					{"status": "COMPLETED", "conclusion": "FAILURE"}
				]
			}
		]`),
	}

	client := NewClient(repo, runner)
	if !client.Available() {
		t.Fatalf("expected GitHub client Available() = true")
	}

	prs, err := client.ListPRs(context.Background(), "/repo", ListPRsOptions{State: "all", Limit: 15})
	if err != nil {
		t.Fatalf("ListPRs error: %v", err)
	}
	if runner.lastBin != "/opt/homebrew/bin/gh" || runner.lastDir != "/repo" {
		t.Fatalf("unexpected runner call: bin=%q dir=%q", runner.lastBin, runner.lastDir)
	}
	wantArgs := []string{"pr", "list", "--repo", "oneo-me/onegit", "--state", "all", "--limit", "15", "--json", ghPRJSONFields}
	if !reflect.DeepEqual(runner.lastArgs, wantArgs) {
		t.Fatalf("gh args = %v, want %v", runner.lastArgs, wantArgs)
	}
	if len(prs) != 3 {
		t.Fatalf("len(prs) = %d, want 3", len(prs))
	}

	if prs[0].Number != 101 || prs[0].Author != "alice" || prs[0].State != PRStateOpen ||
		prs[0].ReviewDecision != ReviewApproved || prs[0].ChecksStatus != ChecksSuccess ||
		prs[0].HeadBranch != "feat/split-diff" || prs[0].BaseBranch != "main" {
		t.Errorf("unexpected prs[0]: %+v", prs[0])
	}
	if prs[1].Number != 102 || prs[1].Author != "Bob" || prs[1].State != PRStateDraft || !prs[1].IsDraft ||
		prs[1].ReviewDecision != ReviewRequired || prs[1].ChecksStatus != ChecksPending {
		t.Errorf("unexpected prs[1]: %+v", prs[1])
	}
	if prs[2].Number != 99 || prs[2].State != PRStateMerged ||
		prs[2].ReviewDecision != ReviewChangesRequested || prs[2].ChecksStatus != ChecksFailure {
		t.Errorf("unexpected prs[2]: %+v", prs[2])
	}

	// ViewPR
	runner.stdout = []byte(`{
		"number": 101,
		"title": "Add split diff toggle",
		"author": {"login": "alice"},
		"state": "OPEN",
		"headRefName": "feat/split-diff",
		"baseRefName": "main",
		"url": "https://github.com/oneo-me/onegit/pull/101",
		"updatedAt": "2026-05-01T10:30:00Z",
		"isDraft": false
	}`)
	pr, err := client.ViewPR(context.Background(), "/repo", 101)
	if err != nil {
		t.Fatalf("ViewPR error: %v", err)
	}
	if pr.Number != 101 || pr.Title != "Add split diff toggle" || pr.ChecksStatus != ChecksNone {
		t.Errorf("unexpected ViewPR result: %+v", pr)
	}
	if _, err := client.ViewPR(context.Background(), "/repo", 0); !errors.Is(err, ErrInvalidPRNumber) {
		t.Errorf("ViewPR(0) err = %v, want ErrInvalidPRNumber", err)
	}

	// CreatePR
	runner.stdout = []byte("https://github.com/oneo-me/onegit/pull/205\n")
	created, err := client.CreatePR(context.Background(), "/repo", CreatePROptions{
		Title:      "New feature",
		Body:       "Details",
		BaseBranch: "main",
		HeadBranch: "feat/new",
		Draft:      true,
	})
	if err != nil {
		t.Fatalf("CreatePR error: %v", err)
	}
	wantCreateArgs := []string{"pr", "create", "--repo", "oneo-me/onegit", "--title", "New feature", "--body", "Details", "--base", "main", "--head", "feat/new", "--draft"}
	if !reflect.DeepEqual(runner.lastArgs, wantCreateArgs) {
		t.Fatalf("CreatePR args = %v, want %v", runner.lastArgs, wantCreateArgs)
	}
	if created.Number != 205 || created.URL != "https://github.com/oneo-me/onegit/pull/205" || created.State != PRStateDraft || !created.IsDraft {
		t.Errorf("unexpected CreatePR result: %+v", created)
	}
}

func TestGitHubClientCLIUnavailable(t *testing.T) {
	repo, _ := ParseRemoteURL("https://github.com/oneo-me/onegit.git")
	client := NewClient(repo, &mockRunner{bins: map[string]string{}})

	if client.Available() {
		t.Fatalf("expected Available() = false when gh is missing")
	}
	if _, err := client.ListPRs(context.Background(), "/repo", ListPRsOptions{}); !errors.Is(err, ErrCLIUnavailable) {
		t.Errorf("ListPRs err = %v, want ErrCLIUnavailable", err)
	}
	if _, err := client.ViewPR(context.Background(), "/repo", 1); !errors.Is(err, ErrCLIUnavailable) {
		t.Errorf("ViewPR err = %v, want ErrCLIUnavailable", err)
	}
	if _, err := client.CreatePR(context.Background(), "/repo", CreatePROptions{Title: "t"}); !errors.Is(err, ErrCLIUnavailable) {
		t.Errorf("CreatePR err = %v, want ErrCLIUnavailable", err)
	}
	if got := client.CreatePRURL("main", "feat/a"); got != "https://github.com/oneo-me/onegit/compare/main...feat/a?expand=1" {
		t.Errorf("CreatePRURL fallback = %q", got)
	}
}

func TestGitLabClientPRsAndFallback(t *testing.T) {
	repo, _ := ParseRemoteURL("git@gitlab.com:org/sub/app.git")
	runner := &mockRunner{
		bins: map[string]string{"glab": "/usr/local/bin/glab"},
		stdout: []byte(`[
			{
				"iid": 14,
				"title": "Draft: Refactor parser",
				"author": {"username": "dev1", "name": "Dev One"},
				"state": "opened",
				"source_branch": "refactor/parser",
				"target_branch": "main",
				"web_url": "https://gitlab.com/org/sub/app/-/merge_requests/14",
				"updated_at": "2026-05-03T15:00:00Z",
				"draft": true,
				"detailed_merge_status": "not_approved",
				"head_pipeline": {"status": "running"}
			},
			{
				"iid": 12,
				"title": "Release 1.0",
				"author": {"username": "dev2"},
				"state": "merged",
				"source_branch": "release/1.0",
				"target_branch": "main",
				"web_url": "https://gitlab.com/org/sub/app/-/merge_requests/12",
				"updated_at": "2026-05-01T09:00:00Z",
				"approved": true,
				"pipeline": {"status": "success"}
			}
		]`),
	}

	client := NewClient(repo, runner)
	if !client.Available() {
		t.Fatalf("expected GitLab client Available() = true")
	}
	mrs, err := client.ListPRs(context.Background(), "/repo", ListPRsOptions{State: "merged", Limit: 20})
	if err != nil {
		t.Fatalf("ListPRs error: %v", err)
	}
	wantArgs := []string{"mr", "list", "--output", "json", "--per-page", "20", "--repo", "org/sub/app", "--merged"}
	if !reflect.DeepEqual(runner.lastArgs, wantArgs) {
		t.Fatalf("glab args = %v, want %v", runner.lastArgs, wantArgs)
	}
	if len(mrs) != 2 {
		t.Fatalf("len(mrs) = %d, want 2", len(mrs))
	}
	if mrs[0].Number != 14 || mrs[0].State != PRStateDraft || !mrs[0].IsDraft ||
		mrs[0].ChecksStatus != ChecksPending || mrs[0].ReviewDecision != ReviewRequired {
		t.Errorf("unexpected mrs[0]: %+v", mrs[0])
	}
	if mrs[1].Number != 12 || mrs[1].State != PRStateMerged ||
		mrs[1].ChecksStatus != ChecksSuccess || mrs[1].ReviewDecision != ReviewApproved {
		t.Errorf("unexpected mrs[1]: %+v", mrs[1])
	}

	// CreatePR
	runner.stdout = []byte("Creating merge request...\nhttps://gitlab.com/org/sub/app/-/merge_requests/15\n")
	created, err := client.CreatePR(context.Background(), "/repo", CreatePROptions{
		Title:      "Add docs",
		Body:       "Readme updates",
		BaseBranch: "main",
		HeadBranch: "docs/readme",
	})
	if err != nil {
		t.Fatalf("CreatePR error: %v", err)
	}
	if created.Number != 15 || created.URL != "https://gitlab.com/org/sub/app/-/merge_requests/15" || created.State != PRStateOpen {
		t.Errorf("unexpected GitLab CreatePR result: %+v", created)
	}

	// ViewPR on GitLab
	runner.stdout = []byte(`{
		"iid": 14,
		"title": "Draft: Refactor parser",
		"author": {"username": "dev1"},
		"state": "opened",
		"source_branch": "refactor/parser",
		"target_branch": "main",
		"web_url": "https://gitlab.com/org/sub/app/-/merge_requests/14",
		"updated_at": "2026-05-03T15:00:00Z",
		"work_in_progress": true,
		"detailed_merge_status": "requested_changes",
		"head_pipeline": {"status": "failed"}
	}`)
	viewed, err := client.ViewPR(context.Background(), "/repo", 14)
	if err != nil {
		t.Fatalf("ViewPR error: %v", err)
	}
	if viewed.Number != 14 || viewed.State != PRStateDraft || viewed.ReviewDecision != ReviewChangesRequested || viewed.ChecksStatus != ChecksFailure {
		t.Errorf("unexpected GitLab ViewPR result: %+v", viewed)
	}

	// Malformed JSON error handling
	runner.stdout = []byte(`not json`)
	if _, err := client.ListPRs(context.Background(), "/repo", ListPRsOptions{}); err == nil {
		t.Errorf("expected error for malformed GitLab JSON")
	}

	// Self-hosted GitHub Enterprise passes host/owner/name to gh --repo.
	ghe, _ := ParseRemoteURLWithHosts("git@ghe.corp.com:team/app.git", HostMapping{"ghe.corp.com": ProviderGitHub})
	gheRunner := &mockRunner{bins: map[string]string{"gh": "/usr/local/bin/gh"}, stdout: []byte(`[]`)}
	gheClient := NewClient(ghe, gheRunner)
	if _, err := gheClient.ListPRs(context.Background(), "/repo", ListPRsOptions{}); err != nil {
		t.Fatalf("GHE ListPRs error: %v", err)
	}
	wantGHE := []string{"pr", "list", "--repo", "ghe.corp.com/team/app", "--state", "open", "--limit", "30", "--json", ghPRJSONFields}
	if !reflect.DeepEqual(gheRunner.lastArgs, wantGHE) {
		t.Fatalf("GHE gh args = %v, want %v", gheRunner.lastArgs, wantGHE)
	}

	// Fallback when glab is missing
	noCLI := NewClient(repo, &mockRunner{bins: map[string]string{}})
	if noCLI.Available() {
		t.Fatalf("expected Available() = false when glab is absent")
	}
	if _, err := noCLI.CreatePR(context.Background(), "/repo", CreatePROptions{Title: "t"}); !errors.Is(err, ErrCLIUnavailable) {
		t.Errorf("CreatePR err = %v, want ErrCLIUnavailable", err)
	}
	if got := noCLI.CreatePRURL("main", "docs/readme"); !strings.Contains(got, "https://gitlab.com/org/sub/app/-/merge_requests/new?") {
		t.Errorf("unexpected GitLab fallback CreatePRURL: %q", got)
	}
}

func TestWebFallbackClients(t *testing.T) {
	cases := []struct {
		raw        string
		wantList   string
		wantCreate string
	}{
		{
			raw:        "git@bitbucket.org:team/repo.git",
			wantList:   "https://bitbucket.org/team/repo/pull-requests",
			wantCreate: "https://bitbucket.org/team/repo/pull-requests/new?dest=main&source=feat",
		},
		{
			raw:        "https://dev.azure.com/org/proj/_git/repo",
			wantList:   "https://dev.azure.com/org/proj/_git/repo/pullrequests",
			wantCreate: "https://dev.azure.com/org/proj/_git/repo/pullrequestcreate?sourceRef=feat&targetRef=main",
		},
	}

	for _, tc := range cases {
		repo, ok := ParseRemoteURL(tc.raw)
		if !ok {
			t.Fatalf("failed to parse %q", tc.raw)
		}
		client := NewClient(repo, nil)
		if client.Available() {
			t.Errorf("%s: expected Available() = false", repo.Provider)
		}
		if _, err := client.ListPRs(context.Background(), ".", ListPRsOptions{}); !errors.Is(err, ErrCLIUnavailable) {
			t.Errorf("%s: ListPRs err = %v, want ErrCLIUnavailable", repo.Provider, err)
		}
		if _, err := client.CreatePR(context.Background(), ".", CreatePROptions{Title: "x"}); !errors.Is(err, ErrCLIUnavailable) {
			t.Errorf("%s: CreatePR err = %v, want ErrCLIUnavailable", repo.Provider, err)
		}
		if got := client.ListPRsURL(); got != tc.wantList {
			t.Errorf("%s: ListPRsURL() = %q, want %q", repo.Provider, got, tc.wantList)
		}
		if got := client.CreatePRURL("main", "feat"); got != tc.wantCreate {
			t.Errorf("%s: CreatePRURL() = %q, want %q", repo.Provider, got, tc.wantCreate)
		}
	}
}

func TestExecRunnerLookPathAndCancel(t *testing.T) {
	dir := t.TempDir()
	binName := "fakegh"
	fileName := binName
	if runtime.GOOS == "windows" {
		fileName += ".bat"
	}
	binPath := filepath.Join(dir, fileName)
	content := "#!/bin/sh\necho ok\n"
	if runtime.GOOS == "windows" {
		content = "@echo off\r\necho ok\r\n"
	}
	if err := os.WriteFile(binPath, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	// Found via ExtraDirs even when PATH is empty.
	runner := ExecRunner{
		Env:       []string{"PATH="},
		ExtraDirs: []string{dir},
		Timeout:   5 * time.Second,
	}
	found := runner.LookPath(binName)
	if found == "" {
		t.Fatalf("LookPath(%q) returned empty, expected %q", binName, binPath)
	}
	if runner.LookPath("definitely-nonexistent-cli-xyz") != "" {
		t.Fatalf("expected empty path for nonexistent CLI")
	}

	// Cancelled context returns context.Canceled without running.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runner.Run(ctx, dir, found); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run with cancelled context err = %v, want context.Canceled", err)
	}
}

func TestPRCheckoutRef(t *testing.T) {
	tests := []struct {
		provider Provider
		number   int
		want     string
	}{
		{ProviderGitHub, 42, "refs/pull/42/head"},
		{ProviderGitLab, 17, "refs/merge-requests/17/head"},
		{ProviderBitbucket, 9, "refs/pull-requests/9/from"},
		{ProviderAzureDevOps, 108, "refs/pull/108/merge"},
		{ProviderUnknown, 5, ""},
		{ProviderGitHub, 0, ""},
		{ProviderGitHub, -3, ""},
	}
	for _, tc := range tests {
		if got := PRCheckoutRef(tc.provider, tc.number); got != tc.want {
			t.Errorf("PRCheckoutRef(%q, %d) = %q, want %q", tc.provider, tc.number, got, tc.want)
		}
	}
}

func TestDefaultIssueRules(t *testing.T) {
	gh, _ := ParseRemoteURL("https://github.com/oneo-me/onegit.git")
	gl, _ := ParseRemoteURL("https://gitlab.com/org/sub/app.git")
	bb, _ := ParseRemoteURL("https://bitbucket.org/team/repo.git")
	az, _ := ParseRemoteURL("https://dev.azure.com/myorg/myproj/_git/myrepo")

	ghLinks := FindLinks("Fixes #12 and (#34), ignore foo#56 and #78abc", DefaultIssueRules(gh))
	wantGH := []TextLink{
		{Start: 6, End: 9, Label: "#12", URL: "https://github.com/oneo-me/onegit/issues/12"},
		{Start: 15, End: 18, Label: "#34", URL: "https://github.com/oneo-me/onegit/issues/34"},
	}
	if !reflect.DeepEqual(ghLinks, wantGH) {
		t.Fatalf("GitHub default links =\n  %+v\nwant:\n  %+v", ghLinks, wantGH)
	}

	glLinks := FindLinks("Closes #5, see !9", DefaultIssueRules(gl))
	wantGL := []TextLink{
		{Start: 7, End: 9, Label: "#5", URL: "https://gitlab.com/org/sub/app/-/issues/5"},
		{Start: 15, End: 17, Label: "!9", URL: "https://gitlab.com/org/sub/app/-/merge_requests/9"},
	}
	if !reflect.DeepEqual(glLinks, wantGL) {
		t.Fatalf("GitLab default links =\n  %+v\nwant:\n  %+v", glLinks, wantGL)
	}

	bbLinks := FindLinks("Ref #88", DefaultIssueRules(bb))
	if len(bbLinks) != 1 || bbLinks[0].URL != "https://bitbucket.org/team/repo/issues/88" {
		t.Fatalf("Bitbucket default links = %+v", bbLinks)
	}

	azLinks := FindLinks("Work item #404", DefaultIssueRules(az))
	if len(azLinks) != 1 || azLinks[0].URL != "https://dev.azure.com/myorg/myproj/_workitems/edit/404" {
		t.Fatalf("Azure default links = %+v", azLinks)
	}

	if rules := DefaultIssueRules(RepoRef{}); rules != nil {
		t.Fatalf("expected nil rules for empty RepoRef, got %+v", rules)
	}
}

func TestFindLinksCustomRulesAndEdgeCases(t *testing.T) {
	rules := []IssueRule{
		{Pattern: `([A-Z]+-\d+)`, URLTemplate: "https://jira.example.com/browse/$1"},
		{Pattern: `#(\d+)`, URLTemplate: "https://github.com/owner/repo/issues/$1"},
		// Invalid regex must be ignored safely.
		{Pattern: `([unclosed`, URLTemplate: "https://example.com/$1"},
		// Unsafe scheme must be ignored safely.
		{Pattern: `bad:(\d+)`, URLTemplate: "javascript:alert($1)"},
		// Zero-length match must be ignored safely.
		{Pattern: `z*`, URLTemplate: "https://example.com/empty"},
		// Duplicate/overlapping rule at lower priority.
		{Pattern: `(\d+)`, URLTemplate: "https://fallback.example.com/$1"},
	}

	// Multi-byte UTF-8 text with both Jira and GitHub references.
	text := "修复 PROJ-42 和 #7 问题 (bad:9)"
	links := FindLinks(text, rules)

	// PROJ-42 covers bytes of "PROJ-42", suppressing the overlapping "42" from (\d+).
	// #7 covers bytes of "#7", suppressing the overlapping "7" from (\d+).
	// bad:9 has a javascript: template so it is skipped, and "9" matches (\d+).
	if len(links) != 3 {
		t.Fatalf("len(links) = %d, want 3: %+v", len(links), links)
	}
	for i, l := range links {
		if text[l.Start:l.End] != l.Label {
			t.Errorf("link[%d] slice %q != Label %q", i, text[l.Start:l.End], l.Label)
		}
		if i > 0 && l.Start < links[i-1].End {
			t.Errorf("link[%d] overlaps previous link: %+v vs %+v", i, links[i-1], l)
		}
	}
	if links[0].Label != "PROJ-42" || links[0].URL != "https://jira.example.com/browse/PROJ-42" {
		t.Errorf("links[0] = %+v", links[0])
	}
	if links[1].Label != "#7" || links[1].URL != "https://github.com/owner/repo/issues/7" {
		t.Errorf("links[1] = %+v", links[1])
	}
	if links[2].Label != "9" || links[2].URL != "https://fallback.example.com/9" {
		t.Errorf("links[2] = %+v", links[2])
	}

	// Unsafe scheme alone yields no links.
	if got := FindLinks("bad:9", []IssueRule{{Pattern: `bad:(\d+)`, URLTemplate: "javascript:alert($1)"}}); len(got) != 0 {
		t.Fatalf("expected no links for javascript: scheme, got %+v", got)
	}

	// Same-start overlap: earlier rule in slice takes precedence.
	tieRules := []IssueRule{
		{Pattern: `#(\d+)`, URLTemplate: "https://first.example.com/$1"},
		{Pattern: `#(\d+)`, URLTemplate: "https://second.example.com/$1"},
	}
	tieLinks := FindLinks("See #10", tieRules)
	if len(tieLinks) != 1 || tieLinks[0].URL != "https://first.example.com/10" {
		t.Fatalf("tieLinks = %+v", tieLinks)
	}

	// ValidateIssueRule checks.
	if err := ValidateIssueRule(IssueRule{Pattern: `#(\d+)`, URLTemplate: "https://example.com/$1"}); err != nil {
		t.Errorf("expected valid rule, got %v", err)
	}
	if err := ValidateIssueRule(IssueRule{Pattern: `[bad`, URLTemplate: "https://example.com/$1"}); err == nil {
		t.Errorf("expected error for invalid regex")
	}
	if err := ValidateIssueRule(IssueRule{Pattern: `#(\d+)`, URLTemplate: "javascript:void(0)"}); err == nil {
		t.Errorf("expected error for non-http URL template")
	}
}
