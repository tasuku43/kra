package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	JiraTypeSprint = "sprint"
	JiraTypeJQL    = "jql"

	JiraSprintSelectionPrompt  = "prompt"
	JiraSprintSelectionCurrent = "current"

	GitHubStateOpen   = "open"
	GitHubStateClosed = "closed"
	GitHubStateAll    = "all"

	ImportTargetJira         = "jira"
	ImportTargetGitHubReview = "github-review"
	ImportTargetBoth         = "both"

	WorkspaceCloseEmptyRecordPolicyWarn                = "warn"
	WorkspaceCloseEmptyRecordPolicyRequireConfirmation = "require-confirmation"
)

type Config struct {
	Adapters    Adapters          `yaml:"adapters,omitempty"`
	Workspace   WorkspaceConfig   `yaml:"workspace"`
	Integration IntegrationConfig `yaml:"integration"`
}

type WorkspaceConfig struct {
	Defaults    WorkspaceDefaults              `yaml:"defaults"`
	Close       WorkspaceClose                 `yaml:"close"`
	Branch      WorkspaceBranch                `yaml:"branch"`
	RepoPresets map[string]WorkspaceRepoPreset `yaml:"repo_presets"`
}

type WorkspaceDefaults struct {
	Template string `yaml:"template"`
}

type WorkspaceClose struct {
	EmptyRecordPolicy string `yaml:"empty_record_policy"`
}

type WorkspaceBranch struct {
	Template string `yaml:"template"`
}

type WorkspaceRepoPreset struct {
	Repos []string `yaml:"repos"`
}

type IntegrationConfig struct {
	Jira   JiraConfig   `yaml:"jira"`
	GitHub GitHubConfig `yaml:"github"`
	Import ImportConfig `yaml:"import"`
}

type ImportConfig struct {
	Defaults ImportDefaults `yaml:"defaults"`
}

type ImportDefaults struct {
	Target string `yaml:"target"`
}

type JiraConfig struct {
	BaseURL  string       `yaml:"base_url"`
	Defaults JiraDefaults `yaml:"defaults"`
}

type JiraDefaults struct {
	Space           string `yaml:"space"`
	Project         string `yaml:"project"`
	Type            string `yaml:"type"`
	SprintSelection string `yaml:"sprint_selection"`
}

type GitHubConfig struct {
	Defaults GitHubDefaults `yaml:"defaults"`
}

type GitHubDefaults struct {
	Issue  GitHubIssueDefaults  `yaml:"issue"`
	Review GitHubReviewDefaults `yaml:"review"`
}

type GitHubIssueDefaults struct {
	Org   string `yaml:"org"`
	Repo  string `yaml:"repo"`
	State string `yaml:"state"`
}

type GitHubReviewDefaults struct {
	Org  string `yaml:"org"`
	Repo string `yaml:"repo"`
}

func LoadFile(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, nil
		}
		return Config{}, fmt.Errorf("read config file: %w", err)
	}
	if strings.TrimSpace(string(b)) == "" {
		return Config{}, nil
	}

	var cfg Config
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse yaml: %w", err)
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) Normalize() {
	c.Workspace.Defaults.Template = strings.TrimSpace(c.Workspace.Defaults.Template)
	c.Workspace.Close.EmptyRecordPolicy = strings.ToLower(strings.TrimSpace(c.Workspace.Close.EmptyRecordPolicy))
	c.Workspace.Branch.Template = strings.TrimSpace(c.Workspace.Branch.Template)
	c.Workspace.RepoPresets = normalizeWorkspaceRepoPresets(c.Workspace.RepoPresets)
	c.Integration.Jira.BaseURL = strings.TrimSpace(c.Integration.Jira.BaseURL)
	c.Integration.Jira.Defaults.Space = strings.ToUpper(strings.TrimSpace(c.Integration.Jira.Defaults.Space))
	c.Integration.Jira.Defaults.Project = strings.ToUpper(strings.TrimSpace(c.Integration.Jira.Defaults.Project))
	c.Integration.Jira.Defaults.Type = strings.ToLower(strings.TrimSpace(c.Integration.Jira.Defaults.Type))
	c.Integration.Jira.Defaults.SprintSelection = strings.ToLower(strings.TrimSpace(c.Integration.Jira.Defaults.SprintSelection))
	c.Integration.GitHub.Defaults.Issue.Org = strings.TrimSpace(c.Integration.GitHub.Defaults.Issue.Org)
	c.Integration.GitHub.Defaults.Issue.Repo = strings.TrimSpace(c.Integration.GitHub.Defaults.Issue.Repo)
	c.Integration.GitHub.Defaults.Issue.State = strings.ToLower(strings.TrimSpace(c.Integration.GitHub.Defaults.Issue.State))
	c.Integration.GitHub.Defaults.Review.Org = strings.TrimSpace(c.Integration.GitHub.Defaults.Review.Org)
	c.Integration.GitHub.Defaults.Review.Repo = strings.TrimSpace(c.Integration.GitHub.Defaults.Review.Repo)
	c.Integration.Import.Defaults.Target = strings.ToLower(strings.TrimSpace(c.Integration.Import.Defaults.Target))
}

func (c Config) Validate() error {
	issues := make([]string, 0, 3)
	if c.Integration.Jira.BaseURL != "" {
		u, err := url.Parse(c.Integration.Jira.BaseURL)
		if err != nil || u.Scheme == "" || u.Host == "" {
			issues = append(issues, "integration.jira.base_url must be an absolute URL")
		}
	}
	if c.Integration.Jira.Defaults.Type != "" &&
		c.Integration.Jira.Defaults.Type != JiraTypeSprint &&
		c.Integration.Jira.Defaults.Type != JiraTypeJQL {
		issues = append(issues, "integration.jira.defaults.type must be one of: sprint, jql")
	}
	if c.Integration.Jira.Defaults.SprintSelection != "" &&
		c.Integration.Jira.Defaults.SprintSelection != JiraSprintSelectionPrompt &&
		c.Integration.Jira.Defaults.SprintSelection != JiraSprintSelectionCurrent {
		issues = append(issues, "integration.jira.defaults.sprint_selection must be one of: prompt, current")
	}
	if c.Integration.Jira.Defaults.Space != "" && c.Integration.Jira.Defaults.Project != "" {
		issues = append(issues, "integration.jira.defaults.space and integration.jira.defaults.project cannot be combined")
	}
	if c.Integration.GitHub.Defaults.Issue.State != "" &&
		c.Integration.GitHub.Defaults.Issue.State != GitHubStateOpen &&
		c.Integration.GitHub.Defaults.Issue.State != GitHubStateClosed &&
		c.Integration.GitHub.Defaults.Issue.State != GitHubStateAll {
		issues = append(issues, "integration.github.defaults.issue.state must be one of: open, closed, all")
	}
	if c.Integration.GitHub.Defaults.Issue.Org != "" && c.Integration.GitHub.Defaults.Issue.Repo != "" {
		issues = append(issues, "integration.github.defaults.issue.org and integration.github.defaults.issue.repo cannot be combined")
	}
	if c.Integration.GitHub.Defaults.Review.Org != "" && c.Integration.GitHub.Defaults.Review.Repo != "" {
		issues = append(issues, "integration.github.defaults.review.org and integration.github.defaults.review.repo cannot be combined")
	}
	if c.Integration.Import.Defaults.Target != "" &&
		c.Integration.Import.Defaults.Target != ImportTargetJira &&
		c.Integration.Import.Defaults.Target != ImportTargetGitHubReview &&
		c.Integration.Import.Defaults.Target != ImportTargetBoth {
		issues = append(issues, "integration.import.defaults.target must be one of: jira, github-review, both")
	}
	if c.Workspace.Close.EmptyRecordPolicy != "" &&
		c.Workspace.Close.EmptyRecordPolicy != WorkspaceCloseEmptyRecordPolicyWarn &&
		c.Workspace.Close.EmptyRecordPolicy != WorkspaceCloseEmptyRecordPolicyRequireConfirmation {
		issues = append(issues, "workspace.close.empty_record_policy must be one of: warn, require-confirmation")
	}
	for name, preset := range c.Workspace.RepoPresets {
		trimmedName := strings.TrimSpace(name)
		if trimmedName == "" {
			issues = append(issues, "workspace.repo_presets key must not be empty")
			continue
		}
		if strings.ContainsAny(trimmedName, "/\\") {
			issues = append(issues, fmt.Sprintf("workspace.repo_presets.%s must not contain path separators", trimmedName))
		}
		if len(preset.Repos) == 0 {
			issues = append(issues, fmt.Sprintf("workspace.repo_presets.%s.repos must not be empty", trimmedName))
		}
	}
	if len(issues) == 0 {
		return nil
	}
	return fmt.Errorf("invalid config: %s", strings.Join(issues, "; "))
}

func Merge(global Config, root Config) Config {
	global.Normalize()
	root.Normalize()

	out := global
	if root.Adapters.CMUX.Enabled != nil {
		out.Adapters.CMUX.Enabled = root.Adapters.CMUX.Enabled
	}
	if root.Adapters.Git.AutoCommit != nil {
		out.Adapters.Git.AutoCommit = root.Adapters.Git.AutoCommit
	}
	if root.Workspace.Defaults.Template != "" {
		out.Workspace.Defaults.Template = root.Workspace.Defaults.Template
	}
	if root.Workspace.Close.EmptyRecordPolicy != "" {
		out.Workspace.Close.EmptyRecordPolicy = root.Workspace.Close.EmptyRecordPolicy
	}
	if root.Workspace.Branch.Template != "" {
		out.Workspace.Branch.Template = root.Workspace.Branch.Template
	}
	if len(root.Workspace.RepoPresets) > 0 {
		if out.Workspace.RepoPresets == nil {
			out.Workspace.RepoPresets = map[string]WorkspaceRepoPreset{}
		}
		for name, preset := range root.Workspace.RepoPresets {
			out.Workspace.RepoPresets[name] = preset
		}
	}
	if root.Integration.Jira.BaseURL != "" {
		out.Integration.Jira.BaseURL = root.Integration.Jira.BaseURL
	}
	if root.Integration.Jira.Defaults.Space != "" {
		out.Integration.Jira.Defaults.Space = root.Integration.Jira.Defaults.Space
	}
	if root.Integration.Jira.Defaults.Project != "" {
		out.Integration.Jira.Defaults.Project = root.Integration.Jira.Defaults.Project
	}
	if root.Integration.Jira.Defaults.Type != "" {
		out.Integration.Jira.Defaults.Type = root.Integration.Jira.Defaults.Type
	}
	if root.Integration.Jira.Defaults.SprintSelection != "" {
		out.Integration.Jira.Defaults.SprintSelection = root.Integration.Jira.Defaults.SprintSelection
	}
	if root.Integration.GitHub.Defaults.Issue.Org != "" {
		out.Integration.GitHub.Defaults.Issue.Org = root.Integration.GitHub.Defaults.Issue.Org
	}
	if root.Integration.GitHub.Defaults.Issue.Repo != "" {
		out.Integration.GitHub.Defaults.Issue.Repo = root.Integration.GitHub.Defaults.Issue.Repo
	}
	if root.Integration.GitHub.Defaults.Issue.State != "" {
		out.Integration.GitHub.Defaults.Issue.State = root.Integration.GitHub.Defaults.Issue.State
	}
	if root.Integration.GitHub.Defaults.Review.Org != "" {
		out.Integration.GitHub.Defaults.Review.Org = root.Integration.GitHub.Defaults.Review.Org
	}
	if root.Integration.GitHub.Defaults.Review.Repo != "" {
		out.Integration.GitHub.Defaults.Review.Repo = root.Integration.GitHub.Defaults.Review.Repo
	}
	if root.Integration.Import.Defaults.Target != "" {
		out.Integration.Import.Defaults.Target = root.Integration.Import.Defaults.Target
	}
	out.Normalize()
	return out
}

func normalizeWorkspaceRepoPresets(presets map[string]WorkspaceRepoPreset) map[string]WorkspaceRepoPreset {
	if len(presets) == 0 {
		return nil
	}
	out := make(map[string]WorkspaceRepoPreset, len(presets))
	for rawName, preset := range presets {
		name := strings.TrimSpace(rawName)
		repos := normalizeWorkspaceRepoPresetRepos(preset.Repos)
		out[name] = WorkspaceRepoPreset{Repos: repos}
	}
	return out
}

func normalizeWorkspaceRepoPresetRepos(repos []string) []string {
	if len(repos) == 0 {
		return nil
	}
	out := make([]string, 0, len(repos))
	seen := map[string]bool{}
	for _, raw := range repos {
		repoKey := strings.TrimSpace(raw)
		if repoKey == "" || seen[repoKey] {
			continue
		}
		seen[repoKey] = true
		out = append(out, repoKey)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
