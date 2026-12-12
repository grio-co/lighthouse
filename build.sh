#!/bin/bash

BINFILE=lighthouse
if [ -n "$MSYSTEM" ]; then
    BINFILE=lighthouse.exe
fi
VERSION=$(git describe --tags)
echo "Building $VERSION..."
go build -o $BINFILE -ldflags "-X github.com/grio-co/lighthouse/v2/internal/meta.Version=$VERSION"
