# Running multiple instances

By default, Lighthouse will clean up other instances and won't allow multiple instances running on the same Docker host or swarm. It is possible to override this behavior by defining a [scope](arguments.md#filter_by_scope) to each running instance. 

!!! note
    - Multiple instances can't run with the same scope;
    - An instance without a scope will clean up other running instances, even if they have a defined scope;
    - Supplying `none` as the scope will treat `lighthouse.scope=none`, `lighthouse.scope=` and the lack of a `lighthouse.scope` label as the scope `none`. This effectly enables you to run both scoped and unscoped Lighthouse instances on the same machine.

To define an instance monitoring scope, use the `--scope` argument or the `LIGHTHOUSE_SCOPE` environment variable on startup and set the `lighthouse.scope` label with the same value for the containers you want to include in this instance's scope (including the instance itself).

For example, in a Docker Compose config file:

```yaml
services:
  app-with-scope:
    image: myapps/monitored-by-lighthouse
    labels: [ "lighthouse.scope=myscope" ]

  scoped-lighthouse:
    image: ghcr.io/grio-co/lighthouse
    volumes: [ "/var/run/docker.sock:/var/run/docker.sock" ]
    command: --interval 30 --scope myscope
    labels: [ "lighthouse.scope=myscope" ] 

  unscoped-app-a:
    image: myapps/app-a

  unscoped-app-b:
    image: myapps/app-b
    labels: [ "lighthouse.scope=none" ]
    
  unscoped-app-c:
    image: myapps/app-b
    labels: [ "lighthouse.scope=" ]
    
  unscoped-lighthouse:
    image: ghcr.io/grio-co/lighthouse
    volumes: [ "/var/run/docker.sock:/var/run/docker.sock" ]
    command: --interval 30 --scope none
```
