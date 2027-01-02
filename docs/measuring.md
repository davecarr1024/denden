# Measuring Den

How Den is measured, and what is still to come. The owner wants this built properly and wider
than today's need, because history that was not collected can't be made up later, and because
choices about size and speed are to [start from what was measured](ideas.md).

## What Runs

- **The server tells its measurements** at `/metrics`, in the open form that Prometheus reads and
  every cluster understands (`internal/measure`). Counters live in memory, and the rest is
  read from the database for each reading. Nothing is written.
- **Prometheus collects them** every 30 seconds, with those of the machine, and keeps them for 400
  days or 2 GB, whichever comes first. [`scripts/measure.sh`](../scripts/measure.sh) starts it
  apart from Den. So a release does not stop it, and the time in which Den was away shows as a gap.
- **Only the owner's devices reach Prometheus,** at Den's address with port 9090, and it changes
  nothing for whoever does. `/metrics` itself is for whoever may read Den's pages.
- **What collects can't act as a person.** Den's entrance for people is a port of the machine that believes
  the name a request comes with. So neither program has the machine's network. Prometheus shares one
  with the server that leads to the port for workers, where it has no worker's secret, and has no way
  to the internet. The program that reads the machine gets none of its files.

| Question | Measurement |
| --- | --- |
| How much work waits, for what | `den_tasks`, by contract and by what the task does: `waiting` for a worker, `postponed`, `running`, `blocked` by other tasks, `handed_off` to a child, `asking` a person |
| Was a worker there, and free | `den_worker_claims_total`, by the kind of worker whose secret was shown. One that asked and got nothing was free. One that did not ask was busy or away |
| When did a worker last offer each kind of work | `den_offer_seen_timestamp_seconds`, by contract and plan |
| How full is each plan | `den_plan_used_ratio`, with `den_plan_stop_ratio`, `den_plan_resets_timestamp_seconds` and `den_plan_read_timestamp_seconds` |
| What holds Denden back from choosing work | `den_planning_held`, 1 for the limit that holds: `plan`, `under_way`, `waiting`, `hour` or `nothing_left`, and all 0 if none does. It is Den's estimate from its records at each reading, not what the publisher decided: it cannot see what a person landed since the last choice or whether `main` has moved, and it counts the work of every repository. `sum_over_time` counts the readings at which a limit seemed to hold, not the choices that it held back |
| How quick are pages and calls, and how many fail | `den_http_request_duration_seconds` by route, `den_call_duration_seconds` by call, both with their code |
| Is the database the limit | `den_database_size_bytes`, `den_database_connections_in_use`, `den_database_connection_wait_seconds_total` |
| Is the machine the limit | `node_memory_MemAvailable_bytes`, `node_pressure_*`, `node_filesystem_avail_bytes`, `node_cpu_seconds_total` |
| What does each part of Den cost | `container_memory_usage_bytes`, `container_memory_max_usage_bytes` (its peak), `container_cpu_usage_seconds_total`, `container_oom_events_total`, by container, noted every 5 minutes |
| Which version was it | `den_build_info` |
| How long did a release take, and trying its backup | `den_release_part_seconds`, by part, with `den_release_timestamp_seconds`. `restore` is a real restore of the newest backup |
| How much would be lost with the database | `time() - den_backup_timestamp_seconds` |
| Could all of that be read | `den_read_success`, `up` |

**Logs** name the request, the task and the attempt that a line is about. On Den's machine they go to
its journal, if that is kept on the disk, so they stay when a release replaces the containers. The
journal limits its own size, to a tenth of the disk, and how many lines all containers together may
write in a short time.
They hold no request's text, but can hold what went wrong in words, so only the machine has them:

```sh
journalctl -u docker.service -o cat --since yesterday --grep ask-8234637592
```

<a name="questions-to-ask-it"></a>
## Questions To Ask It

Paste one into Prometheus and choose **Graph**:

| Question | Expression |
| --- | --- |
| How full were the plans | `den_plan_used_ratio` |
| How many tasks waited for a worker | `sum by (contract) (den_tasks{doing="waiting"})` |
| How often did each kind of worker ask and get nothing, per minute. A busy one asks less | `sum by (kind) (rate(den_worker_claims_total{got="false"}[5m])) * 60` |
| How slow were the slowest 5 of 100 pages | `histogram_quantile(0.95, sum by (le, route) (rate(den_http_request_duration_seconds_bucket[1h])))` |
| How many calls failed, per hour | `sum by (call, code) (increase(den_call_duration_seconds_count{code!="ok"}[1h]))` |
| How much memory was left | `node_memory_MemAvailable_bytes` |
| What each part of Den took of it | `sum by (container) (container_memory_usage_bytes)` |
| When was Den away | `up{job="den"} == 0` |

<a name="rules-for-a-new-one"></a>
## Rules For A New One

- It names what it counts, in seconds, bytes or a ratio, as Prometheus advises.
- **No label holds a name, an address, the ID of a task, or anything that somebody wrote.** Whoever
  reads Den's pages may read it, and each value of a label is a series that is kept for a year.
- **A label has few values, and the server knows them all.** What a worker reports under a name of its own
  is left out, or counted as `other`.
- What the [history of tasks](design.md#tasks-states) already says is not measured again. How long a
  task waited, ran and what it used can be worked out from there for all the past.

## Why So

- **Prometheus and not a table in Den's database.** Den would have to be up to record that it is
  not, an upgrade holds the database still, and a cluster brings the same tools. Tried with
  5000 series, it took 60 MB of memory. Den has under 1000.
- **No Grafana on the server.** It took 250 MB, and a second writer waits for room there. It can run on
  any device that reaches Prometheus.
- **No program more for the containers.** `scripts/measure.sh` reads their control groups when the
  timer of the deployments runs it. The usual program for that, cAdvisor, needs the right to control
  Docker to know their names. In a cluster it is there already, with the same names of measurements.
- **No store for traces yet.** The record of tasks already is the trace, see below.

## Still To Come

In this order, each useful alone:

1. **One story for each request,** from where it came to what landed: its tasks are the spans,
   with waits, attempts and the calls to a model inside. It is derived from the record and
   not recorded twice. The world view shows it, and a program can export it in the open form
   for traces (OTLP) once something reads that.
2. **Targets for what the owner notices,** and alerts on those alone: that a page opens quickly, that what
   was asked is taken, that work which could start does start, and that what was asked gets
   done. The numbers are set from some weeks of measurements. An alert is
   a case of [Trouble](design.md#noticing-trouble), so there is one way to be told.
3. **What shows each week how dependable Den is:** what went wrong and who noticed first, what a person
   had to do and where, how Den did through releases and full plans, and each drill of a restore.

A watcher on this machine cannot say that the machine is down. That stays with the
[one outside](hosting.md#hear-when-den-is-silent).
