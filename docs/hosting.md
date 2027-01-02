# Den On A Server

`scripts/host.sh` makes an Ubuntu server into Den's host. Den and its pages are
reached only through [Tailscale](https://tailscale.com), a private network between
your own devices, because Den has no sign-in yet.

Den runs there as it does anywhere: [`scripts/den.sh`](../README.md#den) with Docker
Compose. Nothing is tied to one provider, and a [backup](design.md#den-and-backup)
moves Den to another machine.

## The Server

Ubuntu 24.04 with 4 GB of memory, 2 virtual CPUs, and a 30 GB disk. On Google Cloud
that is an `e2-medium` in a region near you:

1. In the [console](https://console.cloud.google.com/compute/instances), create the
   instance with the Ubuntu 24.04 LTS image and a 30 GB balanced disk. Leave HTTP and
   HTTPS traffic off.
2. Under the disk's data protection, choose a daily snapshot schedule. These are the
   copies of Den that survive the loss of the machine. To lose at most about an hour, add
   an hourly schedule, which the console cannot do beside the daily one. In Cloud Shell,
   with the disk's name, zone and region:

   ```sh
   gcloud compute resource-policies create snapshot-schedule den-hourly \
     --region=REGION --hourly-schedule=1 --start-time=00:00 --max-retention-days=2
   gcloud compute disks add-resource-policies DISK --zone=ZONE --resource-policies=den-hourly
   ```
3. Set a [budget alert](https://console.cloud.google.com/billing/budgets) for the
   project.

## Set It Up

1. Install Tailscale on the devices that you watch Den from, and sign in.
2. Optionally, make a [fine-grained GitHub token](https://github.com/settings/personal-access-tokens/new)
   for this repository alone, with only **Deployments: Read and write**. With it the
   server says on GitHub what it runs, how long each part of an upgrade took, how long the pages
   were away where the data stayed (`away`, a part of `switch`), how big
   the data and its largest tables are, how much the records of tasks hold, how much of
   the disk is free, what the machine waited for, and why a deployment failed.
3. Open a terminal on the server (**SSH** in the console) and run:

   ```sh
   git clone https://github.com/davecarr1024/denden
   denden/scripts/host.sh setup
   ```

   It prints a link to add the server to your Tailscale network, and may print
   another to turn on HTTPS certificates. Open each and approve. A certificate makes
   the server's name, such as `den.example.ts.net`, part of a public log. Paste the
   token when it asks. At the end it prints Den's address.
4. From one of your devices, run `ssh USER@den`, with your user name on the server.
   [Tailscale SSH](https://tailscale.com/docs/features/tailscale-ssh) signs you in.
5. Once that works, close every other way in at the provider's firewall. On Google
   Cloud, in Cloud Shell:

   ```sh
   gcloud compute firewall-rules delete default-allow-ssh default-allow-rdp
   ```

   These rules belong to the whole project, so give Den a project of its own.

Den has no sign-in. Whoever your tailnet lets reach the server can read its pages, which hold
what you wrote, so keep only your own devices on it. Only you can act there. To let somebody
else act too, name everyone who may, as Tailscale names them:

```sh
denden/scripts/den.sh people ann@example.com,bob@github
```

Without names it prints who may.

**The rules of the network** are in [tailnet-policy.hujson](../scripts/tailnet-policy.hujson):
your devices reach everything, and nothing else is allowed. No program applies them, so
neither Den's server nor GitHub holds a key to your network. To use them:

1. In Tailscale's admin console, check under **Users** that you are the Owner. Copy what is
   under **Access controls** into a file of your own, because that is the way back.
2. Paste the rules over it and save. If Tailscale refuses them, nothing has changed. Saving
   can end an open SSH session, so do it while none matters.
3. Open Den on your phone, and run `ssh USER@den` in a new window. If one of them fails, paste
   your copy back. The console does not run in your network, so it stays within reach.

Somebody else who is to see Den needs a rule here that lets their devices reach it. They then
[read what happens](design.md#who-may-do-what), and not what you wrote. Only to act do they
also need their name in `scripts/den.sh people`.

Then **tag Den's machine**. Without the tag it counts as one of your own devices, and the rules
let it reach the others. With it, nothing can go from there to them.

1. On the server, run `denden/scripts/den.sh people`. It must print your login, because a
   machine with a tag no longer says whose it is.
2. Open a way into the server that does not go through Tailscale, and keep it open. On Google
   Cloud that is [forwarding through its login](https://docs.cloud.google.com/iap/docs/using-tcp-forwarding).
3. In Tailscale's admin console, under **Machines**, choose **Edit tags** for Den and add
   `tag:den`. Turn off the expiry of its key there too, or Den leaves the network when it ends.
4. Open Den on your phone and on another device, open **Stop**, which must still offer to stop,
   and run `ssh USER@den` in a new window. Then close the other way in.

The console cannot take the last tag off. For that, sign in again through the other way in, with
`sudo tailscale up --force-reauth --hostname=den --ssh`. That is Tailscale's documented way, and
nobody has had to try it on Den.

## Let Den Write Changes

Den can write changes to code with your Claude plan, which bills nothing extra. In a
terminal on the server:

```sh
denden/scripts/den.sh login claude
```

It prints a link. Open it on any device, sign in to Claude, and paste the code that you
get. Claude Code then prints a token, which you paste once more. Copy it without a line
break. It stays on the server, readable by your user alone, and only the worker that
writes gets it. That worker comes back after every deployment. To stop it, run
`denden/scripts/den.sh logout claude`. Two changes are written at once, each in at most
768 MiB; [`den.sh writers`](design.md#den-and-backup) says otherwise.

Without a monthly budget, Den can use the plan and spend no money.

## Let Den Review With Codex

Den can also review changes with your ChatGPT plan. First turn on device code login
for Codex in ChatGPT's security settings. Then:

```sh
denden/scripts/den.sh login codex
```

It shows a link and a one-time code. Open the link on any device, sign in to ChatGPT,
and type the code. Nothing is pasted anywhere else. The login stays on the server, in a
volume that only the worker that reviews gets. To stop it, run
`denden/scripts/den.sh logout codex`.

## Hear When Den Is Silent

Den cannot say that it is down, so something outside it must. After each look for
[trouble](design.md#noticing-trouble), once a minute, Den can fetch a secret address.
[Healthchecks.io](https://healthchecks.io) gives such addresses on its free plan, and
tells you when one is no longer fetched. The request carries nothing about Den's work.

1. Sign up, and open the check that is there, or add one.
2. Set its period to 5 minutes and its grace to 10 minutes, so that it speaks after about
   15 minutes of silence. A release stops Den for less than that.
3. In a terminal on the server, run this, and paste the check's ping address. It is not
   shown, and it stays on the server:

```sh
denden/scripts/den.sh heartbeat
```

The check turns green within a minute. It sends email unless you add another way. To stop
the signal, run the command again and paste nothing. A backup does not hold the address, so
after a move to another machine, set it anew there and stop it on the old one.

While Den still runs, it [tells you before the disk of its machine is full](design.md#noticing-trouble),
on a phone with [alerts](design.md#alerts) on.

## Deployments

Every five minutes the server looks at `main`. It deploys the newest commit there if
GitHub's `presubmit` check of it has passed and Den does not run it yet, with
[`den.sh up`](design.md#den-and-backup), which tries it on a copy of the data first if it changes
the database.
If the new version does not start after the switch and nothing was added since, the
server restores what it had, and does not try that commit again. Another failure is
tried again after an hour. Deployments start at least 30 minutes apart, because each
keeps Den from taking anything for some minutes, and after one only the images of the new and the previous
version stay.

A version that could not finish what Den has unfinished waits for that work. Nothing is
touched, the deployment shows as queued, and every pass looks again.

This also undoes a restore of an older version by hand. To stay on that version, stop
the timer first with `sudo systemctl stop denden-deploy.timer`, and `start` it again
when Den may follow `main`. A restart of the server starts it too.

If Den was [stopped](design.md#stopping-den) and the passkey is lost or its page does not
work, `scripts/den.sh start-again` on the server lets work start again.

With the token, each deployment appears under **Deployments** on GitHub, for the
environment `den`, with the reason if it failed. The full log is
`journalctl -u denden-deploy` on the server.

The server runs whatever reaches `main`, so only what may run there may reach it.

## Measurements

Each run of the deployment timer also makes sure that Den's [measurements](measuring.md) are collected.
Den does not depend on it. `denden/scripts/measure.sh down` stops the collecting until that timer's next
run and keeps the history, and `up` says why it does not start.

Your devices open Prometheus at Den's address with `:9090` after it. A server that was set up before
that was so needs this once:

```sh
sudo tailscale serve --bg --https=9090 http://127.0.0.1:9090
```

[Measuring Den](measuring.md#questions-to-ask-it) has questions to paste there.

The history is in the Docker volume `den-measure_history`. No backup holds it.

## Keep It

A timer backs Den up daily and then proves with `den.sh check` that this backup can be restored,
which takes a copy of the data for some minutes. If it cannot, Den tells its owner. An upgrade backs
Den up first. The server keeps the
newest 10 backups and the last one of each of the newest 14 days that have one. The
provider's disk snapshots carry them off the machine. To keep a copy elsewhere too,
copy the newest directory from `~/.local/share/denden/home/backups`. It holds Den's
database. It does not hold what stays on the server: the logins, the workers' secret, the
address of the watcher, who may act, the budget, and the key below. `den.sh` makes another secret by
itself; set the others anew on another machine. The smaller [copy of Knowledge](design.md#den-and-backup) does not replace it.

An upgrade that changes no stored data leaves Den working while it is backed up. During any other,
Den's pages can be read and what you send comes back to
you. If they still say so after 20 minutes, run `denden/scripts/den.sh thaw`.

The backup of an upgrade that changes no stored data is from before the switch. Going back to
it loses what Den accepted since, also while the upgrade waited for private workers.

Before an upgrade, `den.sh` looks at the room on the disk. If there is too little, it gives
up most of what earlier builds kept, and if that is not enough, Den stays as it is and the
deployment on GitHub says why.

If the server is lost, see [recovery](recovery.md).

To move Den, set up the new server, copy a backup there, and run
`denden/scripts/den.sh restore BACKUP`.

## Keep Knowledge Off The Machine

Den can send what it knows to a private repository on GitHub each night, and tell you if that
stops. Set it up once:

1. [Make a repository](https://github.com/new) for nothing else. Choose **Private**, and add no
   README, license or other file.
2. On the server, with your own name and the repository's:

   ```sh
   denden/scripts/den.sh knowledge-backup OWNER/NAME
   ```

   It prints a link and a line that starts with `ssh-ed25519`.
3. Open the link, paste the line, tick **Allow write access**, and add the key.
4. Press Enter in the terminal. The first copy goes at once, and it says how many versions it sent.

To stop, delete the key on GitHub and, on the server, `~/.local/share/denden/home/knowledge`. Den then
says on its Trouble page once that no copy arrives; answer that it is not a problem.

The key opens only that repository. Its private half never leaves the server. Whoever has it could
also change what the repository holds, so delete the key there if the server is ever given up.

About once a month Den also gets the copy back and restores it into an empty database, which it then
throws away. That changes nothing in Den itself.

If it goes wrong, Den's [Trouble page](design.md#noticing-trouble) says so. To see why, run the
command again without a name. If Knowledge has lost something that the last copy holds, such as after
a restore of an older backup, nothing is sent until you run it with `start-over`.

If the server is lost, and no whole backup is left, start a new Den and run
`denden/scripts/den.sh knowledge-restore OWNER/NAME` before anything else. It makes a new key in the
same way. Then delete the old one on GitHub. This brings back Knowledge, and no tasks or answers.
