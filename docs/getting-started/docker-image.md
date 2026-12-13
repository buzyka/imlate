[Docs](../README.md) / [Getting Started](README.md) / Docker Image

# Running imlate with Docker

Pre-built production images are published to GitHub Container Registry on every release. No Go toolchain or repository clone required.

## Prerequisites

- Docker 20.10+ (or Podman)
- A running **MySQL 8** instance accessible from the container
- An `AUTH_TOKEN_SECRET` value of at least 32 characters

## Pull the image

```bash
docker pull ghcr.io/buzyka/imlate:2.7.0
```

Available tags:

| Tag | Description |
|-----|-------------|
| `2.7.0` | Specific release version. **Pin a version** for production and reproducible setups |
| `latest` | Most recent published release. Convenient for a quick try, but it changes with every release |
| `my-feature-dev` | Dev build from a branch (see [Dev images](#dev-images)) |

Release versions are listed on the [GitHub Releases page](https://github.com/buzyka/imlate/releases). Image tags have no leading `v`: release `v2.7.0` is image tag `2.7.0`.

### Supported platforms

Images are multi-platform: `linux/amd64` and `linux/arm64` (including Apple Silicon). Docker picks the right one automatically.

Releases before `2.7.0` are `linux/amd64` only. To run one of them on an ARM machine, force emulation with `--platform linux/amd64` (or `platform: linux/amd64` in Compose).

## Environment variables

### Required

| Variable | Description | Example |
|----------|-------------|---------|
| `AUTH_TOKEN_SECRET` | JWT signing secret — **minimum 32 characters** | output of `openssl rand -hex 32` |
| `DATABASE_HOST` | MySQL host | `db` |
| `DATABASE_USERNAME` | MySQL user | `imlate` |
| `DATABASE_PASSWORD` | MySQL password | a strong random password |
| `DATABASE_NAME` | MySQL database name | `tracker` |

`imlate` and `tracker` are only example names: use whatever user and database you created in MySQL. The `trackme` user you may see in the repository's `docker-compose.yml` belongs to the local development environment and is not related to the published image.

### Optional

| Variable | Default | Description |
|----------|---------|-------------|
| `APP_PORT` | `8080` | HTTP listen port inside the container |
| `DATABASE_PORT` | `3306` | MySQL port |
| `ENVIRONMENT` | `production` | Runtime environment (`development`, `staging`, `production`) |
| `APP_LOCAL_TIMEZONE` | `UTC` | IANA timezone for the application (e.g. `Europe/London`) |
| `DEBUG` | `false` | Enable verbose debug logging |

For iSAMS ERP integration variables see the [Configuration Reference](configuration.md).

## Minimal `docker run` example

Keep secrets in an env file instead of the command line, so they do not end up in your shell history. The command below generates a random `AUTH_TOKEN_SECRET`; replace the `<...>` placeholders with your MySQL connection details:

```bash
cat > imlate.env <<EOF
AUTH_TOKEN_SECRET=$(openssl rand -hex 32)
DATABASE_HOST=<mysql-host>
DATABASE_USERNAME=<mysql-user>
DATABASE_PASSWORD=<mysql-password>
DATABASE_NAME=tracker
EOF

docker run -d \
  --name imlate \
  -p 8080:8080 \
  --env-file imlate.env \
  ghcr.io/buzyka/imlate:2.7.0
```

Verify it is running:

```bash
curl http://localhost:8080/ping
# {"message":"pong"}
```

Then log in and change the default passwords: see [First-run database initialisation](#first-run-database-initialisation).

## Docker Compose example

Create a `.env` file next to `docker-compose.yml` with random passwords and secret. Compose reads it automatically. **Do not commit it** to version control.

```bash
cat > .env <<EOF
IMLATE_VERSION=2.7.0
MYSQL_ROOT_PASSWORD=$(openssl rand -hex 24)
MYSQL_PASSWORD=$(openssl rand -hex 24)
AUTH_TOKEN_SECRET=$(openssl rand -hex 32)
EOF
```

If you write your own values instead, avoid `$` in them: Compose treats it as a variable reference.

```yaml
services:
  db:
    image: mysql:8.4
    environment:
      MYSQL_ROOT_PASSWORD: ${MYSQL_ROOT_PASSWORD:?set MYSQL_ROOT_PASSWORD in .env}
      MYSQL_DATABASE: tracker
      MYSQL_USER: imlate
      MYSQL_PASSWORD: ${MYSQL_PASSWORD:?set MYSQL_PASSWORD in .env}
    volumes:
      - db_data:/var/lib/mysql
    healthcheck:
      # $$ makes the shell inside the container expand the variable, so the password is not written here.
      # 127.0.0.1 forces TCP: it answers only once MySQL has finished its first-run initialisation.
      test: ["CMD-SHELL", "mysqladmin ping -h 127.0.0.1 -u \"$$MYSQL_USER\" -p\"$$MYSQL_PASSWORD\""]
      interval: 5s
      timeout: 5s
      retries: 10

  app:
    image: ghcr.io/buzyka/imlate:${IMLATE_VERSION:?set IMLATE_VERSION in .env}
    ports:
      - "8080:8080"
    environment:
      AUTH_TOKEN_SECRET: ${AUTH_TOKEN_SECRET:?set AUTH_TOKEN_SECRET in .env}
      DATABASE_HOST: db
      DATABASE_PORT: 3306
      DATABASE_USERNAME: imlate
      DATABASE_PASSWORD: ${MYSQL_PASSWORD:?set MYSQL_PASSWORD in .env}
      DATABASE_NAME: tracker
    volumes:
      - storage_data:/app/storage
    restart: unless-stopped
    depends_on:
      db:
        condition: service_healthy

volumes:
  db_data:
  storage_data:
```

Start it:

```bash
docker compose up -d
docker compose ps   # app becomes "healthy" once /ping answers
```

## Ports

The container listens on port `8080` by default. Override with the `APP_PORT` environment variable and adjust your port mapping accordingly:

```bash
-e APP_PORT=9090 -p 9090:9090
```

## Health check

The application exposes a health endpoint at `GET /ping`:

```bash
curl http://localhost:8080/ping
# {"message":"pong"}
```

Images from `2.7.0` have a built-in Docker `HEALTHCHECK` that calls `/ping` (and follows `APP_PORT`), so `docker ps` shows the health status without extra configuration. `curl` is included in the image if you want to define your own check:

```yaml
healthcheck:
  test: ["CMD", "curl", "-fsS", "http://localhost:8080/ping"]
  interval: 10s
  timeout: 5s
  retries: 5
```

Images before `2.7.0` contain neither `curl` nor `wget`. For those, check the port with bash instead:

```yaml
healthcheck:
  test: ["CMD", "bash", "-c", "exec 3<>/dev/tcp/127.0.0.1/8080"]
```

## First-run database initialisation

On every start the application automatically applies any pending database migrations. If the database is empty, the full schema is created and two default users are seeded:

| Username | Password | Role | Used for |
|----------|----------|------|----------|
| `admin` | `admin` | admin | Admin panel (`/admin`) and admin API (`/admin-api`) |
| `terminal` | `terminal` | terminal | Tracking devices (`/track`) |

> ⚠️ **These passwords are public. Change both of them before the instance is reachable by anyone else.**

### Change the admin password

In the admin panel, or with the API (the example uses [`jq`](https://jqlang.org/) to read JSON responses):

```bash
# 1. Log in with the default credentials
TOKEN=$(curl -s -X POST http://localhost:8080/login \
  -H "Content-Type: application/json" \
  -d '{"username": "admin", "password": "admin"}' | jq -r .access_token)

# 2. Get your user id
USER_ID=$(curl -s http://localhost:8080/admin-api/current-user \
  -H "Authorization: Bearer $TOKEN" | jq -r .id)

# 3. Set a new password (at least 6 characters)
curl -X PUT "http://localhost:8080/admin-api/users/$USER_ID/password" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"password": "<new-strong-password>"}'
```

### Change the terminal password

Use the same `PUT /admin-api/users/{id}/password` call with the `terminal` user's id (list users with `GET /admin-api/users`). Alternatively, register the terminal again: this generates a new random password and returns it as `auth_token`.

```bash
curl -X POST http://localhost:8080/register-terminal \
  -H "Content-Type: application/json" \
  -d '{"admin_login": "admin", "admin_password": "<admin-password>", "terminal_name": "terminal", "force_update": true}'
```

Either way, the old terminal password stops working immediately: update it on every tracking device that uses this terminal account. See the [API reference](../api/README.md).

Migrations are idempotent — restarting the container against an already-initialised database is always safe, and it never resets changed passwords.

## Persistent storage

The container writes uploaded images and theme files to `storage/` inside the container. Mount a volume to keep them across restarts (already included in the Compose example above):

```yaml
volumes:
  - storage_data:/app/storage
```

## Dev images

Images built from feature branches are tagged `<name>-dev` and can be triggered manually from the GitHub Actions tab. They are intended for testing only and are never tagged `latest`.

---

Back to [Getting Started](README.md) · [Configuration Reference](configuration.md)
