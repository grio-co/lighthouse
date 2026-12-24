# Coming from Watchtower

Change the image and keep the rest.

=== "Docker Compose"

    ```diff
     services:
       watchtower:
    -    image: containrrr/watchtower
    +    image: ghcr.io/grio-co/lighthouse
    ```

    ```bash
    docker compose up -d
    ```

=== "docker run"

    ```bash
    docker rm -f watchtower
    ```

    Then run the command you used before, with `ghcr.io/grio-co/lighthouse` as the image.

Coming from the fedor fork, the image to replace is `nickfedor/watchtower` or
`ghcr.io/nicholas-fedor/watchtower`.

To check, look at the log. It shows the version and when the first check runs:

```bash
docker logs watchtower
```

To go back, put the old image name back.

!!! warning "Remove `DOCKER_API_VERSION`"
    It was a common fix to make Watchtower work with Docker 29. Lighthouse agrees on a version with
    Docker by itself, and an old setting can stop it from connecting.

## From containrrr/watchtower

Every setting and label of the last release, 1.7.1, still works, with one difference:

!!! warning "Set `REPO_HOST` if you use `REPO_USER` and `REPO_PASS` for a registry other than Docker Hub"
    Watchtower sends these credentials to every registry it checks. Lighthouse only sends them to one:
    Docker Hub, or the registry in `REPO_HOST`, such as `REPO_HOST=ghcr.io`.

| Watchtower | Lighthouse | |
|---|---|---|
| `WATCHTOWER_*` variables | `LIGHTHOUSE_*` | Both work. If both are set, `LIGHTHOUSE_*` wins. |
| `com.centurylinklabs.watchtower.*` labels | `lighthouse.*` | Both work. If both are set, `lighthouse.*` wins. |
| `watchtower_*` metrics | the same | Dashboards keep working. |

There is no need to rename anything.

## From the fedor fork

The settings both forks inherited work the same. Those the fedor fork added since don't exist here. As
environment variables and labels they are ignored without a message, so check whether you use any. As a
command line flag, an unknown setting stops Lighthouse from starting.

| Fedor fork | Lighthouse |
|---|---|
| `WATCHTOWER_HTTP_API_HOST`, `WATCHTOWER_HTTP_API_PORT` | `LIGHTHOUSE_WEB_ADDRESS`, such as `:8080` |
| `WATCHTOWER_HTTP_API_TLS_CERT`, `WATCHTOWER_HTTP_API_TLS_KEY` | `LIGHTHOUSE_TLS_CERT`, `LIGHTHOUSE_TLS_KEY` |
| `WATCHTOWER_COOLDOWN_DELAY` | No equivalent. Updates are installed at the first check that finds them. |
| `WATCHTOWER_UPDATE_ON_START` | No equivalent. Run once with `--run-once`. |
| `WATCHTOWER_SKIP_IMAGE_NAMES`, `WATCHTOWER_MONITOR_IMAGE_NAMES` | Labels, see [container selection](container-selection.md) |
| `WATCHTOWER_USE_COMPOSE_DEPENDS_ON` | The label `lighthouse.depends-on` |
| `WATCHTOWER_GIT_*`, changelogs, disk space checks, the extra `/v1` endpoints | No equivalent |

**If you rely on one of these, stay with the fedor fork.** It is well maintained. Compared with version
1.25.0 in December 2026.

## What you can turn on now

- `LIGHTHOUSE_HEALTH_GATED=true`: go back to the previous version if the new one fails.
- The label `lighthouse.probe`: check an address after an update.
- [Proxmox guests and hosts](proxmox.md).

Don't run two updaters side by side. Lighthouse removes an older Watchtower or Lighthouse container it
finds, unless they have different [scopes](running-multiple-instances.md).
