package container

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/grio-co/lighthouse/v2/pkg/registry"
	"github.com/grio-co/lighthouse/v2/pkg/registry/digest"
	t "github.com/grio-co/lighthouse/v2/pkg/types"
	sdkClient "github.com/moby/moby/client"
	log "github.com/sirupsen/logrus"
)

// ErrNeedsDownload means that only downloading the image would tell whether it
// is newer.
var ErrNeedsDownload = errors.New("can't tell without downloading the image")

// LookForUpdate reports whether IsContainerStale would find a newer image, but
// only asks the registry. It doesn't download anything.
func (client dockerClient) LookForUpdate(container t.Container, params t.UpdateParams) (bool, error) {
	ctx := context.Background()
	imageName := container.ImageName()

	if !container.IsNoPull(params) {
		if strings.HasPrefix(imageName, "sha256:") {
			return false, errPinnedImage
		}
		opts, err := registry.GetPullOptions(imageName)
		if err != nil {
			return false, err
		}
		current, err := digest.CompareDigest(container, opts.RegistryAuth)
		if err != nil {
			log.Debugf("Could not ask the registry about %s, asking the engine to: %v", imageName, err)
			current, err = client.compareThroughEngine(ctx, container, opts.RegistryAuth)
		}
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrNeedsDownload, err)
		}
		if !current {
			return true, nil
		}
	}

	// A newer image can have been downloaded already.
	stale, _, err := client.HasNewImage(ctx, container)
	return stale, err
}

// compareThroughEngine lets the engine ask the registry. It can reach some that
// Lighthouse can't, such as one without TLS. Podman doesn't support this.
func (client dockerClient) compareThroughEngine(ctx context.Context, container t.Container, auth string) (bool, error) {
	if !container.HasImageInfo() {
		return false, errorNoImageInfo
	}
	remote, err := client.api.DistributionInspect(ctx, container.ImageName(),
		sdkClient.DistributionInspectOptions{EncodedRegistryAuth: auth})
	if err != nil {
		return false, err
	}
	for _, local := range container.ImageInfo().RepoDigests {
		if strings.HasSuffix(local, "@"+remote.Descriptor.Digest.String()) {
			return true, nil
		}
	}
	return false, nil
}
