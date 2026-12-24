# Contributing

You need [Go](https://go.dev/doc/install) 1.26 or newer, and Docker to build the images.

```bash
git clone https://github.com/<you>/lighthouse.git
cd lighthouse
go build
go test ./...
```

To build the images from your copy:

```bash
docker build -t lighthouse .
docker build -t lighthouse-agent -f dockerfiles/Dockerfile.agent .
```

The end-to-end test starts a throwaway Docker or Podman in a container and runs real updates and
rollbacks in it. It uses the image `lighthouse:it`:

```bash
docker build -t lighthouse:it .
scripts/integration/engine-matrix.sh docker 29
```

To read the documentation as a site:

```bash
pip install -r docs-requirements.txt
mkdocs serve
```

Pull requests need passing checks. Please add a test for what you change, and report security problems
as described in [SECURITY.md](SECURITY.md).
