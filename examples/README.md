# Examples

A Futrou project is described in one config file, and `futrou up` makes Futrou Cloud match it: it prints a plan of what it would create, update and delete, and applies it after you confirm. These files show every option the config has, in the formats it can be written in.

| File | Format | Notes |
|---|---|---|
| [futrou.json](futrou.json) | JSON | The reference. `$schema` gives completion and checks in editors. |
| [futrou.yaml](futrou.yaml) | YAML | The same config, with a comment on every option. |
| [futrou.mjs](futrou.mjs) | JavaScript module | Real code: export an object, or a function returning one, and compute values (from environment variables, for example). `.js`, `.cjs` and `.ts` work the same way. |
| [docker-compose.yml](docker-compose.yml) | Docker Compose | Used when there is no futrou config; services become serverlets. Futrou-only settings go in `x-futrou`. |

The JSON, YAML and `.mjs` files are tested to be equivalent, and a test fails when an option of the config is missing from them. A config is looked up in this order: `futrou.json`, `.js`, `.cjs`, `.mjs`, `.ts`, `.yaml`, `.yml`, then a Compose file. Pick another with `-f`, or `-p <name>` to read `futrou.<name>.*` first.

## What a config can do

- **Project:** `workspace` and `project` say where it is deployed (the project is created when it is missing, and renamed when its name changes and a lock file exists). `region` is the default region of every resource but DNS, and `env` and `secrets` are the defaults of every serverlet. `commands` (`install`, `build`, `dev`, `start`) run before a deploy.
- **Networks:** private IPv4 and IPv6 ranges, optionally with no outbound access (`internal`).
- **Storages:** persistent volumes of a size in GB, which serverlets mount at a path.
- **Static websites (`statico`):** which files to publish (`include` is an ordered set of files, folders and globs with destinations and exclusions), `htmlToFolders`, default and fallback pages, and `redirects` (or a `_redirects` file). A change uploads a new version and makes it live.
- **Serverlets:** an image with `cpu` and `ram`, `env` and `secrets`, storage `mounts`, `networks`, an `entrypoint`, health checks, start and stop timeouts, scaling between `minInstances` and `maxInstances`, a rolling or replace `strategy`, and `needs` (`db`, `db:started` or `db:healthy`) to decide what starts first.
- **Proxies:** an HTTP, TCP or UDP entry point for a domain, pointing at a serverlet, with balancing, HTTPS, redirect and header options, and `rules` that redirect, rewrite or change headers when a host, path or method matches.
- **DNS:** a zone and its records.
- **Crons:** an HTTP call on a schedule, with method, headers, body and a timeout.

Collections can be a list of items with a `name`, or an object whose keys are the names (the domain for `proxies` and `dns`), like services in Docker Compose. A `name` inside an item wins over its key.

## Try it

```bash
futrou config -f examples/futrou.yaml          # validate the file and print it as JSON
futrou plan -f examples/futrou.json            # see what a deploy would do (log in first)
futrou up -f examples/futrou.json              # deploy it after confirming the plan
futrou config pull --project website           # write an existing cloud project as a config
```

The names (`acme`, `website`, `www.example.com`) and the region are placeholders: change them before a deploy. After a deploy the IDs of the resources are written to `<config>.lock`, next to the config; commit it with the config.

See the [command reference](../README.md#commands) for every command and flag.
