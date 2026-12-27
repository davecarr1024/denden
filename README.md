# Denden

Denden runs AI-assisted work as durable, typed tasks. A program, a model, a
person, or a group of other tasks can each fulfil the same task, and whoever
asked for the work cannot tell which one did.

It is a personal, self-hosted distributed system written in Go. It runs locally
in Docker, and is built so that it can move to Kubernetes later.

**Status:** just started. The design is written and the first layer, Platform,
is next. Nothing runs yet.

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
