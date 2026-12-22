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
