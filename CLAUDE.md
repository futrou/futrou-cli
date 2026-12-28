# Futrou CLI

Go 1.27 CLI (`urfave/cli/v2`) for Futrou Cloud. Commands live in `src/commands/`, the
declarative `futrou.json` model in `src/config/`, its validators in
`src/validators/`, and the Terraform-style plan/apply logic in `src/deployer/`.

## Command conventions

- Resource groups are **singular** (`serverlet`, `proxy`, `network`, `server`, ...).
- Listing is `ls`, deleting is `rm`, details are `show`. `get`, `inspect`, `list`, `delete`, `remove` and the
  old plural group names keep working as **hidden** aliases. Register them in the
  `legacyNames` table in `src/commands/aliases.go`; never add them as visible `Aliases`. (`up` is the one deliberate visible alias.)
- Flags work before and after the values (`runApp`, `commands/args.go`). Everything after `--` is a value, and the
  command run by `exec` (an `ArgsUsage` ending in `-- <command>`) is passed on as written. Run the app with `runApp`,
  not `app.Run`.
- Align naming with Docker, Docker Compose, `uc` (Uncloud) and Fly.io (`flyctl`).
  Top-level verbs: `deploy` (visible alias `up`, listed as "up (deploy)" in help via `helpDisplayNames`), `down` (hidden alias `teardown`),
  `logs`, and `init` with `init config`, `init mcp`, `init skills` (hidden alias `setup`).
  The `cloud` command belongs to nasua, not this CLI; do not add it back.
- Log commands share `logFlags` (`--offset --limit --search --start-at --end-at --tail --live`).
  Logs print once by default; `--live` keeps following and `--tail` keeps the recent entries (as in the
  nasua CLI). Every resource's `logs`
  command must expose exactly the query parameters its API endpoint accepts.
- `--api-url` / `FUTROU_API_URL` accept `host`, `host:port` or `https://host/v2` (https added, http for loopback), as in nasua.
  Use `utils.NormalizeApiUrl` and `utils.IsUuid`; a test fails when a package defines its own copy.
- Go variables of commands are named after the command, singular (`serverletCommand`); a test checks it.
  A renamed flag keeps its old name as a **hidden** flag (see `firstSet`), as for aliases.
- `--project` is always the Cloud project. `deploy`/`down`/`config` pick a config file with `--project-name` (`-p`).
- CLI login and credentials (`~/.futrou/cli.json`) are in `src/cliconfig`; the `futrou.json` model is in `src/config`.
- Project run folders are constants (`constants.BuildDir`, `CacheDir`, `StaticoDir`) with helpers
  such as `utils.BuildDir(base)`; never write the names as string literals (a test checks it).
- API types in `src/api/types.go` are generated from `https://api.futrou.com/v2/openapi.json`
  (`make build-types`). Do not edit them by hand.

## After every change, keep these in sync

1. **Docs:** `make build-docs` regenerates the command/flag reference inside
   `SKILL.md` and `README.md` (between the `cli-reference` markers). Run it after any
   change to a command, subcommand, flag, alias or usage text. `TestReferenceUpToDate`
   fails when it is stale. Also update the hand-written examples in `SKILL.md` and
   `README.md` when behavior changes, so they match all parameters.
2. **Config schema:** `make build-schema` regenerates `futrou.schema.json` after any
   change to the `futrou.json` model or its validators.
3. **Validators:** every field of every model that can appear in `futrou.json` needs a
   validator in `src/validators/config_validator.go`, and `futrou up` / `futrou down`
   must validate before touching the API.
4. **Examples:** `examples/futrou.json`, `examples/futrou.yaml` and `examples/futrou.mjs` set
   every supported option and must stay equivalent (a test checks it). Add every new
   `futrou.json` option to all three. `make build-docs` embeds them in `SKILL.md`; `README.md` only links to them.
5. **Config formats:** discovery order is `futrou.json`, `futrou.js`, `futrou.cjs`,
   `futrou.mjs`, `futrou.ts`, `futrou.yaml`, `futrou.yml`, then a Docker Compose file (`compose.yaml`,
   `compose.yml`, `docker-compose.yaml`, `docker-compose.yml`). YAML is converted to the JSON
   equivalent (`Config.LoadYAML`) and then validated like JSON. Loading is `Config.Load`, which
   dispatches to `LoadJSON`/`LoadJS`/`LoadYAML`; saving is `Config.Save`, which dispatches to
   `SaveJSON`/`SaveYAML` and keeps the file's format (`SaveJS` is unsupported: JS/TS configs are code). Compose files are converted by
   `ConvertCompose`/`Config.LoadCompose` (`src/config/compose.go`), warn about every option they
   cannot convert, take Futrou-only settings from `x-futrou`, and are never saved. Support a new
   Compose option there and in `examples/docker-compose.yml`.
   `deploy`/`down`/`config --project-name <name>` (`-p`; the old `--project` is hidden, because `--project` is the Cloud project everywhere else) load `futrou.<name>.*` first (`Config.LoadProject`), else the
   default config renamed to the project; `-f` always wins.
   Collections (`networks`, `storages`, `statico`, `serverlets`, `proxies`, `dns`, `crons`) may be a list or
   an object keyed by name (domain for proxies/dns); `normalizeKeyedCollections` converts the
   object form to a list before validation, `ToJSONSchema` allows both, and saving writes lists.
6. **Region:** top-level `region` (name or ID) defaults `regionId` of networks, serverlets,
   proxies, storages, statico websites and crons (not DNS); a resource's own `regionId` wins.
   `entrypoint` is one command line, sent to Cloud as written (trimmed); an array is joined with spaces, quoting items
   that need it (`config.Entrypoint`, `utils.JoinCommand`, the same rules as Cloud and Nasua).
   Plans no longer exist for serverlets, proxies and storages: a serverlet has `cpu` (cores) and `ram` (MB, or text such
   as `512M`; `config.CPU`/`config.Memory`, `utils.ParseMemoryMB`), a storage `size` in GB. Cloud keeps 3 decimals of
   `cpu` and `size`, so the validators reject more. The old `*PlanId` keys are validation errors.
   `needs` entries are `name`, `name:started` or `name:healthy`; they are validated together
   (declared, no self-need, no cycles) and the deployer orders serverlets by them.
7. **Deploy behavior:** `deploy` prints a plan and asks `[y/N]` (`y`/`yes` apply, Enter
   cancels); `-y/--yes` and `CI=true` apply without asking; `futrou plan` only shows the
   plan. `down` follows the same rules.

## Pitfalls (found in review)

- HTTP handlers that send on a channel use a non-blocking send and ignore requests that carry no result (browsers ask for `/favicon.ico`).
- Only a 401 means "log in again"; never clear a token or advise `futrou login` for a 403 or a permission error.
- A cancelled or timed-out request is not a transport failure (do not mark a host as no-QUIC); a `RoundTripper` never changes its request.
- Names turned into folder names must stay unique (`folderName` adds a hash when it changes a name).
- Every HTTP client and WebSocket comes from `src/httpclient` (`httpclient.New`, `NewTransfer`, `DialWebSocket`), never
  `http.Client{}`, `http.DefaultClient`, `http.Get` or `websocket.DefaultDialer`: they add the TLS settings, the HTTP/3
  fallback and the User-Agent `Futrou CLI/<version>` (`httpclient.UserAgent`).
- Resolve the workspace once per plan (`planWorkspace`): config value, else the login default.
- A list may name no scope: the API then uses the caller's own workspace, and lists **every** workspace for staff. A workspace's
  list returns all its projects' resources: a deploy only matches names within its own project (`inProject`).
- A doc comment goes directly above its function; check this when inserting code between them.
- Raw mode is only entered with `utils.EnterRawTerminal` (never `term.MakeRaw` on its own): it gives the terminal back on a return, a panic, SIGTERM/SIGHUP and a forced exit, undoes what the remote switched on (`TermModes`: htop's screen, mouse reports, a hidden cursor) and starts a fresh line. `exec` undoes the same modes when its output goes to a terminal. Never call `term.Restore` with a nil state (it panics), and end the process through `exitNow` so tests can see it. On Windows the console must be asked to understand escape sequences (`utils.EnableVirtualTerminal`); without it write nothing but plain text. Terminal behaviour is tested against a real pseudo-terminal (`serverlet_shell_pty_test.go`, Linux only).

## Writes and deletes

- **The CLI never writes or deletes outside the folder it works in**, through a link or a path. Write and delete with `src/safefs`
  (`WriteFile`, `Remove`, `Open`, `OpenDir`, `CreateTemp`, all on `os.Root`), never `os.WriteFile`, `os.MkdirAll` or `os.Remove`
  on a path a checkout or a server can influence. Folders the CLI empties (`.futrou`) are checked with `safefs.NoLinks` first.
  A name from a server must pass `filepath.IsLocal` (`localName`). `~/.futrou/cli.json` is the user's own and is not confined.
- Statico `include` rules of a config must stay inside the config folder (`Selection.Confine`); `--include` is not confined.

## Deployer structure

- `deployer.go` holds the generic planner; every type of resource has its own `plan_<type>.go` (`plan_serverlet.go`, `plan_dns.go`,
  `plan_proxy.go`, `plan_storage.go`, `plan_statico.go`, `plan_network.go`, `plan_cron.go`, and `plan_project.go` for the project itself)
  with its `resourceSpec` and a test file named after it. What only some types need is a hook of the spec (`prepare`, `take`, `fields`,
  `equivalent`, `onCreate`, `onUpdate`, `afterItem`), never a `spec.resource == "..."` branch in `deployer.go`. A new type is a new `plan_<type>.go`
  added to `resources`; `assertResourcePlanned` (in `deployer_test.go`) runs the create/unchanged/update/delete checks for it.
- Lists (`ls`, `logs`) and creates send the workspace and project only when known without a request (`givenWorkspaceID`, `createScope`);
  the API fills in the caller's workspace and its `default` project. Deploys and whatever names one resource to show or change it
  (`lookupWorkspace`, `listWorkspaceResources`, `staticoScope`) resolve the workspace and never send an unscoped list.
  `commands/root_scope_test.go` covers both, and runs every read command with and without `--workspace` / `--project`.
- `exec` ends the process through `exitNow` (tests replace it); `--timeout` exits 124. The sentinel is on a line of its own after the command.

## Statico (static websites)

- Types: `Statico` is a website and `StaticoVersion` one deploy that can be activated (`src/statico`).
- Config key `statico` (list or keyed object, `StaticoConfig`). `name`, `regionId`, `public` are the website;
  `include`, `htmlToFolders`, `defaultFile/Status`, `fallbackFile/Status`, `redirects` describe its next version and are
  never sent with the website (`deployer.staticoPayload`). `include` is an **ordered** object (`statico.Rules`, `glob.go`):
  key = file/folder/glob relative to the config (`Config.File`/`BaseDir`) or absolute, value = `true` (keep the path),
  a destination, or `false` (exclude). Key order must survive loading: JSON/YAML/JS go through unordered maps, so
  `includeOrders` reads it from the file and `normalizeStaticoInclude` makes an array of one-key objects first.
  Redirects in the config are `{from?, to, statusCode?}`; a `_redirects` file (Cloudflare Pages syntax, `redirects.go`)
  is converted to the node's `if`/`then` rules, with named regex groups that the node fills into `to` (`PathMatcher.Expand`
  in nasua), and is set on the version after it is created, not uploaded.
- `Resolve` (`files.go`) runs the rules (hidden files/folders and `.map` files found below an include are skipped by default, `defaultExcluded`; a source that names one takes it), adds `page/index.html` copies (HTML to folders), reads `_redirects`; `Stage` copies the
  result to `.futrou/statico/<name>/<version>`; `Sync`/`Check` (`upload.go`) are used by both `futrou statico upload`
  and `futrou up` (the deployer has no upload action: a changed website is a normal create/update with `Details`
  lines and an `after` step). `.futrou` is cleared at the start of every deploy and upload except `.futrou/cache` (hash cache, install record: `utils.CacheDir(base)`); `.futrou` and `cache` are created only when something is written, with a self-ignoring `.gitignore`. A failed upload keeps its
  staged files. Progress is `statico.Progress` (`terminal.go`: live batch on a terminal, lines otherwise).
- Files live in the storage `statico-<id>`, one folder per version; every request uses the CLI's normal API token (Cloud
  authorises it and forwards to the node), the CLI never holds a node credential. Tests use `src/statico/mock`, a fake of
  those endpoints. The flags of repeatable options hold commas (`DisableSliceFlagSeparator`).

## Install and build commands

- Top-level `commands` (`install`, `build`, `dev`, `start`; `Config.Commands`; read with `cfg.Install()` etc.) and the older `installCommand` / `buildCommand` strings, which `commands.*` wins over. `futrou dev` / `futrou start` (`commands/run.go`) run `commands.dev` / `commands.start` after the install. `--skip-install` / `--skip-build` skip them. `runProjectCommands` (`commands/build.go`) runs them with
  `utils.RunShellEnv` (sh -c, cmd /C on Windows) in `Config.BaseDir()`, streaming stdout/stderr, in `deploy` (after validation,
  before login) and `statico upload` (before anything). The install is remembered in `<config folder>/.futrou/cache/done-commands.json`
  (`utils.CommandDone`), keyed by the command, only after it succeeded; the build runs every time. A failure stops the deploy before any API request. JSON mode sends their output to stderr.

## Release signing

- `make sign` (`scripts/sign.sh`, same as in nasua) signs every file in `dist/` (binaries,
  `install.sh`, `install.ps1`) with a detached `<file>.asc` and writes a signed `SHA256SUMS`, the only checksum file (`build.sh` no longer writes `checksums.txt`). CI
  (`release-run.yml`) runs it before uploading `dist/*`, with the secrets `GPG_PRIVATE_KEY_BASE64`
  and `GPG_PASSPHRASE` (optional, empty for a key without one). The public key is not in this repo or
  the binary: it is published at the URL below.
- `install.sh [version] [--ignore-signature]` and `install.ps1 -IgnoreSignature` verify the binary against
  `https://futrou.com/.well-known/pgp-key.txt` in a private keyring; without `gpg` nothing is installed (`--ignore-signature` skips the check).

## Tests

- Every change and every new behavior needs tests, including error and edge cases.
- A test file is named after the source file it tests: `storage.go` is tested in
  `storage_test.go`. An optional category suffix is allowed (`storage_logs_test.go`),
  but the prefix must match an existing source file in the same directory.
  `scripts/check-test-names.sh` (run by `make test`) enforces this.
- Every source file has a test file named after it (`storage.go` has `storage_test.go`). This is a rule for you,
  not a script: when you add a source file, add its test file in the same change.
- Commands are tested through `runArgs` against the mock server in `root_test.go`.

## Before every commit

- `make build` and `make test` must both pass. Fix failures instead of committing around them.
- **HARD RULE: every commit subject starts with its type, then ` - `, then the real message**, as in Futrou Cloud
  (`Feat - add exec --timeout`, `Fix - list resources in the workspace`, `Test - cover the log parameters`). Types: `Feat` (new
  feature or behaviour), `Fix` (bug fix), `Perf`, `Refactor`, `Docs`, `Test`, `Build` (build, CI, dependencies, release),
  `Chore` (everything else, such as removing unused code). One type per commit: split a commit that is both a feature and a
  fix. The message says what changed for the user, short and imperative, not "update stuff". Check the subject before every
  `git commit`: one without a type is wrong.
- Never name dependencies or their versions in a commit message; write what it means (`Build - security fixes and upgrades of 3 dependencies`).
- Build, test and commit once per finished piece of work, not per tweak: one commit for the whole piece.
- **Do not add a `Co-Authored-By` line** (or any other co-author/attribution trailer) to commits.

## Locks

- The stable resource identifiers (`Config.Locks`) are written to `<config file>.lock` (`futrou.yml.lock`) as JSON with a `$comment`, `cliVersion`, `lineage`, `serial`, the `workspace` and `project` names and the sorted `locks`; the project name lets a deploy rename a project (`FindLockedProject`) instead of creating another,
  by `refreshDeploymentConfig` after a deploy (and `config pull`); `Config.Save` strips them from the config itself and only updates a lock file that exists. A deploy that leaves no resource, and `down`, delete it; `plan` never writes it. It is optional: without it resources are matched by name only, so a rename is a create plus a delete. `LoadProject` reads the lock
  file; locks still inside the config (older CLI) are used until a lock file exists. Every config format gets a lock file, JS/TS and Compose included.
