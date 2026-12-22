![Futrou CLI Banner](.github/assets/banner.jpg)

# Futrou CLI

Futrou CLI is a command-line tool for deploying and managing resources on Futrou Cloud — serverlets, proxies, DNS zones, networks, storages, statico websites, projects and more.

## Installation

### Linux / macOS
```bash
curl -fsSL https://futrou.com/install.sh | bash
```

### Windows (PowerShell)
```powershell
irm https://futrou.com/install.ps1 | iex
```

### npm / npx (Linux, MacOS and Windows)
Requires [Node.js](https://nodejs.org/) and npm.

```bash
npm install -g futrou
# or run without installing
npx futrou --help
```

### Upgrade
```bash
futrou upgrade           # upgrade to latest
futrou upgrade 1.2.0     # upgrade/downgrade to specific version
```

## Supported platforms
- linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64, windows/arm64, freebsd/amd64, freebsd/arm64

## Quick start

```bash
futrou login                       # sign in (opens the browser)
futrou switch                      # change the default workspace (list, or: futrou switch acme)
futrou limits                      # show the resource limits of the workspace
futrou init config                 # create futrou.json (or: -f futrou.yaml)
futrou plan                       # show the plan
futrou up                      # apply it after confirming (alias: futrou deploy)
futrou serverlet ls                # list serverlets
futrou serverlet create web api    # create several serverlets at once (also show, update, rm, metrics)
futrou serverlet env set web KEY=value --secret   # manage Cloud variables and secrets of a serverlet
futrou cron create ping --schedule "*/5 * * * *" --url https://example.com/health   # call a URL on a schedule
futrou logs web                    # stream the logs of the serverlet "web"
futrou down                        # delete everything in the project, then the project
futrou init mcp                    # let AI coding agents use Futrou
futrou init skills
```

Every resource has the same verbs: `ls`, `show`, `create`, `update` and `rm` (the older `list`, `get`, `inspect`, `delete` and plural names such as `serverlets` still work). The full list of commands and flags is in the [commands](#commands).

## Deploying

`futrou up` validates `futrou.json`, prints a Terraform-style plan and asks `[y/N]` before applying it. Pass `-y` to skip the prompt (it is skipped automatically when `CI=true`) or run `futrou plan` to only show the plan. `futrou deploy` is an alias of `futrou up`. `futrou down` (alias `teardown`) plans the deletion of every resource in the project and then the project itself, with the same confirmation rules.

## Configuration

The project is described in the first of these files found in the current directory (or the one given with `-f`): `futrou.json`, `futrou.js`, `futrou.cjs`, `futrou.mjs`, `futrou.ts`, `futrou.yaml`, `futrou.yml`, and last a Docker Compose file (`compose.yaml`, `compose.yml`, `docker-compose.yaml`, `docker-compose.yml`). YAML is converted to the JSON form and validated the same way. When the CLI updates the file (`config pull`) it keeps the format; JS and TS configs are code and are never rewritten. After a deploy the CLI writes the IDs of the existing resources to a lock file with the same name plus `.lock` (like Terraform's: it is deleted when nothing exists any more, and everything works without it, but renames then show as a create plus a delete) (`futrou.yml.lock`, JSON with an explanatory comment, the `cliVersion` that last changed it, a `lineage` that identifies the project, a `serial` that counts the changes, and the workspace and project names, so a project renamed in the config is renamed and not created again); commit it with the config and leave the config itself as you wrote it.

- **Several projects in one directory:** `futrou up --project-name prod` (or `-p prod`) (also `down` and `config`) reads `futrou.prod.json` first (or `.js`, `.yaml`, ... in the usual order), so a directory can hold `futrou.dev.json`, `futrou.prod.json` and so on. A project file without its own `project` is named after the flag. If no such file exists, the default config is used and renamed to that project.
- `region` sets the default region (name or ID) of every resource except DNS; a resource's own `regionId` wins.
- **`commands.install`** (for example `npm ci`; also spelled `installCommand`):
  - Runs in the config's folder, and again only when the command, a lock file or a manifest of a common package manager (package-lock.json, yarn.lock, pnpm-lock.yaml, go.sum, Cargo.lock, ...) changes, node_modules is gone, or it failed.
  - Its output is streamed, and a failure stops the deploy before any request.
- **`commands.build`** (for example `npx astro build`; also spelled `buildCommand`); **`commands.dev`** and **`commands.start`** are run by `futrou dev` and `futrou start`:
  - Runs before every `futrou up` and `futrou statico upload`, also with `futrou plan`.
  - With both set, `futrou up` alone builds and deploys.
- A serverlet's `needs` lists the serverlets it waits for: `db`, `db:started` or `db:healthy`. They are created after, and deleted before, the ones they need.
- Like services in Docker Compose, `networks`, `storages`, `statico`, `serverlets`, `proxies`, `dns` and `crons` can be a list of items or an object whose keys are the names (the domain for `proxies` and `dns`): `serverlets: { web: { image: nginx } }`. A `name` inside an item wins over its key. The CLI itself writes lists.
- A serverlet's `entrypoint` is one string such as `node server.js`.
- **Docker Compose:** with no futrou config, `futrou up` converts the Compose file: services become serverlets, networks and named volumes become networks and storages, `depends_on` becomes `needs`. Options without a Futrou equivalent are logged as warnings and skipped. Futrou-only settings such as `regionId` or a storage `size` go in `x-futrou` mappings; see [examples/docker-compose.yml](examples/docker-compose.yml). The Compose file is never rewritten.

Every option is set in [examples/futrou.json](examples/futrou.json), [examples/futrou.yaml](examples/futrou.yaml) and [examples/futrou.mjs](examples/futrou.mjs). `futrou init config` creates a starter file.

## Commands

Commands use singular names with `ls` and `rm` (the older plural names, `list` and `delete` still work as hidden aliases). Flags can be written before or after the values (`futrou serverlet update <id> --cpu 1`). Everything after `--` is read as a value, and `exec` passes on its command unchanged, so put the flags of `exec` before the command. Every command that acts on a project, server, serverlet, network, proxy, DNS zone, storage or statico website takes its name (a domain for proxies and DNS zones) or its ID; a name is looked up among resources of that type, and when several share it the command lists their IDs and asks for one.

- **Workspace and project:** without flags, commands use the workspace chosen at login (or the `workspace` of the config), and listings cover every project in it. `--workspace`/`-w` and `--project`/`-p` (names or IDs) narrow them; `create` puts resources in the project `default`, or in `--project`. Projects, servers and `limits` belong to a workspace, so they take only `--workspace`.
- **Logs:** `futrou logs <name|id>` prints once (`--live` follows, `--tail` keeps the recent entries); `--type` picks `serverlet`, `proxy`, `waf` (what a proxy's firewall blocked), `dns`, `storage`, `server` or `cron`, and every resource also has its own `logs` command with the same `--offset --limit --search --start-at --end-at`. `futrou proxy logs --waf <domain>` shows the WAF's logs.
- **Metrics:** `<resource> metrics <name|id>...` for serverlets, proxies, DNS zones, storages, networks, crons and servers; `--logs` (proxy, serverlet, cron) shows how much their logs take and `--waf` (proxy) the WAF's numbers.
- **`exec`:** `futrou serverlet exec <name|id> [--timeout 30s] -- <command>` runs the command and ends with its exit code (124 when `--timeout` passes first). One word after `--` is a shell script as written (`-- 'ls | head'`); several words are one command with arguments, each quoted for the remote shell (`-- sh -c 'echo "$HOME"'`). `futrou server exec` works the same.
- **`shell`:** `shell <name|id>` reconnects to the same shell after a lost connection; `--detached` starts one and prints its `shellId`, `--attach <shellId>` connects to it later.

<!-- cli-reference:start -->

Generated by `make build-docs`; do not edit by hand. `[...]` is optional and `<...>` is a value.
`LOG-OPTIONS` is `[--offset <int>] [--limit <int>] [--search <string>] [--start-at <string>] [--end-at <string>] [--tail] [--live]`.

```bash
# global options: --api-url <string>, --api-token|--api-key <string>, --log-format <text|json> (default text), --log-level <string>, --local, --dev, --debug

futrou up [--file|-f <string>] [--project-name|-p <string>] [--yes|-y] [--skip-install] [--skip-build] [--destroy]  # Deploy or upgrade resources based on futrou.json|yaml config
futrou down [--file|-f <string>] [--project-name|-p <string>] [--yes|-y]  # Deprovision every resource in the project and delete the project
futrou plan [--file|-f <string>] [--project-name|-p <string>] [--skip-install] [--skip-build] [--destroy] [--down]  # Show the changes deploy would make, without applying them
futrou login [--workspace|-w <string>]                                    # Log in to Futrou Cloud on this machine
futrou logout                                                             # Log out from Futrou Cloud: destroys the token at the API and removes it from this machine
futrou whoami                                                             # Show the logged in user/API token and the current workspace
futrou limits [--workspace|-w <string>]                                   # Show the resource limits of the current workspace (or --workspace)
futrou switch [workspace]                                                 # Switch the current workspace

futrou config [--file|-f <string>] [--project-name|-p <string>]            # Display the loaded Futrou project configuration as JSON
futrou config init [--file|-f <string>] [--project <string>]               # Create a new Futrou project config with the default project name
futrou config pull [--project|-p <string>] [--file|-f <string>] [--force]  # Fetch a cloud project and write it as a Futrou project config
futrou config schema                                                       # Print the Futrou project config JSON Schema

futrou init [--file|-f <string>] [--name <string>] [--image <string>]         # Set up Futrou in this project (config, mcp, skills)
futrou init mcp                                                               # Configure Futrou MCP for AI coding agents
futrou init skills                                                            # Configure Futrou Skills for AI coding agents
futrou init config [--file|-f <string>] [--name <string>] [--image <string>]  # Configure a futrou.json|yaml config file for this project

futrou project ls [--workspace|-w <string>]                                                # List projects
futrou project show <name|id>... [--workspace|-w <string>]                                 # Show a project by name or ID
futrou project create --name <string> [--display-name <string>] [--workspace|-w <string>]  # Create a project
futrou project update <name|id> [--name <string>] [--display-name <string>] [--workspace|-w <string>]  # Update a project
futrou project rm <name|id>... [--workspace|-w <string>]                                   # Delete a project

futrou server shell <name|id> [--detached] [--attach <string>] [--workspace|-w <string>]    # Open an interactive shell on a server (exit ends it, Ctrl+C twice disconnects)
futrou server exec [--timeout <duration>] [--workspace|-w <string>] <name|id> -- <command>  # Run a command on a server and wait for it to exit
futrou server ls [--workspace|-w <string>] [--region <string>]                              # List servers
futrou server show <name|id>... [--workspace|-w <string>]                                   # Show a server by name or ID
futrou server create --name <string> [--region <string>] [--workspace|-w <string>]          # Create a server in the workspace
futrou server update <name|id>... [--name <string>] [--ipv4 <string>] [--ipv6 <string>] [--api-port <string>] [--workspace|-w <string>]  # Update a server
futrou server rm <name|id>... [--workspace|-w <string>]                                     # Delete a server
futrou server metrics <name|id>... [--workspace|-w <string>]                                # Show server metrics
futrou server logs <name|id> [--type <string>] [--id <string>] [--instance <string>] [--workspace|-w <string>] [LOG-OPTIONS]  # View server logs

futrou serverlet ls [--workspace|-w <string>] [--project|-p <string>]                             # List serverlets (--project: only one project)
futrou serverlet show <name|id>... [--workspace|-w <string>] [--project|-p <string>]              # Show a serverlet by name or ID
futrou serverlet create <name>... [--name <string>] [--image <string>] [--cpu <string>] [--ram <string>] [--workspace|-w <string>] [--project|-p <string>]  # Create serverlets in the default project, or in --project
futrou serverlet update <name|id>... [--name <string>] [--image <string>] [--cpu <string>] [--ram <string>] [--workspace|-w <string>] [--project|-p <string>]  # Update a serverlet
futrou serverlet rm <name|id>... [--workspace|-w <string>] [--project|-p <string>]                # Delete a serverlet
futrou serverlet start <name|id> [--workspace|-w <string>] [--project|-p <string>]                # Start a serverlet
futrou serverlet stop <name|id> [--workspace|-w <string>] [--project|-p <string>]                 # Stop a serverlet
futrou serverlet restart <name|id> [--workspace|-w <string>] [--project|-p <string>]              # Restart a serverlet
futrou serverlet wake <name|id> [--workspace|-w <string>] [--project|-p <string>]                 # Wake a sleeping serverlet
futrou serverlet logs <name|id> [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]   # View serverlet logs
futrou serverlet metrics <name|id>... [--logs] [--workspace|-w <string>] [--project|-p <string>]  # Show serverlet metrics
futrou serverlet instance <name|id> [--workspace|-w <string>] [--project|-p <string>]             # Manage serverlet instances
futrou serverlet instance ls <name|id> [--workspace|-w <string>] [--project|-p <string>]          # List serverlet instances
futrou serverlet instance start <name|id> <instance-id> [--workspace|-w <string>] [--project|-p <string>]  # Start a serverlet instance
futrou serverlet instance stop <name|id> <instance-id> [--workspace|-w <string>] [--project|-p <string>]  # Stop a serverlet instance
futrou serverlet instance restart <name|id> <instance-id> [--workspace|-w <string>] [--project|-p <string>]  # Restart a serverlet instance
futrou serverlet instance logs <name|id> <instance-id> [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]  # View logs of a serverlet instance
futrou serverlet instance metrics <name|id> <instance-id> [--workspace|-w <string>] [--project|-p <string>]  # Show metrics of a serverlet instance
futrou serverlet env ls <name|id> [--workspace|-w <string>] [--project|-p <string>]               # List the variables of a serverlet (a secret is shown only as a mask)
futrou serverlet env set <name|id> <KEY=VALUE>... [--secret] [--workspace|-w <string>] [--project|-p <string>]  # Create or update variables of a serverlet, keeping the others
futrou serverlet env rm <name|id> <KEY>... [--workspace|-w <string>] [--project|-p <string>]      # Remove variables of a serverlet
futrou serverlet env replace <name|id> [KEY=VALUE]... [--secret KEY=VALUE]... [--secret <string>...] [--workspace|-w <string>] [--project|-p <string>]  # Replace all variables of a serverlet with the given ones (none: removes them all)
futrou serverlet shell <name|id> [--instance <string>] [--detached] [--attach <string>] [--workspace|-w <string>] [--project|-p <string>]  # Open an interactive shell in a serverlet (exit ends it, Ctrl+C twice disconnects)
futrou serverlet exec [--instance <string>] [--timeout <duration>] [--workspace|-w <string>] [--project|-p <string>] <name|id> -- <command>  # Run a command in a serverlet and wait for it to exit

futrou network ls [--workspace|-w <string>] [--project|-p <string>]                    # List networks (--project: only one project)
futrou network show <name|id>... [--workspace|-w <string>] [--project|-p <string>]     # Show a network by name or ID
futrou network create <name>... [--name <string>] [--ipv4 <string>] [--ipv6 <string>] [--internal] [--region <string>] [--workspace|-w <string>] [--project|-p <string>]  # Create networks in the default project, or in --project
futrou network update <name|id>... [--name <string>] [--ipv4 <string>] [--ipv6 <string>] [--internal] [--workspace|-w <string>] [--project|-p <string>]  # Update a network
futrou network rm <name|id>... [--workspace|-w <string>] [--project|-p <string>]       # Delete a network
futrou network devices <name|id> [--workspace|-w <string>] [--project|-p <string>]     # List devices attached to a network
futrou network metrics <name|id>... [--workspace|-w <string>] [--project|-p <string>]  # Show network metrics

futrou proxy ls [--workspace|-w <string>] [--project|-p <string>]                                     # List proxies (--project: only one project)
futrou proxy show <name|id>... [--workspace|-w <string>] [--project|-p <string>]                      # Show a proxy by name or ID
futrou proxy create <domain>... [--workspace|-w <string>] [--project|-p <string>] [--domain <string>] --target <string> [--port <int>] [--type <string>] [--strategy <string>] [--https]  # Create proxies in the default project, or in --project
futrou proxy update <name|id>... [--domain <string>] [--target <string>] [--port <int>] [--type <string>] [--https] [--workspace|-w <string>] [--project|-p <string>]  # Update a proxy
futrou proxy rm <name|id>... [--workspace|-w <string>] [--project|-p <string>]                        # Delete a proxy
futrou proxy purge <name|id> [--workspace|-w <string>] [--project|-p <string>]                        # Purge cached responses for a proxy
futrou proxy metrics <name|id>... [--logs] [--waf] [--workspace|-w <string>] [--project|-p <string>]  # Get metrics for a proxy
futrou proxy logs <name|id> [--waf] [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]   # View logs for a proxy
futrou proxy logs tail <name|id> [--waf] [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]  # View recent logs for a proxy

futrou dns ls [--workspace|-w <string>] [--project|-p <string>]                                      # List DNS zones (--project: only one project)
futrou dns show <name|id>... [--workspace|-w <string>] [--project|-p <string>]                       # Show a DNS zone by name or ID
futrou dns create <domain>... [--name <string>] [--workspace|-w <string>] [--project|-p <string>]    # Create DNS zones in the default project, or in --project
futrou dns update <name|id>... [--name <string>] [--workspace|-w <string>] [--project|-p <string>]   # Update a DNS zone
futrou dns rm <name|id>... [--workspace|-w <string>] [--project|-p <string>]                         # Delete a DNS zone
futrou dns metrics <name|id>... [--workspace|-w <string>] [--project|-p <string>]                    # Get metrics for a DNS zone
futrou dns logs <name|id> [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]            # View logs for a DNS zone
futrou dns logs tail <name|id> [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]       # View recent logs for a DNS zone
futrou dns record ls <zone-name|id> [--workspace|-w <string>] [--project|-p <string>]                # List records in a DNS zone
futrou dns record show <zone-name|id> <record-id> [--workspace|-w <string>] [--project|-p <string>]  # Show a DNS record
futrou dns record create <zone-name|id> --name <string> --type <string> --value <string> [--ttl <int>] [--priority <int>] [--workspace|-w <string>] [--project|-p <string>]  # Create a DNS record
futrou dns record update <zone-name|id> <record-id> [--name <string>] [--type <string>] [--value <string>] [--ttl <int>] [--priority <int>] [--workspace|-w <string>] [--project|-p <string>]  # Update a DNS record
futrou dns record rm <zone-name|id> <record-id> [--workspace|-w <string>] [--project|-p <string>]    # Delete a DNS record

futrou storage ls [--workspace|-w <string>] [--project|-p <string>]                                   # List storages (--project: only one project)
futrou storage show <name|id>... [--workspace|-w <string>] [--project|-p <string>]                    # Show a storage by name or ID
futrou storage create <name>... [--name <string>] [--size <string>] [--workspace|-w <string>] [--project|-p <string>]  # Create storages in the default project, or in --project
futrou storage update <name|id>... [--name <string>] [--size <string>] [--workspace|-w <string>] [--project|-p <string>]  # Update a storage
futrou storage rm <name|id>... [--workspace|-w <string>] [--project|-p <string>]                      # Delete a storage
futrou storage instance <name|id> [--workspace|-w <string>] [--project|-p <string>]                   # Manage storage instances
futrou storage instance ls <name|id> [--workspace|-w <string>] [--project|-p <string>]                # List storage instances
futrou storage metrics <name|id>... [--workspace|-w <string>] [--project|-p <string>]                 # Get storage metrics
futrou storage logs <name|id> [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]         # View storage logs
futrou storage file ls <storage-name|id> [path-or-glob] [--query <string>] [--workspace|-w <string>] [--project|-p <string>]  # List or search files in a storage; the path may be a glob (e.g. images/*, **/*.log)
futrou storage file info <storage-name|id> <path> [--workspace|-w <string>] [--project|-p <string>]   # Inspect file or folder metadata
futrou storage file download <storage-name|id> [remote-path-or-glob] [local-path] [--workspace|-w <string>] [--project|-p <string>]  # Download a file, folder, or glob match from a storage (the whole storage into ./ by default)
futrou storage file upload <storage-name|id> [local-path-or-glob] [remote-path] [--workspace|-w <string>] [--project|-p <string>]  # Upload a file, folder, or glob match to a storage (the current folder into the root of the storage by default)
futrou storage file mkdir <storage-name|id> <path> [--workspace|-w <string>] [--project|-p <string>]  # Create a folder in a storage
futrou storage file move <storage-name|id> <path> <destination> [--workspace|-w <string>] [--project|-p <string>]  # Move or rename a file or folder in a storage
futrou storage file rm <storage-name|id> <path-or-glob> [--recursive] [--workspace|-w <string>] [--project|-p <string>]  # Delete a file, folder, or glob match in a storage
futrou storage sync <storage-name|id> [remote-path] [local-dir] [--workspace|-w <string>] [--project|-p <string>]  # Two-way sync between a local directory and a storage path by modification time
futrou storage upload <storage-name|id> [remote-path] [local-dir] [--workspace|-w <string>] [--project|-p <string>]  # One-way sync from a local directory to a storage path: sends new and newer local files
futrou storage download <storage-name|id> [remote-path] [local-dir] [--workspace|-w <string>] [--project|-p <string>]  # One-way sync from a storage path to a local directory: fetches new and newer remote files

futrou cron ls [--workspace|-w <string>] [--project|-p <string>]                                 # List crons (--project: only one project)
futrou cron show <name|id>... [--workspace|-w <string>] [--project|-p <string>]                  # Show a cron by name or ID
futrou cron create <name>... [--name <string>] [--region <string>] [--workspace|-w <string>] [--project|-p <string>] [--schedule <string>] [--url <string>] [--method <string>] [--header <string>...] [--body <string>] [--timeout <int>] [--enabled]  # Create crons in the default project, or in --project
futrou cron update <name|id>... [--name <string>] [--schedule <string>] [--url <string>] [--method <string>] [--header <string>...] [--body <string>] [--timeout <int>] [--enabled] [--workspace|-w <string>] [--project|-p <string>]  # Update a cron
futrou cron rm <name|id>... [--workspace|-w <string>] [--project|-p <string>]                    # Delete a cron
futrou cron pause <name|id>... [--workspace|-w <string>] [--project|-p <string>]                 # Pause a cron: it stops running on its schedule
futrou cron resume <name|id>... [--workspace|-w <string>] [--project|-p <string>]                # Resume a paused cron
futrou cron metrics <name|id>... [--logs] [--workspace|-w <string>] [--project|-p <string>]      # Show the runs of a cron: executions, failures, timeouts and duration
futrou cron logs <name|id> [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]       # View the logs of a cron: every run, with its status code and duration
futrou cron logs tail <name|id> [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]  # View recent logs for a cron

futrou statico ls [--workspace|-w <string>] [--project|-p <string>]                    # List statico websites (--project: only one project)
futrou statico show <name|id> [--workspace|-w <string>] [--project|-p <string>]        # Show a statico website by name or ID, with its versions
futrou statico rm <name|id> [--workspace|-w <string>] [--project|-p <string>]          # Delete a statico website with all its versions and files
futrou statico upload [name|id] [--workspace|-w <string>] [--project|-p <string>] [--include|-i <string>...] [--exclude|-e <string>...] [--version <string>] [--empty] [--activate=false] [--html-to-folders=false] [--default-file <string>] [--default-status <int>] [--fallback-file <string>] [--fallback-status <int>] [--region <string>] [--public=false]  # Upload files as a new version of a statico website and serve it (the first upload creates the website; the name defaults to the folder)
futrou statico version [name|id] [--workspace|-w <string>] [--project|-p <string>]     # List, serve and delete the versions of a statico website
futrou statico version ls [name|id] [--workspace|-w <string>] [--project|-p <string>]  # List all the versions of a statico website, newest first
futrou statico version activate [name|id] [version] [--workspace|-w <string>] [--project|-p <string>] [--version <string>]  # Serve a version of a statico website (an older one is a rollback)
futrou statico version rm [name|id] [version] [--workspace|-w <string>] [--project|-p <string>] [--version <string>]  # Delete a version of a statico website with its files (the served version cannot be deleted)
futrou statico download [name|id] [file|folder] [--workspace|-w <string>] [--project|-p <string>] [--version <string>]  # Download a version of a statico website (the latest one by default) as <name>-<version>.tar.gz, or into the file or folder given (.zip makes a zip)

futrou logs <name-or-id> [--type|-t <string>] [--instance <string>] [--ls] [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]  # Browse logs of all services
futrou upgrade [version]  # Upgrade Futrou CLI to the latest or a specific version
futrou version            # Display the Futrou CLI version
futrou license            # Display the Futrou CLI license
```

<!-- cli-reference:end -->

## Agent Skill

Install the Futrou skill for your AI coding agent (Claude Code, Cursor, Copilot, Codex, and 14+ others):

```bash
npx skills add futrou/futrou-cli
```

The skill teaches your agent how to use the Futrou CLI and REST API — deploying serverlets, managing proxies, DNS, networks, storages, projects, and the MCP server at `mcp.futrou.com`.

## Development

### Requirements
- **Go 1.27+**

### Setup
```bash
# macOS
brew install go

# Ubuntu/Debian
sudo snap install go --classic
```

Go 1.27 or newer is required (see `go.mod`). Install it from [go.dev/dl](https://go.dev/dl/) if your package manager ships an older version.

```bash
git clone git@github.com/futrou/futrou-cli.git
make install
```

Run the dev server (auto-rebuilds on changes):
```bash
make
```

### Build
```bash
make build        # build all platforms (also regenerates the schema and the command reference)
make build-docs   # regenerate the command reference in README.md and SKILL.md
make build-npm    # build npm-distributable package
make release      # build all platforms + npm
```

### Start
```bash
make start
make start login
make start serverlet ls
make start ARGS="--help"
```

### Tests
```bash
make test
go test ./src/commands/... -v
```

## Release

Steps to release a new version:
1. Bump the version in `.env` using `make version bump` or set it manually with `make version set 1.2.0`
2. Create a new tag in the format `v{version}` — e.g. `v1.2.0`
3. Push the tag to GitHub: `git push origin v1.2.0`
4. The release pipeline will build binaries for all platforms and publish the release
5. Done

## License
[MIT License](LICENSE)
