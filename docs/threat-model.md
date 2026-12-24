# Threat model

Lighthouse needs a lot of access to do its job. This page says what you hand over, what could go wrong
and what limits it, so you can decide whether that is worth it.

## What you give it

| Access | What it amounts to |
|---|---|
| The Docker socket | **Root on that machine.** Anyone who can create containers can mount its disk. |
| An SSH key for a Proxmox node | **Root on the node and in every guest.** |
| Running it on the node | The same, without a key that can leak. |
| Registry credentials | Whatever that account may do. |
| Notification addresses | Posting messages as you. |

So treat Lighthouse as part of the machine it manages. Whoever takes over Lighthouse has that machine.

Two things that look like a limit and aren't:

- **Mounting the socket read-only** (`:ro`). That protects the socket file. Every command still works.
- **A socket proxy.** Lighthouse has to create containers, and that is enough to become root.

## What could go wrong

### A bad update

This is the most likely one. An update can be broken, or made by someone who took over the project you
depend on.

- Lighthouse installs what the registry offers for your tag. **It doesn't check signatures of the images
  it updates.**
- [Health-gated updates and probes](arguments.md#health-gated_updates_rollback) catch versions that don't
  work. They don't catch one that works and is malicious.
- Updating automatically means you get a bad release sooner, and also a security fix. For anything that
  holds secrets, consider `lighthouse.monitor-only=true` and updating by hand.

### Someone reaches the web console or the HTTP API

Both are off by default. With the token, someone can start updates, change how updates are done and read
container names, settings and logs. They can't choose another image or make up commands, but they can turn
on the lifecycle hooks that are already in your labels.

- The token is the only protection. Use a long random one: `openssl rand -hex 32`.
- Without `--tls-cert` and `--tls-key`, the token travels unencrypted.
- Give the console a hostname of its own. Browsers share cookies between all ports of a host, so another
  service on the same name receives the sign-in cookie.
- Signing out removes the cookie from that browser. A copy of it stays valid for up to 12 hours. To end
  every session, change the token, or restart Lighthouse if you didn't set `--session-secret`.
- By default it listens on every address. Publish the port on one address only, such as
  `127.0.0.1:8080:8080`, and don't expose it to the internet.
- The sign-in page limits attempts per address. Requests with a token in the `Authorization` header are
  not limited.

### Someone gets hold of a container image or its labels

Labels can come from the image, not just from you. Whoever makes an image can set any `lighthouse.*`
label on it, unless you set the same one yourself.

- [Lifecycle hooks](lifecycle-hooks.md) run commands **inside that container**, where the image's maker
  runs code anyway. They are off by default.
- `lighthouse.probe` makes Lighthouse send a request to the address in the label, also inside your
  network. It only looks at the status of the answer and passes nothing on.
- An image can claim to be Lighthouse with the label `lighthouse=true`. When Lighthouse starts and finds
  several such containers, it stops and removes all but the newest, which can be itself. To prevent that,
  set `lighthouse=false` on containers whose image you don't trust, or give Lighthouse a
  [scope](running-multiple-instances.md).

### Someone gets hold of a secret

- Registry credentials in `REPO_USER` and `REPO_PASS` go to one registry only: Docker Hub, or the one in
  `REPO_HOST`. A [`config.json`](private-registries.md) keeps them out of the environment.
- `--trace` writes credentials to the log.
- Environment variables can be read by anyone who can inspect the container. The settings under
  [secrets](arguments.md#secretsfiles) can be read from a file.
- Anyone who can read the SSH key file is root on the node, from the addresses you allowed.
  [Limit the key](proxmox.md#2_limit_what_the_key_can_do).

### Someone pretends to be the Proxmox node

Lighthouse refuses a node whose host key it doesn't know or that has changed. That is worth as much as the
check you did when you [added the key](proxmox.md#3_trust_the_nodes_host_key).

### Someone tampers with Lighthouse itself

Images are built on GitHub from the public source and signed there, and each comes with a list of what
is in it. To check a signature with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/):

```bash
cosign verify ghcr.io/grio-co/lighthouse:latest \
  --certificate-identity-regexp '^https://github\.com/grio-co/lighthouse/\.github/workflows/images\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

By default Lighthouse updates itself like any other container. To decide that yourself, pin its version
or give it the label `lighthouse.enable=false`.

## What Lighthouse does to limit the damage

- `lighthouse agent` changes nothing without `--apply`, and never reboots a machine. **The container-only
  mode does update by default**; add `--monitor-only` to prevent that.
- The web console, HTTP API, metrics and lifecycle hooks are off unless you turn them on.
- It sends no usage data. It contacts your registries, your notification services and the machines you
  configure.

## Not covered

- Protecting a machine from someone who already has root on it, or access to its Docker socket.
- Machines with users who don't trust each other.
- Undoing what an update did to your data.

## Reporting a problem

See [SECURITY.md](https://github.com/grio-co/lighthouse/blob/main/SECURITY.md).
