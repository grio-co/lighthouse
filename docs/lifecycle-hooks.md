# Lifecycle hooks

## Executing commands before and after updating

!!! note 
    These are shell commands executed with `sh`, and therefore require the container to provide the `sh`
    executable.

> **DO NOTE**: If the container is not running then lifecycle hooks can not run and therefore 
> the update is executed without running any lifecycle hooks.

It is possible to execute _pre/post\-check_ and _pre/post\-update_ commands
**inside** every container updated by Lighthouse.

-   The _pre-check_ command is executed for each container prior to every update cycle.
-   The _pre-update_ command is executed before stopping the container when an update is about to start.
-   The _post-update_ command is executed after restarting the updated container
-   The _post-check_ command is executed for each container post every update cycle.

This feature is disabled by default. To enable it, you need to set the option
`--enable-lifecycle-hooks` on the command line, or set the environment variable
`LIGHTHOUSE_LIFECYCLE_HOOKS` to `true`.

### Specifying update commands

The commands are specified using docker container labels, the following are currently available:

| Type        | Docker Container Label                                 |
| ----------- | ------------------------------------------------------ | 
| Pre Check   | `lighthouse.lifecycle.pre-check`   |
| Pre Update  | `lighthouse.lifecycle.pre-update`  | 
| Post Update | `lighthouse.lifecycle.post-update` |
| Post Check  | `lighthouse.lifecycle.post-check`  |

These labels can be declared as instructions in a Dockerfile (with some example .sh files) or be specified as part of
the `docker run` command line:

=== "Dockerfile"
    ```docker 
    LABEL lighthouse.lifecycle.pre-check="/sync.sh"
    LABEL lighthouse.lifecycle.pre-update="/dump-data.sh"
    LABEL lighthouse.lifecycle.post-update="/restore-data.sh"
    LABEL lighthouse.lifecycle.post-check="/send-heartbeat.sh"
    ```

=== "docker run"
    ```bash 
    docker run -d \
    --label=lighthouse.lifecycle.pre-check="/sync.sh" \
    --label=lighthouse.lifecycle.pre-update="/dump-data.sh" \
    --label=lighthouse.lifecycle.post-update="/restore-data.sh" \
    --label=lighthouse.lifecycle.post-check="/send-heartbeat.sh" \
    someimage
    ```

### Timeouts
The timeout for all lifecycle commands is 60 seconds. After that, a timeout will
occur, forcing Lighthouse to continue the update loop.

#### Pre- or Post-update timeouts

For the `pre-update` or `post-update` lifecycle command, it is possible to override this timeout to
allow the script to finish before forcefully killing it. This is done by adding the
label `lighthouse.lifecycle.pre-update-timeout` or post-update-timeout respectively followed by
the timeout expressed in minutes.

If the label value is explicitly set to `0`, the timeout will be disabled.  

### Execution failure

If the `pre-update` command fails, the container is not updated, and the update is tried again at the next
check. Exit code 75 (`EX_TEMPFAIL`) does the same without an error in the log, so use it to postpone an
update. If one of the other commands fails, the error is logged and the update continues.
