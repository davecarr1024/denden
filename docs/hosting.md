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
2. Under the disk's data protection, choose a daily snapshot schedule. This is the
   copy of Den that survives the loss of the machine.
3. Set a [budget alert](https://console.cloud.google.com/billing/budgets) for the
   project.

## Set It Up

1. Install Tailscale on the devices that you watch Den from, and sign in.
2. Open a terminal on the server (**SSH** in the console) and run:

   ```sh
   git clone https://github.com/davecarr1024/denden
   denden/scripts/host.sh setup
   ```

   It prints a link to add the server to your Tailscale network, and may print
   another to turn on HTTPS certificates. Open each and approve. A certificate makes
   the server's name, such as `den.example.ts.net`, part of a public log. At the end it
   prints Den's address.
3. From one of your devices, run `ssh USER@den`, with your user name on the server.
   If that works, run `denden/scripts/host.sh lock`, which closes every other way in,
   the console's **SSH** button too.

## Keep It

```sh
ssh USER@den denden/scripts/host.sh upgrade   # bring Den to the newest main
```

A timer backs Den up daily and keeps the newest 14 backups on the server. The
provider's disk snapshots carry them off the machine. To keep a copy elsewhere too,
copy the newest directory from `~/.local/share/denden/home/backups`.

To move Den, set up the new server, copy a backup there, and run
`denden/scripts/den.sh restore BACKUP`.
