# Quick start

You need Docker 24 or newer, or Podman 5 with its Docker-compatible socket. For Proxmox guests and
hosts, see [Proxmox and packages](proxmox.md).

## 1. See what would be updated

```bash
docker run --rm \
  -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/grio-co/lighthouse --dry-run
```

This lists every running container and what Lighthouse would do with it. Nothing is changed or
downloaded. More about [the dry run](arguments.md#dry_run).

## 2. Keep containers up to date

=== "docker-compose.yml"

    ```yaml
    services:
      lighthouse:
        image: ghcr.io/grio-co/lighthouse
        restart: unless-stopped
        environment:
          TZ: Europe/Amsterdam
          LIGHTHOUSE_SCHEDULE: "0 0 4 * * *" # every night at 4:00
          LIGHTHOUSE_HEALTH_GATED: "true"    # put the old version back if the new one fails
          LIGHTHOUSE_CLEANUP: "true"         # remove old images
        volumes:
          - /var/run/docker.sock:/var/run/docker.sock
    ```

=== "docker run"

    ```bash
    docker run -d \
      --name lighthouse \
      --restart unless-stopped \
      -e TZ=Europe/Amsterdam \
      -e LIGHTHOUSE_SCHEDULE="0 0 4 * * *" \
      -e LIGHTHOUSE_HEALTH_GATED=true \
      -e LIGHTHOUSE_CLEANUP=true \
      -v /var/run/docker.sock:/var/run/docker.sock \
      ghcr.io/grio-co/lighthouse
    ```

A schedule has six fields, and the first one is seconds. Without a schedule, Lighthouse checks every
24 hours, for the first time 24 hours after it starts.

To check often but only install updates at certain times, add an
[update window](arguments.md#update_window), such as `LIGHTHOUSE_UPDATE_WINDOW="Sat,Sun 02:00-06:00"`.

Every container is updated and restarted with the settings it already had, including Lighthouse itself.

## 3. Choose what it may touch

- To leave a container alone, give it the label `lighthouse.enable=false`.
- To be told about updates without installing them, use `lighthouse.monitor-only=true`.
- To update only the containers you pick, set `LIGHTHOUSE_LABEL_ENABLE=true` and label those with
  `lighthouse.enable=true`.

More in [container selection](container-selection.md).

A container is only updated when its tag gets a newer image. One that runs `postgres:16.4` stays on
16.4, and one that runs `postgres:latest` will one day jump to a new major version. Pin the major
version of anything that stores data.

## 4. Check that updates work

With `LIGHTHOUSE_HEALTH_GATED`, a container has to become healthy after an update. If its image has no
healthcheck, it only has to keep running. To check that it really answers, add a probe:

```yaml
services:
  web:
    image: example/web
    labels:
      lighthouse.probe: "http://:8080/health"
```

Lighthouse has to share a network with the container for this. See
[checking an address](arguments.md#checking_an_address) for the details.

A rollback restores the previous image and settings. **It doesn't undo changes the new version made to
your data**, such as a database migration, so keep making backups.

## 5. Get notified

Set `LIGHTHOUSE_NOTIFICATION_URL`, for example to `ntfy://ntfy.sh/my-homelab`. See
[notifications](notifications.md) for the other services.

## Next

- [Private registries](private-registries.md)
- [Threat model](threat-model.md): what access to the Docker socket means
- [All settings](arguments.md)
