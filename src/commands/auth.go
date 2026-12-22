package commands

import (
	"errors"
	"fmt"
	"time"

	"futrou-cli/src/apiclient"
	"futrou-cli/src/cliconfig"
	projectconfig "futrou-cli/src/config"
	"futrou-cli/src/logger"

	"github.com/urfave/cli/v2"
)

// requireAuth returns an authenticated ApiClient, transparently running an
// interactive login if no token is available (CI=true short-circuits to
// cliconfig.ErrCIRequiresToken instead of attempting one).
//
// requireAuth can block for up to the login timeout (several minutes) if
// it triggers an interactive login — call it as early as practical in a
// command's Action, before printing other output, so a user isn't
// surprised by a browser-launch prompt appearing after unrelated output.
func requireAuth(c *cli.Context) (*apiclient.ApiClient, error) {
	apiUrl := globalApiUrl(c)
	cfg, err := cliconfig.Load()
	if err != nil {
		return nil, err
	}

	expiresAt := time.Now().Add(loginTimeout)
	interactive := isInteractiveTerminal()
	stopCountdown := make(chan struct{})
	var countdownDone <-chan struct{}

	onAuthURL := func(authURL string) {
		fmt.Printf("Please visit the below link in your browser and follow the instructions:\n\n  %s\n\n", authURL)
		if interactive {
			countdownDone = startCountdown(stopCountdown, expiresAt, time.Second)
		}
	}

	token, err := cfg.EnsureLoggedIn(apiUrl, globalApiToken(c), nil, openBrowserFunc, onAuthURL, loginTimeout)

	if interactive && countdownDone != nil {
		close(stopCountdown)
		<-countdownDone
		logger.StopLoader()
	}

	if err != nil {
		return nil, err
	}

	client := apiclient.NewApiClientWithToken(apiUrl, token)
	installBusyHook(c, client)
	client.SetAfterMutation(func() error {
		if err := syncLocalProjectConfig(c, client); err != nil {
			logger.Warn("resource changed but local Futrou config was not refreshed: %v", err)
		}
		return nil
	})

	return client, nil
}

func ensureConfigWorkspace(c *cli.Context, client *apiclient.ApiClient, cfg *projectconfig.Config) error {
	if cfg.Workspace != "" {
		return nil
	}
	cliConfig, err := cliconfig.Load()
	if err != nil {
		return err
	}
	id := cliConfig.DefaultWorkspaceFor(globalApiUrl(c))
	if id == "" {
		return fmt.Errorf("workspace is required")
	}
	var workspace map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/workspaces/"+id, nil, &workspace); err != nil {
		return fmt.Errorf("fetching default workspace: %w", err)
	}
	name, _ := workspace["name"].(string)
	if name == "" {
		return fmt.Errorf("default workspace %q has no name", id)
	}
	cfg.Workspace = name
	return nil
}

// syncLocalProjectConfig refreshes an existing JSON or YAML project
// configuration. It intentionally skips projects without a local config and
// executable configs, which cannot safely be rewritten.
//
// A config that names a project but no workspace is deployed in the workspace chosen at
// login, so it is refreshed in that one too; the workspace is not written into the file.
func syncLocalProjectConfig(c *cli.Context, client *apiclient.ApiClient) error {
	cfg, path, err := projectconfig.LoadConfig(".", "")
	if errors.Is(err, projectconfig.ErrNoFutrouConfig) {
		return nil
	}
	if err != nil {
		return err
	}
	if !projectconfig.CanSave(path) || cfg.Project == "" {
		return nil
	}
	unpinned := cfg.Workspace == ""
	if unpinned {
		stored, err := cliconfig.Load()
		if err != nil {
			return err
		}
		if stored.DefaultWorkspaceFor(globalApiUrl(c)) == "" {
			return nil // no workspace to look the project up in
		}
		if err := ensureConfigWorkspace(c, client, cfg); err != nil {
			return err
		}
	}
	if err := cfg.Pull(client, ""); err != nil {
		return err
	}
	if unpinned {
		cfg.Workspace = ""
	}
	_, err = projectconfig.SaveConfig(".", path, cfg)
	return err
}
