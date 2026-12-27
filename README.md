# Denden

Denden runs AI-assisted work as durable, typed tasks. A program, a model, a
person, or a group of other tasks can each fulfil the same task, and whoever
asked for the work cannot tell which one did.

It is a personal, self-hosted distributed system written in Go. It runs locally
in Docker, and is built so that it can move to Kubernetes later.

**Status:** the first three layers, Platform, Knowledge and Views, work. Programs
can store versioned knowledge through the API, and reuse values derived from it.
The scheduler and workers of the fourth, Tasks, work too, and survive killed
containers. Their first real use, finding outdated claims about projects, is
next. Nothing here is useful by itself yet.

## Run It

You need Go, Docker with Compose, and Make.

```sh
make up      # build and start everything, and print the server's address
make down    # stop it, keeping its data
make all     # run every check, as GitHub does
```

`scripts/install-tools.sh` installs the pinned lint and generator tools.

## Layers

Denden is built from the bottom up:

1. **Platform:** PostgreSQL, API, containers, health checks, and logs.
2. **Knowledge:** a versioned store of what the system knows.
3. **Views:** typed values derived from knowledge and stored for reuse.
4. **Tasks:** who does the work, when, and at what cost.

## Documents

- [Design](docs/design.md): the ideas, names, rules, and scope.
- [Roadmap](docs/roadmap.md): build order and progress.
- [Agent guide](AGENTS.md): how to work in this repository.
