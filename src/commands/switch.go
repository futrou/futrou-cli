package commands

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"futrou-cli/src/apiclient"
	"futrou-cli/src/cliconfig"
	"futrou-cli/src/utils"

	"github.com/urfave/cli/v2"
	"golang.org/x/term"
)

// workspacePageSize is the most workspaces the API returns in one page.
const workspacePageSize = 500

var switchCommand = &cli.Command{
	Name:      "switch",
	Usage:     "Switch the current workspace",
	ArgsUsage: "[workspace]",
	Action: func(c *cli.Context) error {
		if c.NArg() > 1 {
			return fmt.Errorf("switch takes one workspace name or ID, got %d values (quote a name with spaces)", c.NArg())
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		apiUrl := globalApiUrl(c)
		cfg, err := cliconfig.Load()
		if err != nil {
			return err
		}
		current := cfg.DefaultWorkspaceFor(apiUrl)

		stopLoader := startLoader(c, "Loading workspaces...")
		defer stopLoader()
		workspaces, err := accessibleWorkspaces(client)
		if err != nil {
			return fmt.Errorf("listing workspaces: %w", err)
		}

		var chosen workspaceChoice
		if c.NArg() == 1 {
			chosen, err = findWorkspace(client, workspaces, c.Args().First())
			stopLoader()
		} else {
			stopLoader() // before the list is drawn
			chosen, err = chooseWorkspace(c, workspaces, current)
		}
		if errors.Is(err, utils.ErrSelectCancelled) {
			fmt.Println("Cancelled, the default workspace is unchanged.")
			return nil
		}
		if err != nil {
			return err
		}

		status := "unchanged"
		if chosen.ID != current {
			if err := cliconfig.SaveDefaultWorkspace(apiUrl, chosen.ID); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}
			status = "switched"
		}
		if isJSON(c) {
			return printJSON(map[string]interface{}{
				"status":    status,
				"workspace": map[string]string{"id": chosen.ID, "name": chosen.Name},
				"apiUrl":    apiUrl,
			})
		}
		if status == "unchanged" {
			fmt.Printf("%s is already the default workspace\n", chosen.label())
		} else {
			fmt.Printf("✓ Default workspace set to %s\n", chosen.label())
		}
		return nil
	},
}

// workspaceChoice is a workspace that can become the default.
type workspaceChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// label is how a workspace is shown: its name, or its ID when it has none.
func (w workspaceChoice) label() string {
	if w.Name == "" {
		return w.ID
	}
	return w.Name
}

// accessibleWorkspaces lists every workspace the login or API token can read,
// all pages of it, sorted by name.
func accessibleWorkspaces(client *apiclient.ApiClient) ([]workspaceChoice, error) {
	var all []workspaceChoice
	seen := map[string]bool{}
	for page := 1; ; page++ {
		query := url.Values{"page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(workspacePageSize)}}
		var batch []workspaceChoice
		if _, err := client.RequestInto("GET", "/v2/workspaces?"+query.Encode(), nil, &batch); err != nil {
			return nil, err
		}
		added := false
		for _, w := range batch {
			if w.ID != "" && !seen[w.ID] {
				seen[w.ID], added = true, true
				all = append(all, w)
			}
		}
		// a short page is the last one; one with nothing new means ?page is ignored
		if len(batch) < workspacePageSize || !added {
			break
		}
	}
	slices.SortStableFunc(all, func(a, b workspaceChoice) int {
		return strings.Compare(strings.ToLower(a.label()), strings.ToLower(b.label()))
	})
	return all, nil
}

// findWorkspace is the workspace with the given ID or name. An ID that is not in
// the list (a staff user can open more than is listed) is asked for directly.
func findWorkspace(client *apiclient.ApiClient, workspaces []workspaceChoice, value string) (workspaceChoice, error) {
	var named []workspaceChoice
	for _, w := range workspaces {
		if w.ID == value {
			return w, nil
		}
		if w.Name == value {
			named = append(named, w)
		}
	}
	switch {
	case len(named) == 1:
		return named[0], nil
	case len(named) > 1:
		var ids []string
		for _, w := range named {
			ids = append(ids, w.ID)
		}
		return workspaceChoice{}, fmt.Errorf("more than one workspace is named %q, pass the ID: %s", value, strings.Join(ids, ", "))
	case utils.IsUuid(value):
		var found workspaceChoice
		if _, err := client.RequestInto("GET", "/v2/workspaces/"+url.PathEscape(value), nil, &found); err != nil {
			return workspaceChoice{}, fmt.Errorf("reading workspace %s: %w", value, err)
		}
		if found.ID == "" {
			return workspaceChoice{}, fmt.Errorf("no workspace with ID %s found", value)
		}
		return found, nil
	}
	if len(workspaces) == 0 {
		return workspaceChoice{}, fmt.Errorf("no workspace named %q found", value)
	}
	return workspaceChoice{}, fmt.Errorf("no workspace named %q found; you can switch to: %s", value, workspaceNames(workspaces, ""))
}

// workspaceNames lists the workspaces, marking the one with the ID current.
func workspaceNames(workspaces []workspaceChoice, current string) string {
	names := make([]string, len(workspaces))
	for i, w := range workspaces {
		names[i] = w.label()
		if w.ID == current {
			names[i] += " (default)"
		}
	}
	return strings.Join(names, ", ")
}

// chooseWorkspace lets the user pick a workspace from a list on the terminal,
// starting on the current default.
func chooseWorkspace(c *cli.Context, workspaces []workspaceChoice, current string) (workspaceChoice, error) {
	if len(workspaces) == 0 {
		return workspaceChoice{}, fmt.Errorf("no workspaces to choose from; pass a workspace ID: futrou switch <workspace>")
	}
	var terminal *pickerTerminal
	if !isJSON(c) && os.Getenv("CI") != "true" {
		var err error
		if terminal, err = openPickerTerminal(); err != nil {
			return workspaceChoice{}, fmt.Errorf("opening the terminal: %w", err)
		}
	}
	if terminal == nil {
		return workspaceChoice{}, fmt.Errorf("choosing from a list needs an interactive terminal, name the workspace: futrou switch <workspace>\nWorkspaces: %s", workspaceNames(workspaces, current))
	}
	defer terminal.restore()

	list := utils.SelectList{
		Title:  "Select the default workspace (↑/↓ to move, Enter to select, q to cancel):",
		Width:  terminal.width,
		Height: terminal.height,
	}
	for i, w := range workspaces {
		item := w.label()
		if w.ID == current {
			item += " (default)"
			list.Start = i
		}
		list.Items = append(list.Items, item)
	}
	index, err := utils.Select(terminal.in, terminal.out, list)
	if err != nil {
		return workspaceChoice{}, err
	}
	return workspaces[index], nil
}

// pickerTerminal is the terminal a list is chosen on, in raw mode until restore.
type pickerTerminal struct {
	in            io.Reader
	out           io.Writer
	width, height int
	restore       func()
}

// openPickerTerminal puts the terminal into raw mode. It returns nil when stdin
// or stdout is not a terminal, so there is nobody to ask. Tests replace it.
var openPickerTerminal = func() (*pickerTerminal, error) {
	if !utils.IsTerminal(os.Stdout) || !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, nil
	}
	raw, err := utils.EnterRawTerminal(int(os.Stdin.Fd()), os.Stdout, nil) // also makes a Windows console understand the sequences
	if err != nil {
		return nil, err
	}
	width, height, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		width, height = 0, 0
	}
	return &pickerTerminal{in: os.Stdin, out: os.Stdout, width: width, height: height, restore: raw.Restore}, nil
}
