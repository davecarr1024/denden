# When The Server Is Lost

For a machine that died or was deleted, a damaged disk, or data that must not be kept as it
is. It needs this repository, the account at the cloud provider, and the Tailscale account.

## What Is Left

| Left | Holds | Lost since then |
| --- | --- | --- |
| The provider's [disk snapshots](hosting.md#the-server): hourly, kept 2 days, and daily | everything: data, backups, logins, settings | about an hour, or up to a day if only a daily one is left |
| A backup that somebody [copied off the machine](hosting.md#keep-it) | tasks, answers and Knowledge | since that copy |
| The nightly [copy of Knowledge](hosting.md#keep-knowledge-off-the-machine), if set up | Knowledge only | up to a day of Knowledge, and every task and answer |

The backups on the machine are lost with its disk. Check now that the snapshots exist, in the
provider's Cloud Shell:

```sh
gcloud compute snapshots list --sort-by=~creationTimestamp --limit=5
```

## From A Disk Snapshot

Use this whenever there is one. On Google Cloud, in Cloud Shell:

1. **If the old machine still exists, stop it**, and keep it until the new one works. Both
   would have the same place in your network and do the same work.

   ```sh
   gcloud compute instances list
   gcloud compute instances stop OLD --zone=ZONE
   ```

2. Pick the newest snapshot from before the trouble, with the command above, and make a disk
   and a machine from it:

   ```sh
   gcloud compute disks create den-restored --zone=ZONE --source-snapshot=SNAPSHOT --type=pd-balanced
   gcloud compute instances create den-restored --zone=ZONE --machine-type=e2-medium \
     --disk=name=den-restored,boot=yes,auto-delete=yes
   ```

3. Wait a few minutes, then open Den and its **Stop** page on your phone. The machine joins
   your network as the old one did, and Den starts by itself. If it does not, sign in with
   `ssh USER@den` and run `denden/scripts/den.sh up`.
4. Attach both snapshot schedules to the new disk, as in [the server](hosting.md#the-server).

Den is now as it was when the snapshot was taken:

- Work that was running then runs again. Look at what it opened on GitHub before asking anew.
- What you sent or answered since is gone. Send it again.
- If a sign-in no longer works, [sign in again](hosting.md#let-den-write-changes).

## From A Backup, On A New Machine

1. Make a server and [set it up](hosting.md#set-it-up). Remove the old one from Tailscale's
   **Machines** first, so that the new one gets its name.
2. Copy the backup's directory to the server, and run:

   ```sh
   denden/scripts/den.sh restore BACKUP
   ```

3. Set anew what a backup does not hold: the [logins](hosting.md#let-den-write-changes), the
   [address of the watcher](hosting.md#hear-when-den-is-silent), who may act, and the budget.

## With Only The Copy Of Knowledge

Set up a new server, and before anything else run
`denden/scripts/den.sh knowledge-restore OWNER/NAME`, as [its section](hosting.md#keep-knowledge-off-the-machine)
says. No task or answer comes back.

## How Long, And What Has Been Tried

No restore of a real Den after a real loss has been made.

- Tried with `den.sh` in a container, with next to no data: kill every part of Den and start
  it again; then remove its containers, volumes, images and directory, and restore a copied
  backup. Both brought the data back.
- Not tried: a machine from a snapshot, the network and sign-ins on it, `host.sh setup`
  followed by a restore, and a restore of data as large as a real Den's.
- Guessed: 15 minutes from a snapshot, and 30 from a backup on a new machine. A release on
  the server takes about 50 seconds to restore its data and a minute to compare it, so the data
  is the small part.
