# Lighthouse

Lighthouse keeps a homelab up to date: Docker containers, Proxmox guests and the hosts
underneath. After updating a container it checks that the new version works, and puts the old
one back if it doesn't.

It is a maintained fork of [Watchtower](https://github.com/containrrr/watchtower), and its
settings and labels still work.

- **[Quick start](quick-start.md)**: containers, in one command
- **[Coming from Watchtower](migration.md)**: two minutes, usually one line
- **[Proxmox and packages](proxmox.md)**: guests, nodes and other Linux hosts
- **[Threat model](threat-model.md)**: what you give Lighthouse access to, and what that means
- **[All settings](arguments.md)**

!!! tip "Only running Docker?"
    [nicholas-fedor/watchtower](https://github.com/nicholas-fedor/watchtower) is the actively
    maintained Watchtower, and [What's Up Docker](https://github.com/getwud/wud) has a full web
    interface. Both are good choices. Lighthouse is for people who also run Proxmox.
