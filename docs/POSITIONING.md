# Positioning

*Decided 2026-12-03. Competitor figures were observed the same day, from GitHub and Docker Hub.*

## The one-line pitch

> **Unattended updates for your Proxmox homelab: snapshot first, probe after, roll back automatically.**

Lighthouse keeps a Proxmox VE homelab patched across every layer: LXC containers and VMs, the Docker containers running inside them, and the host's own packages. Every update is followed by a probe. If a guest or container fails it, Lighthouse puts it back the way it was and tells you. When a host fails it, Lighthouse stops and tells you, and never guesses at a downgrade.

## Who it is for

**People who run Proxmox VE at home or in a small lab.** Most of their services run as Docker containers inside LXC containers or VMs, and today they patch with a mix of cron, the community `update-lxcs` script, Watchtower and remembering to do it.

It is not trying to be the best container-only updater. Docker users without Proxmox are well served already (see below).

## What we claim, layer by layer

This table describes v2.0.0. A row goes in the release notes only once an end-to-end test shows it is true. Each claim has to survive an r/Proxmox reader checking it.

| Layer | Before the update | After the update | If the probe fails |
|---|---|---|---|
| Docker container | keeps the old image digest | healthcheck, HTTP or TCP probe | **rolls back automatically** to the old digest and notifies |
| LXC / VM guest | Proxmox snapshot | guest command, HTTP or TCP probe | **rolls back automatically** to the snapshot and notifies |
| Host / PVE node packages | nothing (a ZFS-root snapshot is a stretch goal) | probe | **stops and notifies**; no automatic downgrade |

**Updates are check-only by default.** Nothing changes until you pass `--apply` (the guest and host agent) or turn off `--dry-run` (the Proxmox command). The default run tells you what *would* change. The tool holds a Docker socket and Proxmox credentials, so being trustworthy starts with doing nothing unasked.

## The landscape, and where Lighthouse fits

| Tool | What it does well | Rollback | Proxmox guests / host |
|---|---|---|---|
| [nicholas-fedor/watchtower](https://github.com/nicholas-fedor/watchtower) (4.9K★, 21.5M pulls, Apache-2.0) | The maintained Watchtower: weekly releases, Podman, 5 architectures, signed images, checks signatures of the images it updates (since 1.26.0) | if the new container can't be created or started. Not if it starts and is unhealthy (checked 2026-12-24) | no |
| [What's Up Docker](https://github.com/getwud/wud) (4.3K★, MIT) | Container update UI and triggers | containers, since 9.3.0 | no |
| [Tugtainer](https://github.com/Quenary/tugtainer) (1.6K★, MIT) | Multi-host container updates | containers | no |
| [Diun](https://github.com/crazy-max/diun), [Cup](https://github.com/sergi0g/cup) | Update notifications | n/a (notify only) | no |
| Komodo, Portainer, Dockge, Renovate | Stack management and GitOps; updates are one feature among many | none | no |
| [BassT23 Ultimate Updater](https://github.com/BassT23/Proxmox) (661★) | Cluster-wide updates for PVE hosts, LXCs, VMs and SSH hosts | snapshot or backup first; rollback is manual | yes |
| [community-scripts](https://github.com/community-scripts/ProxmoxVE) `update-lxcs` / `update-apps` | The scripts most homelabs already run | vzdump restore, for its own apps only | LXC only |
| [ProxPatch](https://github.com/gyptazy/ProxPatch) | Rolling PVE node patching with migration | none | nodes only |
| [Fleetdeck](https://github.com/NishantJh/Fleetdeck) (new, Oct 2026) | One dashboard for PVE, LXC, VMs, Incus and Compose | snapshot plus a manual rollback button | yes |

**The gap:** nobody pairs Proxmox-guest updates with an *automatic*, probe-gated rollback. The Proxmox-side tools snapshot and leave the rest to you. The container tools roll back but stop at the container.

**The window is short.** BassT23 and Fleetdeck are each one feature away from this. We ship a small, honest v2.0.0 soon rather than a complete one later.

## How we talk about others

- Lighthouse descends from [containrrr/watchtower](https://github.com/containrrr/watchtower). Its flags, `WATCHTOWER_*` variables and `com.centurylinklabs.watchtower.*` labels keep working, and we credit the original authors everywhere.
- **If you only run Docker, use the fedor fork or WUD.** We say so in the README. We never pitch "Watchtower is dead".
- WUD and Tugtainer got container rollback first, and we credit them.
- We offer our container rollback to the fedor fork after v2.0.0.

## What Lighthouse will not do

- No paid tier, no hosted service, no Kubernetes, no Windows containers.
- No automatic package downgrades on hosts.
- No rebuilding OCI-based LXC guests from a new image. Rebuilding would discard data outside mount points, so the tool pulls the image and leaves the rebuild to you.
- No dashboard ambitions. The web console stays a small admin and status page.

## Naming

"Lighthouse" collides with Google Lighthouse in search, so launch material always says **"Lighthouse for Proxmox"** or links the repo. We are not renaming the project.
