# Self-hosting Quittance

Quittance is one program plus PostgreSQL 16. This guide installs both, with containers or without, and covers
the reverse proxy, upgrades, backup and restore. For running it day to day see `docs/operations/runbook.md`.

## What exists today

Built: the server, the migrations, the health endpoints, the first-run setup, signing in, organisations, members with
roles, API keys, the audit log, and the web application for these; and, in the API only, the signed ledger of each
organisation with its keys and policy, domains with their proofs, vantage points, findings (one at a time or as a file of
nuclei), cases with their scheduled checks, verified closures and the watch over them, and evidence packs. **Not yet
built:** the pages for what is in the API only, connectors, risk acceptance, attested closures, and signing in through
another system (SSO). The server sends no email. `PROJECT_STATUS.md` says what works.

No release, binary or container image is published. Every installation is built from the source.

## What has been verified

| Claim | How | Result |
|---|---|---|
| `deploy/compose.yaml` is valid, and refused while any password or the master key is missing | `scripts/lint-deploy.sh` (`docker compose config`, no engine) on the development machine | Passed 2026-12-24 |
| The build steps of the `Dockerfile` work with only the files that `.dockerignore` lets through | The same `pnpm` and `go build` commands run by hand on Windows on a filtered copy of the source; the Linux binary was compiled but not run | Passed 2026-12-24 |
| `deploy/bootstrap-roles.sh` creates the roles and can run again; `quittance migrate` and `quittance server` work with them; the server refuses the owner role | Run against PostgreSQL 16.15 on Windows, without containers | Passed 2026-12-24 |
| The backup and restore commands keep data, owners, grants and row-level security | The same `pg_dump`, rename, bootstrap and `pg_restore` steps, without containers, with one test table | Passed 2026-12-24 |
| The image builds, the stack starts, the restrictions on the containers are in force, and backup and restore work in it | `.github/workflows/container.yml` on a GitHub runner; the development machine has no Docker engine | Passed on `main` on 2026-12-24 |
| Setup with the token from the log, signing in, the token chosen in `QUITTANCE_SETUP_TOKEN`, `QUITTANCE_TRUSTED_PROXIES`, session timeouts, `quittance reset-password` | Go tests against the server and PostgreSQL 16.15 on Windows, without containers, among them `TestStackJourney` with the script that the workflow runs | Passed 2026-12-24 |
| The same in the compose stack: setup, signing in, data after a restart and after `docker compose down`, the address of a proxy on the host, resetting a password, accounts after a restore | New steps of `.github/workflows/container.yml` | **Not verified when this was written.** Look at the latest run of that workflow |
| Installation on a Linux host without containers, the systemd unit, the nginx and Caddy examples, a real TLS certificate | — | **Not verified** |
| `quittance vantage` enrols, works, survives a stop, a kill and a restart of the server, and ends when it is revoked | `TestVantageProcesses` in `cmd/quittance`: a server and three vantage points as processes on one Windows machine, with fake name servers | Passed 2026-12-24 |
| The whole loop, from a proven domain to a pack that `quittance verify` accepts, goes on when the server or a vantage point is killed | `TestTheClosureLoopBetweenProcesses` in `cmd/quittance`: a server and two vantage points as processes on one Windows machine, with fake name servers and targets | Passed 2026-12-24 |
| `deploy/compose.vantage.yaml` is valid, needs the address of the server, and gets no secret of it | `scripts/lint-deploy.sh` | Passed 2026-12-24 |
| A vantage point in a container can write its state to the volume, and is the same after a restart | `.github/workflows/container.yml` | **Not verified when this was written**, for want of a Docker engine. Look at the latest run |
| A vantage point on another machine, through a reverse proxy and TLS | — | **Not verified** |
| Upgrade from one version to a later one | — | **Not verified**: there is only one version |
| Memory, CPU and disk needs | — | **Not measured** |

## Requirements

- A 64-bit Linux host. CI tests x86-64 only.
- PostgreSQL 16, one server instance (cluster) for each installation. `docs/deployment/database.md` explains
  why two installations must not share one. The compose file brings its own.
- Outgoing connections from the server to the internet: DNS (port 53, UDP and TCP) to the resolvers and to the name servers of any checked domain, and TCP to
  any port that is to be checked. The vantage point inside the server needs them.
- A synchronised clock on the server and on every vantage point. A vantage point that is off by more than 2 seconds gets no work.
- A domain name, a TLS certificate and a reverse proxy. Signing in needs HTTPS.
- With containers: Docker Engine 28.0.0 or later with BuildKit and the Compose plugin, and internet access while
  building. **Do not use an older engine:** it lets other hosts on the same network segment reach ports that are
  published on `127.0.0.1`, and so use the server without TLS and without the proxy
  ([Docker documentation](https://docs.docker.com/engine/network/port-publishing/)).
  `docker version --format '{{.Server.Version}}'` shows the version.
- One clone for each installation with containers. All clones on a machine use the same containers and the same
  data unless you separate them: see "A second installation on the same machine".
- Without containers: Go 1.27.5, Node.js 22.22.2 or later and pnpm 10.12.4 on the machine that builds. The
  machine that runs the binary needs none of them.

## Install with containers

`deploy/compose.yaml` starts these services in this order:

| Service | What it does | Connects to PostgreSQL as |
|---|---|---|
| `database` | PostgreSQL 16; data is in the volume `quittance_database-data`; not reachable from outside the stack | — |
| `bootstrap` | Creates the roles and the database, sets the two passwords, exits | superuser |
| `migrate` | Runs `quittance migrate`, exits | `quittance_owner` |
| `server` | Runs `quittance server` on port 8080 of `127.0.0.1` | `quittance_app` |
| `server-health` | Asks the server for `/readyz`; its health is the health of the server | — |

The server image contains the binary and CA certificates, and no shell or other program. It runs as user
65532 with a read-only file system, without capabilities and without a way to gain privileges.
`server-health` exists because nothing inside that image could send a request to the server.

1. Get the source and go to the `deploy` directory. Run every `docker compose` command from there.

   ```sh
   git clone https://github.com/Mohith-c7/quittance.git
   cd quittance/deploy
   ```

2. Create the settings file. Put a different password on each of the three empty password lines; `openssl rand -hex 32`
   generates one. Put the output of `openssl rand -base64 32` on the line of `QUITTANCE_MASTER_KEY`. There are no defaults:
   Compose stops with `required variable ... is missing a value` until all four are set.

   ```sh
   cp .env.example .env
   chmod 600 .env
   ```

3. Build and start:

   ```sh
   docker compose build
   docker compose up --detach
   ```

4. Check it:

   ```sh
   docker compose ps --all
   curl http://127.0.0.1:8080/healthz
   curl http://127.0.0.1:8080/readyz
   ```

   `bootstrap` and `migrate` must show `Exited (0)`, `server-health` must become `healthy`, and `/readyz` must
   answer `{"status":"ready",...}`. Otherwise see the runbook.

5. Copy the master key to a safe place that is not on this machine and not with the database backups. Nobody can recover
   it, and without it no ledger can continue. See "The master key" in `docs/operations/runbook.md`.

6. Decide which DNS resolvers the checks use. The default, `1.1.1.1,8.8.8.8`, sends the names that are checked to Cloudflare and Google.
   `QUITTANCE_DNS_RESOLVERS` in `.env` replaces them. Do not use a resolver that knows internal names, filters or rewrites answers.

7. Put a reverse proxy in front and set `QUITTANCE_TRUSTED_PROXIES` ("Reverse proxy and TLS" below).

8. Set the installation up ("First sign-in" below).

9. Add vantage points on other machines (below). The default policy wants 2 of 3 to agree, and the server has only one.

The server logs one warning at start, `the connection to the database can be unencrypted`. That is expected
here: the connection stays on the internal network of this one machine. If you move the database to another
machine, use `sslmode=verify-full`.

Anyone who may use Docker on the host can read the passwords and the master key with `docker inspect`. Treat that right as
administrator access.

### A second installation on the same machine

`compose.yaml` fixes the project name `quittance`, so a second clone, for example for staging, would replace the
containers of the first and work on its database. Before the first `docker compose` command in the second clone,
set three things in its `deploy/.env` that differ from the first, besides new passwords and a new master key:

```sh
COMPOSE_PROJECT_NAME=quittance-staging
QUITTANCE_IMAGE=quittance-staging:local
QUITTANCE_HTTP_PORT=8081
```

Then check that `docker compose config | grep '^name:'` prints the new name. (Without `grep`, the command shows the
passwords.) The network `quittance_web` and the volume
`quittance_database-data`, which this guide mentions, start with the new name too.

## Install without containers

1. Build the binary, on any machine. The web application must be built first, because the binary embeds it.

   ```sh
   git clone https://github.com/Mohith-c7/quittance.git
   cd quittance
   (cd web && pnpm install --frozen-lockfile && pnpm run build)
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
     -ldflags "-X 'main.version=$(git describe --tags --always --dirty)'" \
     -o quittance ./cmd/quittance
   ```

   Do not use `-tags dev`: such a binary contains the development database and a switch that turns off the
   check of the database role.

2. Install PostgreSQL 16 and create the roles and the database as described in `docs/deployment/database.md`.

3. Copy the binary to `/usr/local/bin/quittance` on the server and create a system user:

   ```sh
   sudo useradd --system --no-create-home --shell /usr/sbin/nologin quittance
   ```

4. Create two settings files owned by root with mode 600, so that the server never has the credentials of the
   owner role. Quote the URLs. `sslmode=disable` is acceptable only for a database on the same machine.

   `/etc/quittance/server.env`:

   ```sh
   QUITTANCE_ENV=production
   QUITTANCE_LISTEN_ADDR=127.0.0.1:8080
   QUITTANCE_DATABASE_URL="postgres://quittance_app:PASSWORD@localhost:5432/quittance?sslmode=disable"
   QUITTANCE_MASTER_KEY=KEY
   QUITTANCE_DNS_RESOLVERS=1.1.1.1,8.8.8.8
   ```

   Replace `KEY` with the output of `openssl rand -base64 32`, once and for good, and keep a copy apart from this machine
   and from the database backups. See "The master key" in `docs/operations/runbook.md`.

   `/etc/quittance/migrate.env`:

   ```sh
   QUITTANCE_MIGRATE_DATABASE_URL="postgres://quittance_owner:PASSWORD@localhost:5432/quittance?sslmode=disable"
   ```

5. Apply the migrations:

   ```sh
   sudo sh -c 'set -a; . /etc/quittance/migrate.env; set +a; exec /usr/local/bin/quittance migrate'
   ```

6. Run the server under a process manager. An example for systemd, `/etc/systemd/system/quittance.service`:

   ```ini
   [Unit]
   Description=Quittance
   Wants=network-online.target
   After=network-online.target postgresql.service

   [Service]
   User=quittance
   EnvironmentFile=/etc/quittance/server.env
   ExecStart=/usr/local/bin/quittance server
   Restart=always
   RestartSec=5
   # The server lets requests finish for up to 20 seconds.
   TimeoutStopSec=30
   NoNewPrivileges=true
   CapabilityBoundingSet=
   ProtectSystem=strict
   ProtectHome=true
   PrivateTmp=true
   PrivateDevices=true

   [Install]
   WantedBy=multi-user.target
   ```

   ```sh
   sudo systemctl daemon-reload
   sudo systemctl enable --now quittance
   curl http://127.0.0.1:8080/readyz
   ```

7. Put a reverse proxy in front, set `QUITTANCE_TRUSTED_PROXIES`, and set the installation up, as described below.

## First sign-in

A new installation has no users. Whoever knows the setup token creates the first organisation and its first admin, who is
also the operator of the installation: the person who may create further organisations.

1. Read the token. As long as there is no organisation, the server writes a new one to its log at every start, so take
   the last:

   ```sh
   docker compose logs --no-log-prefix server | grep setup_token | tail -n 1    # with containers, in deploy
   sudo journalctl --unit=quittance --output=cat | grep setup_token | tail -n 1  # without
   ```

   The value of `"setup_token"` is the token. The record has the level `WARN`, so it is missing with
   `QUITTANCE_LOG_LEVEL=error`.

2. Open the address of the installation, `https://quittance.example.com`. It asks for the token, a name and a
   short name for the organisation, and your name, email address and password (12 to 256 characters).

3. The setup signs you in. Under "People" add the others: each gets a temporary password, which is shown
   once, which you must pass on yourself, and which they replace when they first sign in.

The setup works once. Afterwards the server logs no token, and an old one has no effect.

**To choose the token yourself,** for example if the log goes to people who must not set the installation up, set
`QUITTANCE_SETUP_TOKEN` to at least 32 characters before the first start (`openssl rand -hex 32`): in `deploy/.env`, or in
`/etc/quittance/server.env`. The log then only says that this token is to be used. Remove the variable after the
setup and restart the server.

Do the setup soon after the first start, and before you open the installation to others. Attempts are limited to ten per
address and then one every six seconds, and wrong tokens are recorded.

## Lost password

Quittance sends no email, and an admin cannot reset the password of somebody else, because an account can belong to
several organisations. Whoever runs the host can:

```sh
docker compose exec server /quittance reset-password person@example.com    # with containers, in deploy
```

```sh
sudo sh -c 'set -a; . /etc/quittance/server.env; set +a; exec /usr/local/bin/quittance reset-password person@example.com'
```

The command prints a temporary password, which must be replaced at the next sign-in, and ends all sessions of the person.
`docs/deployment/database.md` has more, and how to lock somebody out of the installation.

## A second vantage point

A vantage point looks at your hosts from outside. The server runs one itself, named `core`. With the default policy every verdict is `inconclusive` until at least two
report, and three are needed so that one may fail. Put the others on machines in **other networks**: three on one machine agree about everything, the mistakes of that
network included.

What it needs: the binary or the image, outgoing connections as listed under "Requirements" and HTTPS to the server, and a clock that is right. Nothing connects to it. It
gets neither the database nor the master key. Whoever controls the machine can lie in its results but cannot decide a verdict alone.

1. In a session as an operator, make a token. It works once, within an hour:

   ```
   POST /api/v1/vantage-enrolment-tokens   {"name": "vp-frankfurt"}
   ```

2. With containers, on the other machine: get the source, write `deploy/.env.vantage`, and start.

   ```sh
   cd quittance/deploy
   umask 077
   cat > .env.vantage <<'EOF'
   QUITTANCE_VANTAGE_SERVER_URL=https://quittance.example.com
   QUITTANCE_VANTAGE_ENROLMENT_TOKEN=qtv_...
   QUITTANCE_DNS_RESOLVERS=1.1.1.1,8.8.8.8
   EOF
   docker compose --env-file .env.vantage --file compose.vantage.yaml up --detach --build
   docker compose --env-file .env.vantage --file compose.vantage.yaml logs
   ```

   Without containers: put the same variables and `QUITTANCE_VANTAGE_STATE_FILE=/var/lib/quittance/vantage.json` into `/etc/quittance/vantage.env`, and use the systemd unit above
   with `ExecStart=/usr/local/bin/quittance vantage`, `EnvironmentFile=/etc/quittance/vantage.env` and `StateDirectory=quittance`, which makes the directory. (This unit has not been tried.)

3. The log says `enrolled` and `vantage point started`. `GET /api/v1/vantages` shows the state, the clock and the address families, and `quorum.available` how many can take part.

4. Remove the token from the settings. It is used up.

**The state file** has the private key and the credential. Treat it as a password. Do not copy it to a second machine: both would be the same vantage point. If it is lost, revoke the vantage point and
enrol a new one; a backup is not needed.

**IPv6.** A host name with IPv6 addresses can be verified as closed only by vantage points that have IPv6. Containers often have none, although the machine has: `network_mode: host` gives the vantage point the network of
the machine. The list shows which families each one has.

**The control endpoint.** `QUITTANCE_VANTAGE_CONTROL_ADDR` names a `host:port` on the internet that always accepts connections, for example a web server of yours elsewhere. Only with it can a host that silently drops every
packet be verified as closed. Set it for each vantage point, the server included.

A server with a private certificate authority: on Linux the variable `SSL_CERT_FILE` names a file with its certificate. It is used instead of the system's file, for the checks of certificates too, so it must contain those certificates as well.

## Configuration

Environment variables are the only configuration. `.env.example` in the root of the repository documents every
variable that the program reads, with its default. The program does not read that file.

Each server opens at most 20 connections to the database. Another number can be set with `pool_max_conns` in `QUITTANCE_DATABASE_URL`, for example
`...?sslmode=verify-full&pool_max_conns=40`. PostgreSQL has to allow the connections of all servers together (`max_connections`, 100 by default).

`deploy/.env` is something else: it holds the settings of the compose file, documented in
`deploy/.env.example`. The compose file builds the connection URLs from it and passes the variables below to the
server. To pass another one, add it under `environment` of the `server` service. After a change run
`docker compose up --detach`, or restart the service without containers.

| Variable | Default | Meaning |
|---|---|---|
| `QUITTANCE_TRUSTED_PROXIES` | none | Addresses or CIDR ranges, separated by commas, whose `X-Forwarded-For` is believed. See "The address of the client" |
| `QUITTANCE_SESSION_IDLE_TIMEOUT` | `30m` | A session ends when it has not been used for this time. At least `1m`, at most the next one |
| `QUITTANCE_SESSION_ABSOLUTE_TIMEOUT` | `12h` | A session ends after this time even if it is in use. At most `720h` |
| `QUITTANCE_SETUP_TOKEN` | random, in the log | See "First sign-in" |
| `QUITTANCE_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `QUITTANCE_DNS_RESOLVERS` | `1.1.1.1,8.8.8.8` in the compose file, otherwise required | The resolvers of the vantage point inside the server. Their operators learn which names are checked |
| `QUITTANCE_VANTAGE_CONTROL_ADDR` | none | See "The control endpoint" under "A second vantage point" |

A new idle timeout applies at once, also to sessions that exist. A new absolute timeout applies to sessions that begin
afterwards.

The compose file passes the master key as `QUITTANCE_MASTER_KEY`. To give it as a file instead, mount the file into the
`server` service, set `QUITTANCE_MASTER_KEY_FILE` to its path there and remove `QUITTANCE_MASTER_KEY`: the server accepts exactly
one of the two. User 65532 must be able to read the file.

## Reverse proxy and TLS

The server speaks plain HTTP and both installations bind it to `127.0.0.1`. Do not publish that port to a
network. With containers the binding protects the port only on Docker Engine 28.0.0 or later. Let a reverse proxy on the same machine accept HTTPS and pass requests on.

**HTTPS is required, not optional.** The session cookie is named `__Host-quittance_session` and has the `Secure`
attribute. Browsers store and send such a cookie only over HTTPS, so over plain HTTP nobody can stay signed in. (Some
browsers make an exception for `localhost`.) Without TLS, passwords and session tokens would also be readable on the
network. `QUITTANCE_ENV=development` gives up this protection and is not for an installation that others can reach.

In production mode the server already sends `Strict-Transport-Security` for one year. After a browser has seen
it over HTTPS, it refuses plain HTTP for that host name, so use a name that you intend to keep on HTTPS.

What the proxy must do:

- Redirect HTTP to HTTPS.
- Pass the original `Host` header. The server compares it with `Origin` in browsers that do not send `Sec-Fetch-Site`,
  and if they differ refuses the setup, signing in and every change with `cross_origin_request`.
- Serve Quittance at the root of its own host name, not below a path.
- Keep the security headers that the server sets.
- Append the address of the client to `X-Forwarded-For`, or replace the header with it. See "The address of the client".
- Let `/vantage/v1/` through, if vantage points run elsewhere. If you restrict who can reach the rest, that path has to be open to them. It has its own credentials.
- Consider blocking `/readyz` from outside. It reveals which check failed, though not why.

The server accepts bodies up to 1 MiB and ends requests that take longer than 30 seconds to arrive or 60
seconds to answer. Making or downloading an evidence pack is the exception: the answer can take a little more than four
minutes to begin, because a request may have to wait for others, and a download up to ten minutes to arrive. The proxy must
wait as long.

Caddy obtains the certificate, redirects and sets the headers by itself:

```
quittance.example.com {
	respond /readyz 404
	reverse_proxy 127.0.0.1:8080
}
```

nginx:

```nginx
server {
    listen 80;
    server_name quittance.example.com;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    server_name quittance.example.com;
    ssl_certificate     /etc/ssl/quittance/fullchain.pem;
    ssl_certificate_key /etc/ssl/quittance/privkey.pem;

    location = /readyz { return 404; }

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 300s;
    }
}
```

A proxy that runs in a container cannot reach `127.0.0.1` of the host. Attach it to the Docker network
`quittance_web` and use `http://server:8080`.

### The address of the client

The server limits attempts to sign in per client address, and records that address in the audit log. Behind a proxy every
request comes from the proxy, so by default **everybody shares one limit**: twenty attempts and then one every six
seconds, successful ones included. Somebody who guesses passwords then keeps all others from signing in, and the audit log
always shows the same address.

`QUITTANCE_TRUSTED_PROXIES` names the proxies whose `X-Forwarded-For` the server believes. It must be the address from
which the proxy reaches the server:

| Installation | Value |
|---|---|
| Without containers, proxy on the same machine | `127.0.0.1` |
| With containers, proxy on the host | The gateway of the network: `docker network inspect quittance_web --format '{{(index .IPAM.Config 0).Gateway}}'` |
| With containers, proxy attached to `quittance_web` | The subnet of the network: `docker network inspect quittance_web --format '{{(index .IPAM.Config 0).Subnet}}'` |

With several proxies in a row name all of them: the server goes back through the header until it meets an address that is
not in the list. Name nothing else, because whoever can connect from a listed address can claim any client address. The
server refuses ranges that contain every address.

Check it: open the installation through the proxy and look at the last `http request` in the log. `remote_addr` is
the address that belongs into the variable (without the port), and `client_ip` must be the address of your browser.
Docker chooses the addresses of the network when it creates it, so check again after `docker compose down`.

## Upgrade

Migrations only go forward: there is no command that undoes one. The way back is the backup, so make one
first. The server is unavailable from the moment it is stopped until the migrations have finished.

With containers, in `deploy`:

1. Back up (below) and copy the file to another machine.
2. Get the new source and read `CHANGELOG.md`. Compare `.env.example` with your `.env`.
3. In `.env` set `QUITTANCE_IMAGE` to a new tag, for example `quittance:2027-01-15`, and `QUITTANCE_VERSION` to the
   output of `git describe --tags --always --dirty`. The image of the old version then stays available.
4. Build before stopping anything, then replace the server. `up` runs the migrations first:

   ```sh
   docker compose build
   docker compose stop server
   docker compose up --detach
   ```

5. Check `/readyz` and the version at `/api/v1/meta`.
6. Then upgrade the vantage points. The server comes first: it refuses results that have more in them than it knows, and an older vantage point gives back jobs for a recipe that it does not have.

Without containers: back up, build the new binary, keep the old one under another name, stop the server, replace
the binary, run `quittance migrate` with the new one, start the server, check `/readyz`.

**To go back:** if the new version applied no migration, start the old one again. If it did, the old version
reports `database has migration ..., which this version of quittance does not know` and never becomes ready:
restore the backup and then start the old version. Everything recorded since the backup is lost.

**PostgreSQL:** for a new 16.x version change the tag and the digest in `compose.yaml` and run
`docker compose up --detach`. PostgreSQL 17 or later is not supported, and it cannot read the data directory of 16.

## Backup and restore

Back up with the PostgreSQL superuser. A dump made as `quittance_owner` fails, because row-level security applies to
the owner too:
`query would be affected by row-level security policy`.

A dump of the database does not contain the roles, their passwords or the master key. Also keep a copy of `deploy/.env`, or of
the files in `/etc/quittance`, in a place for secrets and apart from the dumps. **The passwords can be replaced, the master
key cannot:** the server does not start with a restored database and another key.

### Back up

With containers, in `deploy`, while the server is running:

```sh
umask 077
mkdir -p ~/quittance-backups
docker compose exec -T database pg_dump --username=postgres --format=custom quittance \
  > ~/quittance-backups/"quittance-$(date -u +%Y%m%dT%H%M%SZ).dump"
```

Without containers:

```sh
umask 077
mkdir -p ~/quittance-backups
sudo -u postgres pg_dump --format=custom quittance \
  > ~/quittance-backups/"quittance-$(date -u +%Y%m%dT%H%M%SZ).dump"
```

Check the exit status: a failed dump leaves an incomplete file. Copy the dump to another machine, and practise
the restore. Nothing schedules backups for you. A dump contains all data of every organisation, with the hashes of
passwords, API keys and sessions, so protect it like the database. Never write one into the clone of the repository,
where it could end up in a commit.

### Restore

This keeps the current database under another name until you have checked the result. With containers:

```sh
docker compose stop server
docker compose exec -T database psql --username=postgres \
  --command='alter database quittance rename to quittance_before_restore'
docker compose run --rm bootstrap
docker compose exec -T database pg_restore --username=postgres \
  --exit-on-error --single-transaction --dbname=quittance \
  < ~/quittance-backups/quittance-20261224T120000Z.dump
docker compose up --detach
```

The master key must be the one that the backed-up installation used. A ledger that has grown since the backup is cut off
by the restore. Whoever holds a later checkpoint can tell, so say openly what was lost.

`bootstrap` creates an empty database with the right owner and privileges. `up` applies migrations that are
newer than the backup. Passwords, API keys and sessions are those of the time of the backup again, so repeat what has been
done since to keep somebody out. On a new machine skip the `rename`, and start with `docker compose up --detach database`.

Without containers, stop the server, rename the database, repeat only the last three statements of the SQL in
`docs/deployment/database.md` (`create database`, `revoke`, `grant`), run `pg_restore` as `postgres` with the same options,
run `quittance migrate`, and start the server.

After checking `/readyz` and the data, delete the old copy:

```sh
docker compose exec -T database psql --username=postgres --command='drop database quittance_before_restore'
```

## Remove

`docker compose down` removes the containers and keeps the data. `docker compose down --volumes` also **deletes the
database for good**. Both act on the project whose name `docker compose config | grep '^name:'`
prints, in whichever clone you run them: in a second clone without its own `COMPOSE_PROJECT_NAME` that is the first
installation.
