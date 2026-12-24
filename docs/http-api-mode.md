# HTTP API

Lighthouse provides an HTTP API mode that enables an HTTP endpoint that can be requested to trigger container updating. The current available endpoint list is:

-   `/v1/update` - triggers an update for all of the containers monitored by this Lighthouse instance.

---

To enable this mode, use the flag `--http-api-update`. For example, in a Docker Compose config file:

```yaml
services:
  app-monitored-by-lighthouse:
    image: myapps/monitored-by-lighthouse
    labels:
      - "lighthouse.enable=true"

  lighthouse:
    image: ghcr.io/grio-co/lighthouse
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    command: --debug --http-api-update
    environment:
      - LIGHTHOUSE_HTTP_API_TOKEN=mytoken
    labels:
      - "lighthouse.enable=false"
    ports:
      - 127.0.0.1:8080:8080
```

By default, enabling this mode prevents periodic polls (i.e. what is specified using `--interval` or `--schedule`). To run periodic updates regardless, pass `--http-api-periodic-polls`.

Every request needs the token from `LIGHTHOUSE_HTTP_API_TOKEN` in its `Authorization` header. Use a long random one, and read the [threat model](threat-model.md#someone_reaches_the_web_console_or_the_http_api) before you make the port reachable for others. In this case, there is a port bind to the host machine, allowing to request localhost:8080 to reach Lighthouse. The following `curl` command would trigger an image update:

```bash
curl -H "Authorization: Bearer mytoken" localhost:8080/v1/update
```

---

In order to update only certain images, the image names can be provided as URL query parameters. The following `curl` command would trigger an update for the images `foo/bar` and `foo/baz`:

```bash
curl -H "Authorization: Bearer mytoken" "localhost:8080/v1/update?image=foo/bar,foo/baz"
```
