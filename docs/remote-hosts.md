# Remote hosts

By default, Lighthouse is set-up to monitor the local Docker daemon (the same daemon running the Lighthouse container itself). However, it is possible to configure Lighthouse to monitor a remote Docker endpoint. When starting the Lighthouse container you can specify a remote Docker endpoint with either the `--host` flag or the `DOCKER_HOST` environment variable:

```bash
docker run -d \
  --name lighthouse \
  ghcr.io/grio-co/lighthouse --host "tcp://10.0.1.2:2375"
```

or

```bash
docker run -d \
  --name lighthouse \
  -e DOCKER_HOST="tcp://10.0.1.2:2375" \
  ghcr.io/grio-co/lighthouse
```

Note in both of the examples above that it is unnecessary to mount the _/var/run/docker.sock_ into the Lighthouse container.

!!! warning
    Port 2375 has no password and no encryption. Anyone who can reach it has root on that machine. Use it
    only on a network you trust completely, and [TLS](secure-connections.md) everywhere else.
