# Proxmox and packages

`lighthouse agent` also updates what isn't a container image: packages inside LXC guests, on the
Proxmox node and on other Linux hosts. **It only reports until you add `--apply`**, and it never reboots
anything.

**Before it updates a guest, it takes a snapshot.** If the update fails or breaks something, the guest goes
back to that snapshot. The node itself is never rolled back.
[What counts as broken, and the limits](fleet-updates.md#rollback).

!!! warning "A snapshot is not a backup"
    Keep making backups. A rollback also undoes everything else the guest wrote during the update.

    QEMU virtual machines are not updated. Run Lighthouse inside the VM instead.

## Choose where to run it

| | On the node | In a container or another machine |
|---|---|---|
| Reaches the node with | nothing extra | SSH, as root |
| Needs a key that opens the node | no | yes |
| Installs something on the node | one program and a service | nothing |

**Running it on the node is the safer choice**, because there is no key to lose.

## On the node

Download the archive for your system from the
[releases page](https://github.com/grio-co/lighthouse/releases) and unpack it. Then, as root:

```bash
./deploy/lxc/install.sh ./lighthouse
```

See what it can reach, and what it would update. Replace `pve1` with the name of your node:

```bash
lighthouse providers
```

```bash
lighthouse agent --node pve1
```

When the report looks right, edit `/etc/lighthouse/agent.env` and start the service:

```bash
systemctl enable --now lighthouse-agent
```

The service checks every night at 4:00. Add `--apply` to `LIGHTHOUSE_ARGS` to install updates too.

The same script works in a Debian or Ubuntu VM and on other Linux hosts. Use `--host-packages` there
instead of `--node`.

## In a container, over SSH

This needs the `-agent` image, which has an SSH client.

### 1. Make a key for this only

```bash
mkdir -p lighthouse-ssh && ssh-keygen -t ed25519 -N '' -C lighthouse -f lighthouse-ssh/id_ed25519
```

It can't have a passphrase, because nobody is there to type it.

### 2. Limit what the key can do

On the node, add this line to `/root/.ssh/authorized_keys`. Use the address Lighthouse connects from, and
the contents of `id_ed25519.pub`:

```text
restrict,from="192.168.1.50" ssh-ed25519 AAAA... lighthouse
```

`from` refuses the key from any other address, and `restrict` turns off port forwarding and terminals.

**The key still gives root on the node.** Updating a guest means running commands in it with `pct exec`,
which only root can do, and the Proxmox API has no equivalent. A Proxmox API token with limited rights
would be better, but can't do this job.

### 3. Trust the node's host key

```bash
ssh-keyscan -t ed25519 192.168.1.10 > lighthouse-ssh/known_hosts
```

Compare the fingerprint with the one the node shows:

```bash
ssh-keygen -lf lighthouse-ssh/known_hosts
```

```bash
# on the node
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
```

### 4. Run it

```yaml
services:
  lighthouse:
    image: ghcr.io/grio-co/lighthouse:latest-agent
    restart: unless-stopped
    # Enough to finish or undo an update when it is stopped.
    stop_grace_period: 15m
    environment:
      TZ: Europe/Amsterdam
    volumes:
      - ./lighthouse-ssh:/root/.ssh:ro
      # Only if it should update the containers on this machine too:
      - /var/run/docker.sock:/var/run/docker.sock
    command:
      - agent
      - --node=pve1
      - --ssh-host=root@192.168.1.10
      - --ssh-key=/root/.ssh/id_ed25519
      - --schedule=0 0 4 * * *
```

To run it as a guest on the node itself, see
[`deploy/oci`](https://github.com/grio-co/lighthouse/blob/main/deploy/oci/README.md).

## Start small

Try one guest you can miss before you let it loose on all of them:

```bash
lighthouse agent --node pve1 --providers lxc-packages --include my-test-guest --apply
```

`--include` and `--exclude` accept names, IDs such as `ct:105` and patterns such as `web-*`.

With `--apply`, the node's own packages are updated as well. Leave those to yourself with:

```bash
lighthouse agent --node pve1 --providers lxc-packages,docker-images --apply
```

## Which access does each part need?

| Provider | Updates | Needs |
|---|---|---|
| `docker-images` | containers | the Docker socket |
| `lxc-packages` | packages in running LXC guests | root on the node |
| `oci-images` | nothing: reports guests whose OCI image is outdated | root on the node |
| `host-packages` | packages on the node, or on this machine with `--host-packages` | root there |
| `docker-packages` | packages inside running containers, off by default | the `docker` command, which the images don't have |

`--host-packages` in a container updates that container, not the machine it runs on.

How each of these works is described in [fleet updates](fleet-updates.md).
