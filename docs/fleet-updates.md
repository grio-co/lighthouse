# Fleet updates

To set it up, start with [Proxmox and packages](proxmox.md).

Lighthouse began as a Docker image updater, where "update" meant one thing:
pull a newer image and replace the container. A homelab needs at least four,
and they share almost nothing:

| What | What "update" means |
|---|---|
| Docker container | Replace it with one built from a newer image |
| OCI-derived LXC | Compare the installed manifest digest to the registry |
| Conventional LXC | Run the distribution's package manager inside it |
| Proxmox node | Run apt on the hypervisor — and never reboot it |

Each is a **provider**. The engine knows only the interface, so adding a fifth
is a new file rather than an edit to a dispatcher.

```bash
lighthouse agent --node pve1
```

## The safety property

**A check never installs, removes, restarts or recreates anything.** Dry-run is
not a flag each provider has to remember to honour — it is `Apply` never being
called. Nothing changes unless you pass `--apply`.

The one exception is that a check refreshes the package index, which is a
write. Without it, a check reports against a stale index and is not worth
having. Nothing installed changes.

## Providers

| Provider | Updates | Requires |
|---|---|---|
| `docker-images` | Containers whose image has a newer version | A reachable Docker socket |
| `oci-images` | Proxmox guests built from an OCI image | `--node`, plus `pct`/`pvesh` access |
| `lxc-packages` | Packages inside Proxmox LXC guests | `--node`, plus `pct`/`pvesh` access |
| `host-packages` | Packages on the host or Proxmox node itself | A supported package manager |
| `docker-packages` | Packages inside running containers | Opt-in — see below |

Providers are enabled automatically from what is configured and reachable.
To see what this machine can actually reach, and why:

```bash
lighthouse providers
```

Run that first when a provider is not doing what you expect. It distinguishes
"not configured" from "configured but unreachable", which look identical in a
run's output.

## Package managers

`lxc-packages`, `host-packages` and `docker-packages` all detect the target's
package manager rather than assuming apt:

`apt` · `dnf` · `yum` · `apk` · `zypper` · `pacman`

Detection is one round trip, not one per candidate — on a node with 46 guests,
probing six managers separately would make connection setup the dominant cost
of a run. Force one with `--package-manager` if your fleet is homogeneous.

Adding a distribution is one table entry in `pkg/pkgmgr/backends.go`.

## The Proxmox node

The node is the most conservative target in the tree, because the blast radius
is the whole fleet:

- **It is never rebooted.** A pending reboot is reported loudly and left for a
  human to schedule. On a hypervisor that means every guest going down.
- **Kernel upgrades are called out by name.** Installing `proxmox-kernel-*`
  changes nothing until the node restarts, and a report that said "upgraded,
  now up to date" would be actively misleading.
- **Upgrades are serialised.** `dpkg` takes a machine-wide lock; concurrency
  against one host does not go faster, it dies on the lock.

## Rollback

With `--apply`, a package update inside an LXC guest can be undone:

1. Lighthouse checks that the guest works. If it is already unhealthy, it is
   left alone, because the result of an update could not be judged.
2. It takes a Proxmox snapshot.
3. It updates the packages.
4. It checks the guest again. If that fails, it restores the snapshot and starts
   the guest. Otherwise it deletes the snapshot.

A guest is healthy when it responds, no systemd service has failed that worked
before, and every probe you configured passes. It has a minute to get there
(`--probe-timeout`) and must then stay healthy for ten seconds.

Probes run from where Lighthouse runs, so it must be able to reach the address:

```bash
lighthouse agent --node pve1 --apply \
  --probe 'plex=http://192.168.1.20:32400/identity' \
  --probe 'ct:3111=tcp://192.168.1.21:5432'
```

The target is a name, an ID or a glob. An HTTP probe passes on any 2xx or 3xx
status.

An update that was rolled back is not tried again until the pending packages
change. Lighthouse keeps that in memory, so it doesn't apply when a timer starts
a new process for every run.

### What to know before you use it

- **A rollback restores the whole guest.** Anything written to its disks between
  the snapshot and the rollback is lost, such as database records. That is
  usually a few minutes.
- **Not every guest can have snapshots.** The storage has to support them (ZFS,
  LVM-thin, Btrfs, Ceph), and guests with bind mounts usually can't have them.
  Such a guest is **not updated**, and reported as failed. To update it without
  a way back, run it separately with `--include` and `--guest-snapshots=false`.
- **A snapshot that was left behind blocks updates.** If Lighthouse is killed
  during an update, the snapshot `lighthouse-<date>-<time>` stays. Lighthouse
  won't touch that guest until you deal with it. To go back, run `pct rollback`,
  then `pct start`, as the guest is stopped afterwards. In both cases, delete the
  snapshot with `pct delsnapshot`.
- **Give Lighthouse time to stop.** When it is stopped during an update, it rolls
  that guest back first, which can take minutes. The systemd service allows for
  that. Docker kills a container after ten seconds, so set
  `stop_grace_period: 15m` in Compose, or `--stop-timeout 900` with `docker run`.
- **Hosts are not rolled back.** The same check runs after an upgrade of the
  host or Proxmox node, but a problem is only reported. Packages are never
  downgraded.

## Where Lighthouse runs vs. where commands land

These are separate, and conflating them is the most common misconfiguration.

`pct` and `pvesh` exist **only on a Proxmox node** and cannot be installed
anywhere else. So when Lighthouse runs in a container — the normal deployment —
the process moves but the commands do not. They go over ssh:

```bash
lighthouse agent --node pve1 --ssh-host root@192.168.1.10 --ssh-key /etc/lighthouse/id_ed25519
```

Passing `--node` without `--ssh-host` from inside a container is refused at
startup with that explanation, rather than failing once per guest with
`pct: command not found`.

The key must have no passphrase: ssh runs in `BatchMode`, which refuses to
prompt, because there is nobody to answer it. A fresh container also has an
empty `known_hosts`, so seed it:

```bash
ssh-keyscan <node-ip> >> /root/.ssh/known_hosts
```

## OCI guests are detect-and-pull, not rebuild

Proxmox squashes every image layer into one rootfs when it creates the guest.
There is no image left to swap, so there is no in-place update — the guest *is*
the unpacked image, plus whatever has happened to it since.

`oci-images` therefore reports drift and, with `--pull-oci`, fetches the newer
image. It stops there. Rebuilding means reproducing the guest's network,
mountpoints, resources and lifecycle, and getting any of that subtly wrong
loses data silently. That belongs behind a per-guest decision.

Guests opt in by carrying a tag that records their source image:

```bash
lighthouse proxmox --node pve1 --tag-guest 3136 --image docker.io/library/alpine:3.20
```

The tag is necessary because Proxmox stores no link between a guest and the
image it came from, and the template filename keeps only the last path element
and tag — `docker.io/library/alpine:3.20` becomes `alpine_3.20.tar`, losing the
registry and namespace irrecoverably.

Until a guest is rebuilt, `lxc-packages` is the only thing that will patch it.
The two providers are not alternatives.

## In-container package updates

`docker-packages` is opt-in and should stay that way for anything built from a
maintained image. It fights the model: the container's filesystem is ephemeral,
so every upgrade is discarded the next time the image is pulled and the
container recreated. For an image-managed container the correct fix is a newer
image, which `docker-images` already does.

It exists for the cases where that is not true — an image abandoned upstream,
one built locally and not rebuilt on a schedule, a long-lived container nobody
is going to recreate this quarter. Patching those in place is worse than
rebuilding and much better than leaving them.

```bash
lighthouse agent --providers docker-packages --include legacy-app --apply
```

## Scheduling

```bash
# One run, then exit. Good for a systemd timer or CI.
lighthouse agent --node pve1

# Nightly at 04:00, in the container's TZ.
lighthouse agent --node pve1 --schedule "0 0 4 * * *"

# Or an interval.
lighthouse agent --node pve1 --interval 6h
```

Scheduling is the agent's own rather than an external timer, so one process
holds the run lock. Two overlapping runs would have two package managers
contending for the same `dpkg` lock on the same guest.

## Filtering

`--include` and `--exclude` take names or globs, and match against both the
target ID and its name, so you need not know which form Lighthouse stores:

```bash
lighthouse agent --node pve1 --include 'ct:31*'
lighthouse agent --node pve1 --exclude plex --exclude 'cv-*'
```

## Notifications

`lighthouse agent` uses the same [notification settings](notifications.md) as
the Docker-only mode:

```bash
lighthouse agent --node pve1 --schedule "0 0 4 * * *" \
  --notification-url "ntfy://ntfy.sh/my-homelab"
```

You get one message per run, listing what was updated, what failed, what needs a
reboot and which updates are available. A run with nothing to report sends
nothing. A list of available updates is sent once, and again when it changes.

## Docker settings

Flags and environment variables for containers also apply to `lighthouse agent`,
including `--monitor-only`, `--health-gated`, `--health-timeout`,
`--stop-timeout`, `--label-take-precedence` and `--host`.

## Deployment

Lighthouse runs in all three runtimes it manages:

| Runtime | See |
|---|---|
| Docker | `deploy/docker/compose.agent.yml` |
| LXC / bare host | `deploy/lxc/install.sh` |
| Proxmox OCI guest | `deploy/oci/README.md` |

The agent image is `dockerfiles/Dockerfile.agent`, which is Alpine-based rather
than scratch. It carries an ssh client, because reaching a Proxmox node needs
one and a scratch image has no binaries at all.
