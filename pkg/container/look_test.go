package container

import (
	"net/http"

	"github.com/moby/moby/api/types/image"
	cli "github.com/moby/moby/client"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/ghttp"

	t "github.com/grio-co/lighthouse/v2/pkg/types"
)

var _ = Describe("looking for an update without downloading it", func() {
	const (
		// Nothing listens there, so Lighthouse has to ask the engine.
		name = "localhost:1/app:latest"
		have = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		new_ = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	var server *ghttp.Server
	var client dockerClient
	var app *Container
	BeforeEach(func() {
		server = ghttp.NewServer()
		api, err := cli.New(cli.WithAPIVersion("1.51"), cli.WithHost(server.URL()),
			cli.WithHTTPClient(server.HTTPTestServer.Client()))
		Expect(err).NotTo(HaveOccurred())
		client = dockerClient{api: api}
		app = MockContainer(WithImageName(name))
		app.imageInfo.RepoDigests = []string{"localhost:1/app@" + have}
	})
	AfterEach(func() { server.Close() })

	registryHas := func(digest string) http.HandlerFunc {
		return ghttp.CombineHandlers(
			ghttp.VerifyRequest("GET", "/v1.51/distribution/"+name+"/json"),
			ghttp.RespondWithJSONEncoded(http.StatusOK, map[string]any{"Descriptor": map[string]any{"digest": digest}}))
	}
	localImage := func(id string) http.HandlerFunc {
		return ghttp.CombineHandlers(
			ghttp.VerifyRequest("GET", "/v1.51/images/"+name+"/json"),
			ghttp.RespondWithJSONEncoded(http.StatusOK, image.InspectResponse{ID: id}))
	}

	It("finds a newer image in the registry", func() {
		server.AppendHandlers(registryHas(new_))
		Expect(client.LookForUpdate(app, t.UpdateParams{})).To(BeTrue())
	})
	It("finds nothing when the container runs the newest image", func() {
		server.AppendHandlers(registryHas(have), localImage(app.containerInfo.Image))
		Expect(client.LookForUpdate(app, t.UpdateParams{})).To(BeFalse())
	})
	It("finds a newer image that was downloaded already", func() {
		server.AppendHandlers(registryHas(have), localImage(new_))
		Expect(client.LookForUpdate(app, t.UpdateParams{})).To(BeTrue())
	})
	It("doesn't ask the registry with no-pull", func() {
		server.AppendHandlers(localImage(new_))
		Expect(client.LookForUpdate(app, t.UpdateParams{NoPull: true})).To(BeTrue())
	})
	It("says so when it can't tell", func() {
		server.AppendHandlers(ghttp.RespondWith(http.StatusNotFound, `{"message":"not found"}`))
		_, err := client.LookForUpdate(app, t.UpdateParams{})
		Expect(err).To(MatchError(ErrNeedsDownload))
		Expect(server.ReceivedRequests()).To(HaveLen(1))
	})
	It("rejects a pinned image", func() {
		_, err := client.LookForUpdate(MockContainer(WithImageName(have)), t.UpdateParams{})
		Expect(err).To(MatchError(errPinnedImage))
	})
})
