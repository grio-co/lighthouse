# Secure connections

To reach a [remote Docker host](remote-hosts.md) over TLS, Lighthouse needs the certificates to sign in
with. Put `ca.pem`, `cert.pem` and `key.pem` in one folder and mount it. Docker explains
[how to make them](https://docs.docker.com/engine/security/protect-access/#use-tls-https-to-protect-the-docker-daemon-socket).

```bash
docker run -d \
  --name lighthouse \
  -e DOCKER_HOST=tcp://docker.example.com:2376 \
  -e DOCKER_CERT_PATH=/certs \
  -v /path/to/certs:/certs:ro \
  ghcr.io/grio-co/lighthouse --tlsverify
```

Never expose Docker's port without TLS. Anyone who can reach it has root on that machine.
