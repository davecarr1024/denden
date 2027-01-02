# Denden

**An operating system for getting things done with intelligence.**

Denden runs AI-assisted work as durable, typed tasks. A program, a model, a
person, or a group of other tasks can each fulfil the same task, and whoever
asked for the work cannot tell which one did.

It is a personal, self-hosted distributed system written in Go. It runs locally
in Docker, and is built so that it can move to Kubernetes later.

The first real use is finding status drift. A check compares a written record
of projects with their public repositories at pinned commits. I decide which
differences matter. [Den](#den) shows that work as it happens.

**Version 2 is under way.** Denden can already [write, check and
repair changes](docs/developing.md) and [land ordinary ones](docs/design.md#landing-ordinary-changes).
The next test is a [repeatable development loop](docs/roadmap.md#a-repeatable-development-loop)
under human direction. [Bootstrap](docs/roadmap.md#days-without-a-session) also
requires sustained work and recovery without a development session.

The [proposed architecture](docs/v2.md#from-knowledge-to-work) lets each
part find cheaper or faster ways to do its job. Policy goes down. Offers
and measured outcomes come back up. Start by asking why a writer got
stuck and what the whole repair cost. The [world view](docs/v2.md#the-world-view)
should let me trace that choice from a request to the resources it used.

## Run It

You need Go, Docker with Compose, and Make.

```sh
make up      # build and start everything, and print the server's address
make down    # stop it, keeping its data
make all     # run every check, as GitHub does
```

Open the address in a browser to watch: what waits for you, what runs, what is
held up and why, and what has ended. Tables list the tasks, attempts, workers,
knowledge, and stored views, and the world draws the requests and their tasks as a live
map. Each task has a page with its steps, attempts, and history.

## Den

**Den** is the copy of Denden I use every day. Open <http://localhost:7373> on
this machine. Docker starts Den whenever it starts. The terminal can stay
closed. `make up` starts a separate development copy.

On Linux with systemd, enable Docker once with `sudo systemctl enable --now docker`.
Run `scripts/den.sh up` once to install Den and again when you want an upgrade.

On ChromeOS, Linux can be asleep until you open a Linux app. Install this
shortcut once, then choose **Den** in the launcher. Opening it starts Linux if
needed, waits up to a minute for the database and server, and opens the page
in Chrome. It uses `curl` and `xdg-open` and also works on a Linux desktop.

```sh
install -Dm644 scripts/den.desktop "${XDG_DATA_HOME:-$HOME/.local/share}/applications/denden-den.desktop"
```

Run Den itself from a checkout with `scripts/den.sh`. `up` runs the checkout's
copy of the script, so bring the checkout up to date first:

```sh
scripts/den.sh up               # start it, or upgrade it to the newest main
scripts/den.sh backup           # store everything in it, and print where
scripts/den.sh check            # prove that the newest backup can be restored
scripts/den.sh restore BACKUP   # make Den what it was, or a new Den
scripts/den.sh login claude     # let Den write changes with your Claude plan
scripts/den.sh writers 2        # how many changes Claude writes at once
scripts/den.sh logout claude    # stop that, and forget the login
scripts/den.sh login codex      # let Den review changes with your ChatGPT plan
scripts/den.sh budget DOLLARS   # what Den may spend in a month, plans aside
scripts/den.sh people NAMES     # who may act on its pages, if it is on a network
scripts/den.sh stop             # let no work start, without the pages
```

`up` also installs `denden` in `~/.local/bin`. It talks to Den unless
`DENDEN_SERVER_URL` names another server, and says which one it used.
Backups stay in `~/.local/share/denden/home`, so they do not survive the loss of
the machine by themselves. [Den on a server](docs/hosting.md) adds daily backups and
disk snapshots.

An upgrade or a restore stops Den, backs it up, and makes a copy ready in a new
Docker volume. If that fails, Den starts again with the old one, which was never
touched. Otherwise it changes to the new volume, and only a restore goes back. If the
machine stops meanwhile, run the same command again. But if a restore had already
changed Den, a second one would replace what Den has accepted since. If it shows
what you restored, finish with `up` and the commit in
`~/.local/share/denden/home/current`.

## Find Outdated Claims

These commands ask the development copy. For Den, write `denden` in place of
`scripts/denden`.

```sh
scripts/denden drift davecarr1024/davecarr1024 davecarr1024/go_forth
scripts/denden questions               # what waits for a person, once it is ready
scripts/denden answer ID '{"accepted":[1]}'    # the numbers of the findings that are right, or []
scripts/denden task ID                 # its steps, cost, history, and report
```

The first repository holds the record; the others are the projects to compare it
with. All must be public. The question can wait for days, and nothing but the
server and its database needs to run meanwhile. Run `scripts/denden` alone to see
every command, such as `scripts/denden plans`, which says how much of each
subscription plan is used.

### With Claude

By default, a worker compares using simple rules, which cost nothing. To ask Claude
Code instead, using your own subscription, make a token and start its worker:

```sh
export CLAUDE_CODE_OAUTH_TOKEN=...     # from: claude setup-token
DENDEN_CLAUDE_QUOTA=claude-plan DENDEN_COMPARE=none \
  docker compose --profile claude up --build --detach --wait
scripts/denden drift -cap 1 davecarr1024/davecarr1024 davecarr1024/go_forth
```

`-cap` is in dollars, by Claude Code's own estimate. No answer is started that
would take the request past it, so without it the comparison waits. One answer
can still cost more than was set aside for it: the
[design](docs/design.md#first-model-provider) says how firm the cap is.

`DENDEN_CLAUDE_QUOTA` says that the answers draw on a plan with a fixed price.
Leave it out if the token is billed for each use. Nothing billed starts without
`DENDEN_MONTHLY_BUDGET`, set where the server starts: the most in dollars that
all requests together may spend in a calendar month.

Denden does not compare the same claims and facts twice, whoever compared them
first. To ask Claude about something that the rules have already compared, retire
the stored value:

```sh
scripts/denden views denden.drift.v1.DriftService.Compare
scripts/denden retire VIEW 'ask Claude instead'
```

## Review A Change

A worker can review the commits from a base to a head of a public repository,
asking Codex with your ChatGPT plan. First turn on device code login for Codex in
ChatGPT's security settings, then:

```sh
scripts/den.sh login codex                           # sign in, and start the reviewer
denden review -cap 2 OWNER/NAME BASE HEAD            # full commit IDs
denden task ID                                       # the findings
```

The [design](docs/design.md#reviews) says what a reviewer sees. The cap limits how
many answers are asked for, at a fixed charge each, and is not money.

## Ask From GitHub

Where a publisher runs, the owner of the repository can ask for changes, reviews,
and proposals in a comment on a pull request, such as `/denden review -cap 2`, and Denden answers
there. The [design](docs/design.md#asking-on-github) lists the commands.

## Develop

`scripts/install-tools.sh` installs the pinned lint and generator tools.

## Documents

| Document | Purpose |
| --- | --- |
| [Design](docs/design.md) | What runs today: names, rules, and why. |
| [Hosting](docs/hosting.md) | How to run Den on a server that only you reach. |
| [Roadmap](docs/roadmap.md) | The one plan: what comes next, in which order, and its proof. |
| [Decisions](docs/decisions.md) | What I decided that holds for all work. |
| [Bootstrap review](docs/alignment.md) | Evidence, dependencies and incremental planning. |
| [Where things stand](docs/standing.md) | Start here to go on: the state of each piece of work, and what waits for me. |
| [Measuring Den](docs/measuring.md) | What is measured and kept, why so, and what is to come. |
| [Design reviews](docs/design-reviews.md) | What the daily look at the whole found, and what Denden needs to do it itself. |
| [Proposed design](docs/v2.md) | Who makes each decision, how to compare execution plans and what a change must prove. |
| [Philosophy](docs/philosophy.md) | Why Denden exists, and what it must not become. |
| [The world view](docs/world.md) | Its direction: how it is used, its principles, and its order of work. |
| [Ideas](docs/ideas.md) | Everything further away, and what was decided about it. |
| [V1 retrospective](docs/retrospective-v1.md) | What building v1 showed. |
| [Live world retrospective](docs/retrospective-live-world.md) | What building the map and moving to the cloud showed. |
| [First change retrospective](docs/retrospective-first-change.txt) | What Denden's first change to itself showed. |
| [First landings retrospective](docs/retrospective-first-landings.md) | What the first five changes that it landed by itself showed. |
| [Agent guide](AGENTS.md) | How to work here: invariants, checks, reviews, delivery. |
