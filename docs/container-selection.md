# Container selection

By default, Lighthouse will watch all containers. However, sometimes only some containers should be updated.

There are two options:

-   **Fully exclude**: You can choose to exclude containers entirely from being watched by Lighthouse.
-   **Monitor only**: In this mode, Lighthouse checks for container updates, sends notifications and invokes the [pre-check/post-check hooks](lifecycle-hooks.md) on the containers but does **not** perform the update.

## Full Exclude 

If you need to exclude some containers, set the _lighthouse.enable_ label to `false`.  For clarity this should be set **on the container(s)** you wish to be ignored, this is not set on Lighthouse.

=== "dockerfile"

    ```docker
    LABEL lighthouse.enable="false"
    ```
=== "docker run"

    ```bash
    docker run -d --label=lighthouse.enable=false someimage
    ```

=== "docker-compose"

    ``` yaml
    services:
      someimage:
        container_name: someimage
        labels:
          - "lighthouse.enable=false"
    ```

If instead you want to [only include containers with the enable label](arguments.md#filter_by_enable_label), pass the `--label-enable` flag or the `LIGHTHOUSE_LABEL_ENABLE` environment variable on startup for Lighthouse and set the _lighthouse.enable_ label with a value of `true` on the containers you want to watch.

=== "dockerfile"

    ```docker
    LABEL lighthouse.enable="true"
    ```
=== "docker run"

    ```bash
    docker run -d --label=lighthouse.enable=true someimage
    ```

=== "docker-compose"

    ``` yaml
    services:
      someimage:
        container_name: someimage
        labels:
          - "lighthouse.enable=true"
    ```

If you wish to create a monitoring scope, you will need to [run multiple instances and set a scope for each of them](running-multiple-instances.md).

Lighthouse filters running containers by testing them against each configured criteria. A container is monitored if all criteria are met. For example:

-   If a container's name is on the monitoring name list (not empty `--name` argument) but it is not enabled (_lighthouse.enable=false_), it won't be monitored;
-   If a container's name is not on the monitoring name list (not empty `--name` argument), even if it is enabled (_lighthouse.enable=true_ and `--label-enable` flag is set), it won't be monitored;

## Monitor Only

Individual containers can be marked to only be monitored (without being updated).

To do so, set the *lighthouse.monitor-only* label to `true` on that container.

```docker
LABEL lighthouse.monitor-only="true"
```

Or, it can be specified as part of the `docker run` command line:

```bash
docker run -d --label=lighthouse.monitor-only=true someimage
```

When the label is specified on a container, Lighthouse treats that container exactly as if [`LIGHTHOUSE_MONITOR_ONLY`](arguments.md#without_updating_containers) was set, but the effect is limited to the individual container. 
