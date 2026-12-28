---
name: futrou-cli
description: Use when working with Futrou Cloud or the futrou CLI — deploying a project from futrou.json/yaml, managing serverlets, proxies, DNS, storage, networks, crons, static websites (statico), projects and servers, reading logs and metrics, running a shell or exec in a serverlet, or calling the Futrou REST API directly.
---

# Futrou Cloud Skill

Futrou Cloud lets you run containerised workloads (serverlets), manage HTTP/TCP/UDP proxies, DNS zones, private networks, persistent storage, crons, static websites and projects — all from the CLI or REST API.

What the CLI does:

- **Deploys a project from a file** (`futrou up`): `futrou.json`, `futrou.yaml`, a JS/TS config or a Docker Compose file describes the resources, the CLI prints a Terraform-style plan and applies it after you confirm. `futrou down` removes it again.
- **Manages every resource directly** with the same verbs everywhere: `ls`, `show`, `create`, `update`, `rm`, `metrics`, `logs`.
- **Reads logs and metrics** of serverlets, proxies (and their WAF), DNS zones, storages, crons and servers.
- **Opens a shell or runs a command** in a serverlet or on a server (`shell`, `exec`).
- **Publishes static websites** (`statico upload`), sending only the files that changed.
- **Validates configs** against a JSON Schema (`futrou config schema`, `https://futrou.com/futrou.schema.json`).

## Installation

### CLI (recommended)

```bash
# Linux / macOS
curl -fsSL https://futrou.com/install.sh | bash

# Windows (PowerShell)
irm https://futrou.com/install.ps1 | iex

# npm / npx
npm install -g futrou
npx futrou --help
```

Both installers check the PGP signature of the download and need `gpg` (GnuPG) for it: without it nothing is installed. To install without the check, run `curl -fsSL https://futrou.com/install.sh | bash -s -- --ignore-signature`, or on Windows `& ([scriptblock]::Create((irm https://futrou.com/install.ps1))) -IgnoreSignature`.

### Authenticate

```bash
futrou login                      # opens the browser to sign in
futrou login --workspace acme     # also select the default workspace
futrou whoami                     # show the logged in user/API token and the current workspace
futrou switch                     # choose the default workspace from a list (arrow keys, Enter)
futrou switch acme                # or name it (a workspace ID works too)
futrou logout

# Or use env vars / flags instead of stored credentials
FUTROU_API_TOKEN=<token> futrou serverlet ls
futrou --api-key <token> serverlet ls
```

Credentials are stored in `~/.futrou/cli.json`. The env var `FUTROU_API_TOKEN` always takes precedence.

---

## Core concepts

| Resource | What it is |
|---|---|
| **Serverlet** | A containerised service — runs one or more instances of a Docker image |
| **Proxy** | HTTP/TCP reverse proxy with a domain, TLS, and load balancing |
| **Network** | Private network that serverlets join by name |
| **Storage** | Persistent storage mounted into a serverlet |
| **Server** | A machine of the workspace that runs serverlets; managed with `futrou server`, not part of `futrou.json` |
| **Cron** | An HTTP call on a schedule (free) |
| **Region** | Where resources run; set once per project with the top-level `region` |
| **Project** | Logical grouping for serverlets, crons, and variables |
| **Workspace** | The account that owns projects, servers and limits; the CLI works in the one chosen at login |
| **Statico** | A static website; every upload is a version that can be served or rolled back |
| **DNS** | DNS zone management |

---

## Working with the CLI

- **Workspace and project.** Commands work in the workspace chosen at login (`futrou switch` changes it), or the `workspace` of the config in the current folder. Listings and name lookups cover **every project** of it; `--project`/`-p` narrows them to one, `--workspace`/`-w` picks another workspace. `create` puts a resource in the project `default` (created when missing) or in `--project`. Projects, servers and `limits` belong to the workspace and take only `--workspace`. On `up`, `down` and `config`, `-p` is `--project-name` (which config file to use).
- **Names or IDs.** Every command takes a name (a domain for proxies and DNS zones) or an ID. When several resources share a name the command lists their IDs and asks for one. `create`, `update`, `rm`, `show` and `metrics` take several names or IDs at once.
- **Output.** Text for people; `--log-format json` (or `FUTROU_LOG_FORMAT=json`) for scripts and agents. Results go to stdout, warnings and errors to stderr, so redirecting stdout captures only the results. A failing command exits non-zero, and `exec` exits with the exit code of its command. Flags can come before or after the values; everything after `--` is a value.
- **Deploying.** Write the config, check it with `futrou config -f futrou.yaml` (validates and prints it as JSON), look at the changes with `futrou plan`, apply them with `futrou up` (it asks `[y/N]`; `-y` or `CI=true` skips the question), remove everything with `futrou down`. `futrou up --destroy` deletes only what the config declares. A config can be started from `futrou init config`, or from what exists with `futrou config pull --project <name>`.
- **Schema.** `futrou config schema` prints the JSON Schema of the config, published at `https://futrou.com/futrou.schema.json`. Put `"$schema": "https://futrou.com/futrou.schema.json"` in a JSON config, or `# yaml-language-server: $schema=https://futrou.com/futrou.schema.json` on top of a YAML one, for completion and checks in editors. Every option is in the examples below and in `examples/` (see `examples/README.md`).
- **Local config follows changes.** After a command changes a resource, the JSON or YAML config of the current folder is refreshed from Cloud (`config pull`); JS/TS configs and Compose files are never rewritten.
- **Authentication in CI.** Set `FUTROU_API_TOKEN` (or pass `--api-token`); nothing is stored and no browser opens.
- **Logs, metrics, shell, exec** work on the same names: see the sections below, and `futrou <resource> --help` for the flags and examples of every command.

---

## CLI reference

### Global flags

```bash
futrou --api-key <token>          # override stored token
futrou --api-url <url>            # override API base URL (default: https://api.futrou.com)
futrou --log-format json          # text or json (default: text); also FUTROU_LOG_FORMAT
futrou --log-level debug          # debug, info, warn, error; also FUTROU_LOG_LEVEL
```

### Auth

```bash
futrou login
futrou logout
futrou whoami
futrou switch                     # choose the default workspace from a list
futrou switch acme                # set it by name or ID
```

`futrou switch` changes the default workspace stored for the API URL; it lists every workspace your login or API token can access and marks the default. The list needs an interactive terminal, so pass the workspace in scripts and CI. `--workspace` and the `workspace` of a project config still win over the default.

### Deploy (declarative)

Describe the project in `futrou.json`, `futrou.js`/`.cjs`/`.mjs`/`.ts` or `futrou.yaml`/`.yml` in your project root. The CLI uses the first one it finds, in that order, and as a last resort a Docker Compose file (`compose.yaml`, `compose.yml`, `docker-compose.yaml`, `docker-compose.yml`), which is converted to the same structure; YAML is converted to the equivalent JSON and validated the same way. When the CLI updates the config (`config pull`) it writes it back in the same format, JSON or YAML; JS/TS configs are code and are never rewritten. After a deploy the IDs of the existing resources go to a lock file named like the config plus `.lock` (`futrou.yml.lock`, JSON with an explanatory comment, the `cliVersion` that last changed it, a `lineage` that identifies the project, a `serial` that counts the changes, and the workspace and project names, so a project renamed in the config is renamed and not created again), never into the config. Resources are arrays, or objects keyed by name like Docker Compose services (`serverlets: { web: { image: nginx } }`; the key is the domain for `proxies` and `dns`, and a `name` inside an item wins); `networks` are created before the serverlets that join them. The same project in each format, with every supported option (also in `examples/`):

**Install and build.** `commands.install` (for example `npm ci`) and `commands.build` (for example `npx astro build`) run in the folder of the config before `futrou up` or `futrou statico upload` does anything else, with their output streamed (`--skip-install` and `--skip-build` skip them; the older `installCommand` and `buildCommand` still work). `commands.install` runs once per device and project folder (again when it changes or fails), `commands.build` before every deploy, also with `futrou plan`; a failing command stops the deploy before any request. With them set, `futrou up` alone builds and deploys.

#### futrou.json

<!-- example:futrou.json:start -->

```json
{
  "$schema": "https://futrou.com/futrou.schema.json",
  "workspace": "acme",
  "project": "website",
  "commands": {
    "install": "npm ci",
    "build": "npx astro build",
    "dev": "npx astro dev",
    "start": "npx astro preview"
  },
  "region": "<region-name-or-id>",
  "env": {
    "TZ": "UTC",
    "LOG_LEVEL": "info"
  },
  "secrets": {
    "SENTRY_DSN": "https://key@sentry.example.com/1"
  },
  "networks": {
    "backend": {
      "ipv4": "10.20.0.0/24",
      "ipv6": "fd00:20::/64",
      "internal": false
    }
  },
  "storages": {
    "uploads": {
      "size": 10,
      "public": false
    }
  },
  "statico": {
    "docs": {
      "regionId": "<region-id>",
      "public": true,
      "include": {
        "./dist": true,
        "./extra/robots.txt": "./",
        "./assets": true,
        "./dist/*.{map,ts}": false,
        "./dist/drafts": false
      },
      "htmlToFolders": true,
      "defaultFile": "/index.html",
      "defaultStatus": 200,
      "fallbackFile": "/404.html",
      "fallbackStatus": 404,
      "redirects": [
        { "from": "/old", "to": "/new", "statusCode": 301 },
        { "to": "/maintenance.html" }
      ]
    }
  },
  "serverlets": {
    "db": {
      "image": "postgres:17",
      "cpu": 0.5,
      "ram": "1GiB",
      "env": {
        "POSTGRES_PASSWORD": "change-me"
      },
      "ports": [
        {
          "port": 5432
        }
      ],
      "networks": [
        "backend"
      ],
      "healthcheck": "pg_isready -U postgres",
      "healthcheckInterval": 10
    },
    "web": {
      "image": "ghcr.io/acme/web:1.4.2",
      "cpu": 0.5,
      "ram": 512,
      "regionId": "<region-id>",
      "env": {
        "NODE_ENV": "production",
        "PORT": "8080"
      },
      "secrets": {
        "DATABASE_URL": "postgres://user:password@db:5432/app"
      },
      "mounts": {
        "/data": "<storage-id>"
      },
      "ports": [
        {
          "port": 8080,
          "protocol": "tcp"
        }
      ],
      "networks": [
        "backend"
      ],
      "entrypoint": "node server.js",
      "cwd": "/app",
      "user": "node",
      "needs": [
        "db:healthy"
      ],
      "healthcheck": "curl -f http://localhost:8080/health",
      "healthcheckInterval": 30,
      "healthcheckTimeout": 5,
      "healthcheckRetries": 3,
      "startTimeout": 60,
      "stopTimeout": 30,
      "minInstances": 1,
      "maxInstances": 3,
      "scaling": {
        "cpu": 70
      },
      "strategy": "rolling"
    }
  },
  "proxies": {
    "www.example.com": {
      "type": "http",
      "target": "web",
      "port": 8080,
      "strategy": "round-robin",
      "variant": "auto",
      "enforceHttps": true,
      "followRedirects": true,
      "preserveHeaders": true,
      "preserveHost": true,
      "preservePath": true,
      "preserveQuery": true,
      "verifyTls": true,
      "rules": [
        {
          "if": { "host": "www.example.com", "path": "/old/*", "method": "get" },
          "then": [
            { "type": "redirect", "from": "/old/*", "to": "/new", "statusCode": 301 },
            { "type": "setResponseHeader", "key": "X-Frame-Options", "value": "DENY" }
          ]
        }
      ]
    }
  },
  "dns": {
    "example.com": {
      "name": "example.com",
      "ttl": 300,
      "priority": 0,
      "records": [
        {
          "name": "www",
          "type": "CNAME",
          "value": "proxy.futrou.com",
          "ttl": 300
        },
        {
          "name": "@",
          "type": "MX",
          "value": "mail.example.com",
          "ttl": 3600,
          "priority": 10
        }
      ]
    }
  },
  "crons": {
    "cleanup": {
      "type": "http",
      "schedule": "30 14 * * *",
      "method": "POST",
      "url": "https://www.example.com/internal/cleanup",
      "headers": {
        "Authorization": "Bearer <token>"
      },
      "body": "{\"dryRun\":false}",
      "timeout": 30,
      "enabled": true
    }
  }
}
```

<!-- example:futrou.json:end -->

#### futrou.yaml

<!-- example:futrou.yaml:start -->

```yaml
# yaml-language-server: $schema=https://futrou.com/futrou.schema.json
#
# futrou.yaml (or futrou.yml) is converted to the equivalent futrou.json and
# then validated and deployed exactly like it. Every option is shown below.
# Config files are looked up in this order: futrou.json, futrou.js, futrou.cjs,
# futrou.mjs, futrou.ts, futrou.yaml, futrou.yml, then a Docker Compose file.
#
# Like services in Docker Compose, every collection can be written as a list
# of items with a name, or as an object whose keys are the names (the domain
# for proxies and dns). A `name` set inside an item wins over its key.

$schema: https://futrou.com/futrou.schema.json
workspace: acme # workspace name or ID
project: website # project name or ID; the deploy target
commands:
  install: npm ci # runs once on a device before the first deploy (again when it changes)
  build: npx astro build # runs before every futrou deploy / futrou statico upload; a failure stops the deploy
  dev: npx astro dev # futrou dev
  start: npx astro preview # futrou start
region: <region-name-or-id> # default region (name or ID) of every resource below

env: # variables of every serverlet; a serverlet's own env and secrets are merged on top (its value wins)
  TZ: UTC
  LOG_LEVEL: info
secrets: # like env, but Cloud never returns the values; also passed to every serverlet
  SENTRY_DSN: https://key@sentry.example.com/1

networks:
  backend:
    ipv4: 10.20.0.0/24
    ipv6: fd00:20::/64
    internal: false # true = no outbound access

storages:
  uploads:
    size: 10
    public: false

statico:
  docs:
    regionId: <region-id> # overrides the top-level region
    public: true # default true; false = answers only to a request with an API token
    # The files, as an object whose keys run in order: a file, folder or glob (relative to
    # this file, or absolute). true: a folder's files go to the root, a file or glob keeps its
    # path. A destination puts it there ("./" is the root). false leaves out what it matches from what was selected so far.
    # Redirects: put a _redirects file (Cloudflare Pages syntax) at the root of the website; it is read, not uploaded.
    include:
      ./dist: true
      ./extra/robots.txt: ./
      ./assets: true
      ./dist/*.{map,ts}: false
      ./dist/drafts: false
    htmlToFolders: true # also copy page.html as page/index.html (default true)
    defaultFile: /index.html
    defaultStatus: 200
    fallbackFile: /404.html
    fallbackStatus: 404
    redirects: # in order, before those of a _redirects file; `from` is optional (default: every path)
      - from: /old
        to: /new
        statusCode: 301
      - to: /maintenance.html

serverlets:
  db:
    image: postgres:17
    cpu: 0.5
    ram: 1GiB
    env:
      POSTGRES_PASSWORD: change-me
    healthcheck: pg_isready -U postgres
    healthcheckInterval: 10
    ports:
      - port: 5432
    networks: [backend]

  web:
    image: ghcr.io/acme/web:1.4.2
    cpu: 0.5
    ram: 512
    regionId: <region-id> # overrides the project region for this serverlet only
    env: # values must be strings, so quote numbers
      NODE_ENV: production
      PORT: "8080"
    secrets: # like env, but Cloud never returns the values (only a mask)
      DATABASE_URL: postgres://user:password@db:5432/app
    mounts: # mount path -> storage ID
      /data: <storage-id>
    ports:
      - port: 8080 # 1-65535
        protocol: tcp # tcp, udp or http
    networks: [backend] # networks the serverlet joins
    entrypoint: node server.js # replaces the image's start command; an array is joined with spaces
    cwd: /app
    user: node
    needs: # serverlets to wait for: "name", "name:started" or "name:healthy"
      - db:healthy
    healthcheck: curl -f http://localhost:8080/health
    healthcheckInterval: 30 # seconds
    healthcheckTimeout: 5 # seconds
    healthcheckRetries: 3
    startTimeout: 60 # seconds
    stopTimeout: 30 # seconds
    minInstances: 1
    maxInstances: 3
    scaling:
      cpu: 70
    strategy: rolling # rolling or replace

proxies:
  www.example.com: # the key is the domain
    type: http # http, tcp or udp
    target: web
    port: 8080
    strategy: round-robin # round-robin or primary-failover
    variant: auto # auto, www or non-www
    enforceHttps: true
    followRedirects: true
    preserveHeaders: true
    preserveHost: true
    preservePath: true
    preserveQuery: true
    verifyTls: true
    rules: # routing rules: when `if` matches (host, port, path, method), every action in `then` is applied
      - if:
          host: www.example.com
          path: /old/*
          method: get
        then:
          - type: redirect # redirect, rewrite, setResponseHeader, setRequestHeader, deleteResponseHeader or deleteRequestHeader
            from: /old/*
            to: /new
            statusCode: 301
          - type: setResponseHeader
            key: X-Frame-Options
            value: DENY

dns:
  example.com: # the key is the domain
    name: example.com
    ttl: 300
    priority: 0
    records:
      - name: www
        type: CNAME
        value: proxy.futrou.com
        ttl: 300
      - name: "@"
        type: MX
        value: mail.example.com
        ttl: 3600
        priority: 10

crons:
  cleanup:
    type: http # an HTTP call, the only type
    schedule: "30 14 * * *" # cron expression
    method: POST
    url: https://www.example.com/internal/cleanup
    headers:
      Authorization: Bearer <token>
    body: '{"dryRun":false}'
    timeout: 30 # seconds to wait for the answer (1-120, 20 when not set)
    enabled: true
```

<!-- example:futrou.yaml:end -->

#### futrou.mjs

<!-- example:futrou.mjs:start -->

```js
// futrou.mjs — an ES module. The default export may be an object, or a
// function (sync or async) returning one. Because it is real code you can
// compute values, for example from environment variables.
//
// Collections are objects keyed by name (the domain for proxies and dns); a
// list of items with a name works too.
const region = process.env.FUTROU_REGION ?? "<region-name-or-id>";

export default {
  "$schema": "https://futrou.com/futrou.schema.json",
  "workspace": "acme",
  "project": "website",
  "commands": {
    "install": "npm ci",
    "build": "npx astro build",
    "dev": "npx astro dev",
    "start": "npx astro preview"
  },
  "region": region,
  "env": {
    "TZ": "UTC",
    "LOG_LEVEL": "info"
  },
  "secrets": {
    "SENTRY_DSN": "https://key@sentry.example.com/1"
  },
  "networks": {
    "backend": {
      "ipv4": "10.20.0.0/24",
      "ipv6": "fd00:20::/64",
      "internal": false
    }
  },
  "storages": {
    "uploads": {
      "size": 10,
      "public": false
    }
  },
  "statico": {
    "docs": {
      "regionId": "<region-id>",
      "public": true,
      "include": {
        "./dist": true,
        "./extra/robots.txt": "./",
        "./assets": true,
        "./dist/*.{map,ts}": false,
        "./dist/drafts": false
      },
      "htmlToFolders": true,
      "defaultFile": "/index.html",
      "defaultStatus": 200,
      "fallbackFile": "/404.html",
      "fallbackStatus": 404,
      "redirects": [
        { "from": "/old", "to": "/new", "statusCode": 301 },
        { "to": "/maintenance.html" }
      ]
    }
  },
  "serverlets": {
    "db": {
      "image": "postgres:17",
      "cpu": 0.5,
      "ram": "1GiB",
      "env": {
        "POSTGRES_PASSWORD": "change-me"
      },
      "ports": [
        {
          "port": 5432
        }
      ],
      "networks": [
        "backend"
      ],
      "healthcheck": "pg_isready -U postgres",
      "healthcheckInterval": 10
    },
    "web": {
      "image": "ghcr.io/acme/web:1.4.2",
      "cpu": 0.5,
      "ram": 512,
      "regionId": "<region-id>",
      "env": {
        "NODE_ENV": "production",
        "PORT": "8080"
      },
      "secrets": {
        "DATABASE_URL": "postgres://user:password@db:5432/app"
      },
      "mounts": {
        "/data": "<storage-id>"
      },
      "ports": [
        {
          "port": 8080,
          "protocol": "tcp"
        }
      ],
      "networks": [
        "backend"
      ],
      "entrypoint": "node server.js",
      "cwd": "/app",
      "user": "node",
      "needs": [
        "db:healthy"
      ],
      "healthcheck": "curl -f http://localhost:8080/health",
      "healthcheckInterval": 30,
      "healthcheckTimeout": 5,
      "healthcheckRetries": 3,
      "startTimeout": 60,
      "stopTimeout": 30,
      "minInstances": 1,
      "maxInstances": 3,
      "scaling": {
        "cpu": 70
      },
      "strategy": "rolling"
    }
  },
  "proxies": {
    "www.example.com": {
      "type": "http",
      "target": "web",
      "port": 8080,
      "strategy": "round-robin",
      "variant": "auto",
      "enforceHttps": true,
      "followRedirects": true,
      "preserveHeaders": true,
      "preserveHost": true,
      "preservePath": true,
      "preserveQuery": true,
      "verifyTls": true,
      "rules": [
        {
          "if": { "host": "www.example.com", "path": "/old/*", "method": "get" },
          "then": [
            { "type": "redirect", "from": "/old/*", "to": "/new", "statusCode": 301 },
            { "type": "setResponseHeader", "key": "X-Frame-Options", "value": "DENY" }
          ]
        }
      ]
    }
  },
  "dns": {
    "example.com": {
      "name": "example.com",
      "ttl": 300,
      "priority": 0,
      "records": [
        {
          "name": "www",
          "type": "CNAME",
          "value": "proxy.futrou.com",
          "ttl": 300
        },
        {
          "name": "@",
          "type": "MX",
          "value": "mail.example.com",
          "ttl": 3600,
          "priority": 10
        }
      ]
    }
  },
  "crons": {
    "cleanup": {
      "type": "http",
      "schedule": "30 14 * * *",
      "method": "POST",
      "url": "https://www.example.com/internal/cleanup",
      "headers": {
        "Authorization": "Bearer <token>"
      },
      "body": "{\"dryRun\":false}",
      "timeout": 30,
      "enabled": true
    }
  }
};
```

<!-- example:futrou.mjs:end -->

Then deploy. `deploy` validates `futrou.json` first, then works like Terraform: it prints a plan (create / update / delete), asks `Apply these changes? [y/N]` and only applies on `y` or `yes` (Enter cancels).

```bash
futrou init config                # creates futrou.json (or futrou.yaml with -f futrou.yaml)
futrou init mcp                   # adds the Futrou MCP server to .mcp.json and .cursor/mcp.json
futrou init skills                # installs the Futrou agent skill
futrou up                     # plan, confirm, apply (alias: futrou deploy)
futrou plan                      # show the plan only
futrou up -y                  # apply without asking (also automatic when CI=true)
futrou up --destroy           # delete only the resources declared in futrou.json
futrou up -f custom.json      # use a specific config file
futrou config                     # print the loaded configuration
futrou config pull --project demo # write the cloud project to futrou.json
```

Tear a project down with `futrou down` (alias `futrou teardown`). It plans the deletion of every cron, proxy, serverlet, storage, network and DNS zone in the project, then the project itself, and asks `[y/N]` first. It accepts the same `-y` and `-f` options and also skips the prompt when `CI=true`.

```bash
futrou plan --down                # show what would be deleted
futrou down -y                    # delete everything and the project
futrou dev                        # run commands.dev of the config
futrou start                      # run commands.start of the config
```

Top-level `region` (a region name or ID) is the default region of every network, serverlet, proxy, storage and cron in the project; a resource that sets its own `regionId` keeps it. An unknown region fails the deploy before anything is changed.

Top-level `env` and `secrets` (name to value) are passed to every serverlet; a serverlet's own `env`/`secrets` are merged on top, its value for a name wins, and a name it declares as env or as a secret replaces the project's declaration of either kind. A name may not be both env and a secret at the same level. Secrets are created as secret variables (Cloud never returns the value), and a serverlet's own `secrets` go only to that serverlet. Variables belong to a project, so `project` must be set.

Serverlet fields: `name`, `image`, optional `cpu` (cores, a number or a string such as `"0.5"`), `ram` (a number of MB, or a string with a binary unit: `"512M"`, `"512MiB"`, `"1.5GB"`), `regionId`, `env` and `secrets` (both name to value; Cloud keeps them as variables of the serverlet, which a deploy makes exact: listed ones are created or updated, others of that kind deleted; a secret's value is never returned by the API, so a deploy compares its mask and `futrou serverlet env set --secret` always rewrites it), `ports`, `mounts` (mount path to storage ID), `networks`, `entrypoint` (one string, for example `node server.js`; it is sent as written, and quotes keep an argument together as in `bash -c "a && b"`; an array is accepted and joined with spaces, quoting items that need it), `cwd`, `user`, `needs` (serverlets to wait for: `db`, `db:started` or `db:healthy`; they must be declared, and cycles are rejected), `healthcheck*`, `startTimeout`, `stopTimeout`, `minInstances`, `maxInstances`, `scaling`, `strategy` (how a new version replaces the running one: `rolling`, the default, or `replace`, which stops all old instances and then starts the new ones). Storages take an optional `size` in GB (decimals allowed). `cpu` and `size` take at most 3 decimals. Plans no longer exist: `serverletPlanId`, `storagePlanId` and `proxyPlanId` are validation errors.

`--workspace`/`-w` and `--project`/`-p` (names or IDs) work on every command that takes them (on `deploy`, `down` and `config`, `-p` is `--project-name`, the config file). Listings cover all projects of the default workspace, and `--project` narrows them. With no workspace set at all (an API token in CI, for example), `ls`, `logs` and `create` leave it to Cloud: your own workspace, or every workspace when listing as staff. `create` puts resources in the project `default` (created when missing) or in `--project`. `create`, `update`, `rm`, `show` and `metrics` take several names or IDs: `futrou serverlet create 1 2`, `futrou serverlet update 1 2 --cpu 1`, `futrou storage rm 1 2`; `create` gives all the same configuration.

Commands use singular names with `ls`/`rm`. The older plural names (`serverlets`, `proxies`, ...) and `list`/`delete` still work as hidden aliases. Flags can be written before or after the values (`futrou serverlet update <id> --cpu 1`). Everything after `--` is read as a value, and `exec` passes on its command unchanged, so put the flags of `exec` before the command. Every command that acts on a project, server, serverlet, network, proxy, DNS zone, storage or statico website takes its name (a domain for proxies and DNS zones) or its ID; a name is looked up among resources of that type, and when several share it the command lists their IDs and asks for one.

### Serverlets

```bash
futrou serverlet ls                            # all projects of the default workspace; --project <name> narrows it
                                               # status comes from the instances: running, starting, creating, pulling,
                                               # restarting, stopping, hibernated, failed or stopped
futrou serverlet show <name|id>
futrou serverlet create my-app                 # only the name: Cloud sets the image, size and the rest
futrou serverlet create my-app --image nginx:latest --cpu 0.5 --ram 512M   # --ram: MB, or 512MiB, 2G, ...
futrou serverlet update <name|id> --image nginx:1.25
futrou serverlet update <name|id> --cpu 1 --ram 2GiB
futrou serverlet rm <name|id>
futrou serverlet start <name|id>                    # wake it from hibernation, or start it fresh
futrou serverlet stop <name|id>
futrou serverlet restart <name|id>
futrou serverlet hibernate <name|id>                # sleep with its memory, until a request or a start
futrou serverlet logs <name|id>
futrou serverlet metrics <name|id>
futrou serverlet instance <name|id>                 # same as: instance ls <name|id>
futrou serverlet instance ls <name|id>
futrou serverlet instance restart <name|id> <instance-id>
futrou serverlet instance logs <name|id> <instance-id>
futrou serverlet instance metrics <name|id> <instance-id>
futrou serverlet env ls <name|id>                   # variables of the serverlet; a secret shows only as a mask
futrou serverlet env set <name|id> PORT=8080 NODE_ENV=production
futrou serverlet env set <name|id> --secret API_KEY=abc123   # a secret: the API never returns the value
futrou serverlet env rm <name|id> PORT
futrou serverlet env replace <name|id> PORT=8080 --secret API_KEY=abc123   # exactly these; none removes all
futrou serverlet shell <name|id>              # a lost connection is reconnected to the same shell
futrou serverlet shell <name|id> --detached   # start a shell, leave it running, print its shellId
futrou serverlet shell --attach <shell-id>    # connect to it ("~." leaves it running, exit ends it)
futrou serverlet exec <name|id> -- ls -la
futrou serverlet exec <name|id> --timeout 30s -- ./migrate.sh   # exits 124 if it has not finished by then
futrou serverlet exec <name|id> -- sh -c 'echo "$HOME" | tr a-z A-Z'   # several words keep their quoting
futrou serverlet metrics --logs <name|id>     # how many lines and bytes its logs take
```

### Logs

```bash
futrou logs web                          # serverlet logs, by name or ID: printed once, then it exits
futrou logs --live web                   # keep following new entries until interrupted
futrou logs --tail -t proxy app.example.com  # only the most recent entries
futrou logs --instance <instance-id> web # one serverlet instance
futrou logs -t proxy app.example.com     # also: waf, dns, storage, server, cron
futrou logs --ls -t proxy                # list what can be browsed
futrou logs --limit 100 --search error --start-at 2026-01-01T00:00:00Z web
```

Every resource also has its own `logs` command with the same flags, for example `futrou proxy logs <name|id>`, `futrou dns logs --tail <name|id>`, `futrou storage logs <name|id>` and `futrou serverlet logs <id>`. `--tail` uses the API's recent-logs endpoint where there is one (proxy, waf, dns, storage, cron); otherwise it keeps the last 100 entries. `--live` polls every 2 seconds and prints only new entries until interrupted; without it the logs are printed once and the command exits. `futrou proxy logs tail <name|id>` and `futrou dns logs tail <name|id>` print the recent entries once. `futrou proxy logs --waf <name|id>` (or `futrou logs -t waf <domain>`) shows what the proxy's WAF blocked.

### Metrics

Every resource with numbers has a `metrics` command (serverlets, instances, proxies, DNS zones, storages, networks, crons, servers), answering one block per window (1h, 24h, 7d, 30d).

```bash
futrou serverlet metrics <name|id>
futrou serverlet metrics --logs <name|id>    # how many lines and bytes its logs took (also: proxy, cron)
futrou proxy metrics <name|id>
futrou proxy metrics --waf <name|id>         # what the WAF blocked, with the countries it came from
futrou server metrics <name|id>
```

### Shell and exec

```bash
futrou serverlet shell <name|id>                  # interactive; a lost connection is resumed in the same shell
futrou serverlet shell <name|id> --detached       # start a shell nobody is attached to; prints its shellId
futrou serverlet shell --attach <shell-id>        # connect to it later (kept for an hour while nobody is attached)
futrou serverlet exec <name|id> -- ls -la         # run one command and exit with its exit code
futrou serverlet exec <name|id> --instance <instance-id> -- uptime
futrou serverlet exec <name|id> --timeout 30s -- ./migrate.sh   # exit 124 if it is still running after 30 s
futrou server shell <name|id>                     # the same for the machine itself
futrou server exec <name|id> --timeout 1m -- df -h
```

`exec` passes the words after `--` to the remote shell as the local shell split them, each quoted, so `-- sh -c 'echo "$HOME" | tr a-z A-Z'` runs `sh` with that script, and `$HOME` is the remote one. One word is a shell script as written (`-- 'ls | head'`). Put the flags of `exec` before the `--`. The output is the shell's, so it includes the echoed command; use the exit code for scripts.

### Networks

```bash
futrou network ls
futrou network show <name|id>
futrou network create --name backend [--ipv4 <cidr>] [--ipv6 <cidr>] [--internal] [--region <id>]
futrou network update <name|id> --name new-name
futrou network rm <name|id>
futrou network devices <name|id>
futrou network metrics <name|id>
```

Attach a serverlet to networks in `futrou.json` with `"networks": ["backend"]`.

### Proxies

```bash
futrou proxy ls
futrou proxy show <name|id>
futrou proxy create --domain app.example.com --target my-app --port 8080 --type http --https
futrou proxy update <name|id> --target new-target --port 9000
futrou proxy rm <name|id>
futrou proxy purge <name|id>
futrou proxy metrics <name|id>
futrou proxy metrics --waf <name|id>         # what the WAF blocked (also --logs: the size of the logs)
futrou proxy logs <name|id>
futrou proxy logs tail <name|id>
```

Proxy types: `http`, `tcp`, `udp`

### Crons

A cron calls a URL on a schedule (five cron fields, in UTC) and is free. Futrou runs it, once per slot, and keeps every run as two lines in the cron's log and in its metrics. `method` is `HEAD` when not set, `timeout` is how many seconds to wait for the answer (1-120, 20 when not set), and only the first 512 bytes of the answer are read.

```bash
futrou cron ls
futrou cron show <name|id>
futrou cron create ping --schedule "*/5 * * * *" --url https://example.com/health
futrou cron create report --schedule "0 6 * * 1" --method POST --url https://example.com/report --header "Authorization: Bearer $TOKEN" --body '{"week":true}' --timeout 60
futrou cron update <name|id> --schedule "*/10 * * * *" --timeout 30
futrou cron pause <name|id>
futrou cron resume <name|id>
futrou cron rm <name|id>
futrou cron metrics <name|id>
futrou cron logs <name|id>
futrou cron logs tail <name|id>
```

### Storage

```bash
futrou storage ls
futrou storage show <name|id>
futrou storage create --name data --size 10          # GB, decimals allowed
futrou storage update <name|id> --size 20
futrou storage rm <name|id>
futrou storage instance ls <name|id>
futrou storage metrics <name|id>
futrou storage logs <name|id>
futrou storage file ls <name|id> 'images/*'
futrou storage file info <name|id> images/logo.png
futrou storage file upload <name|id> ./local-dir remote/
futrou storage file download <name|id> remote/file.txt .
futrou storage file mkdir <name|id> remote/new-folder
futrou storage file move <name|id> remote/old.txt remote/new.txt
futrou storage file rm <name|id> old/
futrou storage sync <name|id> remote/ ./local-dir
futrou storage upload <name|id> remote/ ./local-dir     # one way: local to storage
futrou storage download <name|id> remote/ ./local-dir   # one way: storage to local
```

### Statico (static websites)

A statico website serves a folder of files (single or multi page) from `statico-<id>.<domain>` or a proxy that targets it. Each upload is a new **StaticoVersion**: only files whose sha256 differs from the served version are sent, files the selection no longer has are removed, and the switch is atomic (no downtime; the old files answer until the new version is activated, and an upload that fails changes nothing). Older versions stay for rollback. Every request, uploads included, uses the CLI's normal API token; Cloud checks it and forwards the files to the node, so the CLI never holds a node credential.

**Selecting files.** `include` is an object whose keys run in order. A key is a file, a folder or a glob, relative to the config file (the current directory on the command line) or absolute; `{js,css}` and `**` work. A key in a config must stay inside the folder of the config, also after links are followed, so a config you did not write cannot publish other files of your machine; to upload something outside it, type it: `futrou statico upload <name> --include ../dist`. Its value is `true` (include it: a folder's files land at the root of the website, a file or glob keeps its path relative to the config), a destination in the website (`"./"` is the root: a folder's files land below it, a file with a name as destination is renamed) or `false` (leave out what it matches from the files selected so far). So `{"./dist": "./", "./dist/*.map": false, "./dist/drafts": false}` uploads `dist` at the root without source maps and drafts. Without `include` the folder of the config is uploaded to the root. Hidden files and folders (such as `.env`, `.git` and `.futrou`) and `.map` files found in a folder or by a glob are never uploaded, so a secret cannot go up by accident; name one on purpose (`./dist/.well-known`, `./dist/app.js.map`) to include it. The config file is never uploaded either, and links are not followed.

**Pages.** (`htmlToFolders`, on by default.) Every `page.html` or `page.htm` is also copied as `page/index.html` (and `index.htm` as `index.html`) unless that path exists, so a proxy serves `/page` (`htmlToFolders: false` or `--html-to-folders=false` turns it off). A `_redirects` file at the root of the website uses the syntax of [Cloudflare Pages](https://developers.cloudflare.com/pages/configuration/redirects/): `source destination [status]` per line, `#` comments, `:name` placeholders, a `*` splat used as `:splat`, status 301, 302 (default), 303, 307 or 308. It sets the redirects of the version after the version is created and is not uploaded; lines that cannot be converted (status 200 proxying, queries in the source) are reported as warnings and skipped. Prefer the `_redirects` file; `redirects` in `futrou.json` (`{"from": "/old", "to": "/new", "statusCode": 301}`, `from` optional) is also accepted and comes first.

**Links.** The CLI never writes or deletes outside the folder it works in: a symbolic link that leads out of it (at the destination of a download, at the config, lock or MCP file) is refused, and `.futrou` and the folders in it must not be links. A storage listing with a path that leaves the download folder stops the download.

**Staging.** The selected files are copied to `.futrou/statico/<name>/<version>` next to the config and uploaded from there, so a file edited during the upload cannot make a half-new version. `.futrou` is cleared at the start of every `up` and `statico upload` (its `cache` folder, with the hashes and the install record, is kept; `.futrou` is made only when needed and ignores itself), and the staged files are removed when the upload worked; after a failure they stay for inspection. A terminal shows the batch being sent with a percentage per file and a total; otherwise each file is printed as it starts and finishes, with the total so far.

A website declared under `statico` in `futrou.json` is uploaded by `futrou up` every time (the plan shows what changes: a change of the files or of how the website answers; nothing happens when the served version already has exactly these files and answers). `futrou statico upload` with no `--include` uses the declared selection.

```bash
futrou statico upload                                # the folder's files, to a website named like the folder
futrou statico upload --include ./dist --exclude './dist/*.map' docs
futrou statico upload --include ./dist --fallback-file /index.html --fallback-status 200 docs
futrou statico upload --version release-2 docs       # serves the version release-2 if it exists, else uploads it
futrou statico upload --activate=false --include ./dist docs
futrou statico version ls docs                       # all the versions, newest first
futrou statico version rm --version release-1 docs   # delete a version (not the served one)
futrou statico version activate --version release-1 docs   # serve that version (a rollback when it is older)
futrou statico download docs                         # the latest version as docs-<version>.tar.gz
futrou statico download --version release-1 docs
futrou statico ls
futrou statico show docs
futrou statico rm docs
```

`futrou statico upload` (the older `deploy` and `up` still work) is the only upload command: it creates the website on the first run, finds it on later ones, compares the files with the served version and sends only what changed. With no name it uses the one website `futrou.json` declares, else the name of the current folder; with no `--include` it uses the declared selection, else the whole folder at the root. `--include SOURCE[:DESTINATION]` and `--exclude SOURCE` are repeatable: includes run in the order given, then the excludes (the same as `SOURCE: false`). Other options: `--version <name>`, `--empty`, `--activate=false`, `--html-to-folders=false`, `--default-file`, `--default-status`, `--fallback-file`, `--fallback-status` (a single page app: `--fallback-file /index.html --fallback-status 200`), and `--region` and `--public=false` for a website the upload creates (`futrou plan` shows what a deploy would upload). `futrou statico version ls` lists the versions and `futrou statico version activate --version <name>` serves one (`versions` and `activate` still work).

### DNS

```bash
futrou dns ls
futrou dns show <name|id>
futrou dns create --name example.com
futrou dns update <name|id> --name example.org
futrou dns rm <name|id>
futrou dns metrics <name|id>
futrou dns logs <name|id>
futrou dns logs tail <name|id>
futrou dns record ls <name|id>
futrou dns record show <name|id> <record-id>
futrou dns record create <name|id> --name www --type A --value 203.0.113.10 --ttl 300
futrou dns record update <name|id> <record-id> --value 203.0.113.11
futrou dns record rm <name|id> <record-id>
```

### Projects

```bash
futrou project ls
futrou project show <name|id>
futrou project create --name my-project
futrou project update <name|id> --display-name "My Project"
futrou project rm <name|id>
```

### Workspaces

There are no `workspace` commands: the workspaces are managed in the web app. `futrou switch` chooses the default one, `futrou limits` shows its resource limits.

```bash
futrou switch                     # choose the default workspace from a list
futrou switch acme                # or by name or ID
futrou limits                     # resource limits of the default workspace
futrou limits -w acme             # of another workspace
```

### Servers

Servers belong to the workspace and are not part of `futrou.json`.

```bash
futrou server ls                                # --status online|degraded|offline|pending
futrou server show <name|id>
futrou server create --name edge-1 --region <region-id>
futrou server update <name|id> --name edge-2
futrou server restart <name|id>
futrou server rm <name|id>
futrou server logs <name|id>                       # the node's own output
futrou server logs <name|id> --type proxy --id <proxy-id>   # also: stderr, dns, waf, storage, or a resource type
futrou server metrics <name|id>
futrou server shell <name|id>
futrou server shell <name|id> --detached
futrou server shell --attach <shell-id>
futrou server exec <name|id> --timeout 1m -- ls -la
```

### Other

```bash
futrou upgrade                    # upgrade CLI to latest
futrou upgrade 2.0.5              # upgrade/downgrade to specific version
futrou config init                # create a futrou.json with the default project name
futrou config schema              # print the JSON Schema of futrou.json
futrou version
futrou license
```

### Docker Compose

Without a futrou config, `futrou up` and `futrou down` use a Compose file: services become serverlets (`image`, `command`/`entrypoint` joined into `entrypoint`, `environment`, container `ports`, `networks`, `working_dir`, `user`, `healthcheck`, `stop_grace_period`, `deploy.replicas`, `deploy.resources.limits` as `cpu` and `ram`; a `memory` number without a unit is MB, or bytes when above 1048576), `depends_on` becomes `needs` (`service_healthy` becomes `db:healthy`), top-level `networks` become networks and named `volumes` become storages and mounts. `${VARIABLES}` are expanded. Everything else (`build`, `restart`, bind mounts, `env_file`, ...) is logged as a warning and skipped. Compose has no regions, so set them (and a storage `size`) in `x-futrou` mappings (top level, on a service, or on a volume); the file is never rewritten.

```yaml
name: website
x-futrou: { workspace: acme, region: europe }
services:
  web:
    image: nginx
    x-futrou: { regionId: <region-id> }
```

### Commands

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
futrou server ls [--workspace|-w <string>] [--region <string>] [--status <string>...]       # List servers
futrou server show <name|id>... [--workspace|-w <string>]                                   # Show a server by name or ID
futrou server create --name <string> [--region <string>] [--workspace|-w <string>]          # Create a server in the workspace
futrou server update <name|id>... [--name <string>] [--ipv4 <string>] [--ipv6 <string>] [--workspace|-w <string>]  # Update a server
futrou server restart <name|id> [--workspace|-w <string>]                                   # Restart a server
futrou server rm <name|id>... [--workspace|-w <string>]                                     # Delete a server
futrou server metrics <name|id>... [--workspace|-w <string>]                                # Show server metrics
futrou server logs <name|id> [--type <string>] [--id <string>] [--instance <string>] [--workspace|-w <string>] [LOG-OPTIONS]  # View server logs

futrou serverlet ls [--workspace|-w <string>] [--project|-p <string>]                             # List serverlets (--project: only one project)
futrou serverlet show <name|id>... [--workspace|-w <string>] [--project|-p <string>]              # Show a serverlet by name or ID
futrou serverlet create <name>... [--name <string>] [--image <string>] [--cpu <string>] [--ram <string>] [--workspace|-w <string>] [--project|-p <string>]  # Create serverlets in the default project, or in --project
futrou serverlet update <name|id>... [--name <string>] [--image <string>] [--cpu <string>] [--ram <string>] [--workspace|-w <string>] [--project|-p <string>]  # Update a serverlet
futrou serverlet rm <name|id>... [--workspace|-w <string>] [--project|-p <string>]                # Delete a serverlet
futrou serverlet start <name|id> [--workspace|-w <string>] [--project|-p <string>]                # Start a serverlet: wake it from hibernation, or start it fresh
futrou serverlet stop <name|id> [--workspace|-w <string>] [--project|-p <string>]                 # Stop a serverlet
futrou serverlet restart <name|id> [--workspace|-w <string>] [--project|-p <string>]              # Restart a serverlet
futrou serverlet hibernate <name|id> [--workspace|-w <string>] [--project|-p <string>]            # Hibernate a serverlet: it sleeps with its memory until a request or a start
futrou serverlet logs <name|id> [--workspace|-w <string>] [--project|-p <string>] [LOG-OPTIONS]   # View serverlet logs
futrou serverlet metrics <name|id>... [--logs] [--workspace|-w <string>] [--project|-p <string>]  # Show serverlet metrics
futrou serverlet instance <name|id> [--workspace|-w <string>] [--project|-p <string>]             # Manage serverlet instances
futrou serverlet instance ls <name|id> [--workspace|-w <string>] [--project|-p <string>]          # List serverlet instances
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

---

## REST API

Base URL: `https://api.futrou.com`  
Auth: `Authorization: Bearer <token>`  
OpenAPI spec: `GET /v2/openapi.json`

### Auth

```
POST /v2/auth/login
{ "email": "...", "password": "..." }
→ { apiToken: { id, token }, user: { ... } }

# The stored API key is: <apiToken.id>-<apiToken.token>
```

### Key endpoints

Full spec: `GET https://api.futrou.com/v2/openapi.json`  
Interactive docs: https://api.futrou.com/#v2

```
# API tokens
GET    /v2/api-tokens
POST   /v2/api-tokens
GET    /v2/api-tokens/filters
GET    /v2/api-tokens/{apiTokenId}
PATCH  /v2/api-tokens/{apiTokenId}
DELETE /v2/api-tokens/{apiTokenId}

# Users
GET    /v2/users
GET    /v2/users/filters
GET    /v2/users/{userId}
PATCH  /v2/users/{userId}
DELETE /v2/users/{userId}
POST   /v2/users/{userId}/update-password
POST   /v2/users/{userId}/update-email
POST   /v2/users/{userId}/update-mfa
POST   /v2/users/{userId}/setup-mfa

# Workspaces
GET    /v2/workspaces
POST   /v2/workspaces
GET    /v2/workspaces/filters
GET    /v2/workspaces/{workspaceId}
PATCH  /v2/workspaces/{workspaceId}
DELETE /v2/workspaces/{workspaceId}
GET    /v2/workspaces/{workspaceId}/limits
GET    /v2/workspaces/{workspaceId}/contact
PATCH  /v2/workspaces/{workspaceId}/contact
GET    /v2/workspaces/{workspaceId}/projects
GET    /v2/workspaces/{workspaceId}/projects/{projectId}
GET    /v2/workspaces/{workspaceId}/projects/filters
GET    /v2/workspaces/{workspaceId}/users
POST   /v2/workspaces/{workspaceId}/users
GET    /v2/workspaces/{workspaceId}/users/filters
GET    /v2/workspaces/{workspaceId}/users/{workspaceUserId}
PATCH  /v2/workspaces/{workspaceId}/users/{workspaceUserId}
DELETE /v2/workspaces/{workspaceId}/users/{workspaceUserId}

# Projects
GET    /v2/projects
POST   /v2/projects
GET    /v2/projects/filters
GET    /v2/projects/{projectId}
PATCH  /v2/projects/{projectId}
DELETE /v2/projects/{projectId}
GET    /v2/projects/{projectId}/config
POST   /v2/projects/{projectId}/transfer
POST   /v2/projects/{projectId}/clone

# Variables
GET    /v2/variables
POST   /v2/variables
GET    /v2/variables/filters
GET    /v2/variables/{variableId}
PATCH  /v2/variables/{variableId}
DELETE /v2/variables/{variableId}

# Dns
GET    /v2/dns
POST   /v2/dns
GET    /v2/dns/filters
GET    /v2/dns/{dnsId}
PATCH  /v2/dns/{dnsId}
DELETE /v2/dns/{dnsId}
GET    /v2/dns/{dnsId}/metrics
GET    /v2/dns/{dnsId}/logs
GET    /v2/dns/{dnsId}/logs/tail
POST   /v2/dns/{dnsId}/purge
GET    /v2/dns/{dnsId}/export
POST   /v2/dns/{dnsId}/import
GET    /v2/dns/{dnsId}/records
POST   /v2/dns/{dnsId}/records
GET    /v2/dns/{dnsId}/records/filters
GET    /v2/dns/{dnsId}/records/{dnsRecordId}
PATCH  /v2/dns/{dnsId}/records/{dnsRecordId}
DELETE /v2/dns/{dnsId}/records/{dnsRecordId}

# Activities
GET    /v2/activities
GET    /v2/activities/filters

# Crons
GET    /v2/crons
POST   /v2/crons
GET    /v2/crons/filters
GET    /v2/crons/{cronId}
PATCH  /v2/crons/{cronId}
DELETE /v2/crons/{cronId}
GET    /v2/crons/{cronId}/metrics
GET    /v2/crons/{cronId}/logs
GET    /v2/crons/{cronId}/logs/tail
GET    /v2/crons/{cronId}/logs/metrics
POST   /v2/crons/test

# Proxies
GET    /v2/proxies
POST   /v2/proxies
GET    /v2/proxies/filters
POST   /v2/proxies/check
GET    /v2/proxies/{proxyId}
PATCH  /v2/proxies/{proxyId}
DELETE /v2/proxies/{proxyId}
GET    /v2/proxies/{proxyId}/metrics
GET    /v2/proxies/{proxyId}/logs
GET    /v2/proxies/{proxyId}/logs/tail
POST   /v2/proxies/{proxyId}/purge
POST   /v2/proxies/{proxyId}/verify

# Networks
GET    /v2/networks
POST   /v2/networks
GET    /v2/networks/filters
GET    /v2/networks/{networkId}
PATCH  /v2/networks/{networkId}
DELETE /v2/networks/{networkId}
GET    /v2/networks/{networkId}/metrics
GET    /v2/networks/{networkId}/devices

# Regions
GET    /v2/regions
POST   /v2/regions
GET    /v2/regions/filters
GET    /v2/regions/{regionId}
PATCH  /v2/regions/{regionId}
DELETE /v2/regions/{regionId}

# Servers
GET    /v2/servers
POST   /v2/servers
GET    /v2/servers/filters
POST   /v2/servers/{serverId}/join
POST   /v2/servers/{serverId}/reset-join
POST   /v2/servers/{serverId}/leave
GET    /v2/servers/{serverId}
PATCH  /v2/servers/{serverId}
DELETE /v2/servers/{serverId}
GET    /v2/servers/{serverId}/logs
GET    /v2/servers/{serverId}/metrics

# Storages
GET    /v2/storages
POST   /v2/storages
GET    /v2/storages/filters
GET    /v2/storages/{storageId}
PATCH  /v2/storages/{storageId}
DELETE /v2/storages/{storageId}
GET    /v2/storages/{storageId}/instances
GET    /v2/storages/{storageId}/metrics
GET    /v2/storages/{storageId}/logs
GET    /v2/storages/{storageId}/logs/tail
GET    /v2/storages/{storageId}/files
POST   /v2/storages/{storageId}/files/mkdir/*
POST   /v2/storages/{storageId}/files/move/*
GET    /v2/storages/{storageId}/files/*
PUT    /v2/storages/{storageId}/files/*
DELETE /v2/storages/{storageId}/files/*

# Serverlets
GET    /v2/serverlets
POST   /v2/serverlets
GET    /v2/serverlets/filters
GET    /v2/serverlets/{serverletId}/icon
GET    /v2/serverlets/{serverletId}
PATCH  /v2/serverlets/{serverletId}
DELETE /v2/serverlets/{serverletId}
GET    /v2/serverlets/{serverletId}/instances
GET    /v2/serverlets/{serverletId}/instances/{instanceId}
POST   /v2/serverlets/{serverletId}/instances/{instanceId}/start
POST   /v2/serverlets/{serverletId}/instances/{instanceId}/stop
POST   /v2/serverlets/{serverletId}/instances/{instanceId}/restart
POST   /v2/serverlets/{serverletId}/instances/{instanceId}/exec
GET    /v2/serverlets/{serverletId}/instances/{instanceId}/metrics
GET    /v2/serverlets/{serverletId}/instances/{instanceId}/logs
GET    /v2/serverlets/{serverletId}/instances/{instanceId}/users
GET    /v2/serverlets/{serverletId}/instances/{instanceId}/processes
POST   /v2/serverlets/{serverletId}/start
POST   /v2/serverlets/{serverletId}/stop
POST   /v2/serverlets/{serverletId}/restart
POST   /v2/serverlets/{serverletId}/wake
POST   /v2/serverlets/{serverletId}/exec
POST   /v2/serverlets/{serverletId}/sync
GET    /v2/serverlets/{serverletId}/metrics
GET    /v2/serverlets/{serverletId}/logs
GET    /v2/serverlets/{serverletId}/users
GET    /v2/serverlets/{serverletId}/processes
```

### Example: deploy via API

```bash
# 1. Login
TOKEN=$(curl -s -X POST https://api.futrou.com/v2/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"you@example.com","password":"secret"}' \
  | jq -r '"\(.apiToken.id)-\(.apiToken.token)"')

# 2. Create serverlet
curl -X POST https://api.futrou.com/v2/serverlets \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"my-app","image":"nginx:latest","minInstances":1,"maxInstances":2}'
```

### Error format

```json
{
  "message": "Human-readable error",
  "requestId": "...",
  "errors": [{ "field": "name", "message": "...", "code": "..." }]
}
```

---

## MCP

Futrou provides an MCP server at `https://mcp.futrou.com` for AI agents to interact with your workspace, manage projects and services, and more.

### Add to Claude Code

```bash
claude mcp add futrou --transport http https://mcp.futrou.com \
  --header "Authorization: Bearer <your-api-token>"
```

Or add to your project's `.mcp.json`:

```json
{
  "mcpServers": {
    "futrou": {
      "type": "http",
      "url": "https://mcp.futrou.com",
      "headers": {
        "Authorization": "Bearer <your-api-token>"
      }
    }
  }
}
```

Once connected, the AI agent can list and manage your serverlets, proxies, networks, storages, projects, DNS zones, and more directly through natural language — no CLI commands needed.

### Authentication

Use your Futrou API token in the `Authorization` header:

```
Authorization: Bearer <token>
```

Get a token by running `futrou login` and reading `~/.futrou/cli.json`, or from the Futrou dashboard.

### Docs

- REST API: https://api.futrou.com/v2
- MCP server: https://mcp.futrou.com
- Full API docs: https://api.futrou.com
