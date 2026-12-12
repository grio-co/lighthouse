package container

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/api/types"
	dc "github.com/docker/docker/api/types/container"
	dockerClientSDK "github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	wt "github.com/grio-co/lighthouse/v2/pkg/types"
)

const keptID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// recoverOn runs RecoverContainers on an engine with one kept container and,
// unless its status is empty, one named app. It returns the changes made.
func recoverOn(t *testing.T, keptName string, keptRunning bool, replacement string, fn wt.Filter) (changes []string) {
	t.Helper()
	inspect := func(id, name, status string) types.ContainerJSON {
		return types.ContainerJSON{
			ContainerJSONBase: &types.ContainerJSONBase{
				ID: id, Name: "/" + name, Image: "image", HostConfig: &dc.HostConfig{},
				State: &types.ContainerState{Status: status, Running: status == "running"},
			},
			Config: &dc.Config{Image: "image"},
		}
	}
	status := "exited"
	if keptRunning {
		status = "running"
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path[strings.Index(r.URL.Path[1:], "/")+1:] // without the version
		switch {
		case r.Method != http.MethodGet:
			changes = append(changes, r.Method+" "+path+r.URL.Query().Get("name"))
			w.WriteHeader(http.StatusNoContent)
		case path == "/containers/json":
			assert.Equal(t, "1", r.URL.Query().Get("all"))
			_ = json.NewEncoder(w).Encode([]types.Container{{ID: keptID, Names: []string{"/" + keptName}}})
		case path == "/containers/"+keptID+"/json":
			_ = json.NewEncoder(w).Encode(inspect(keptID, keptName, status))
		case path == "/containers/app/json" && replacement != "":
			_ = json.NewEncoder(w).Encode(inspect("new", "app", replacement))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found"}`))
		}
	}))
	defer server.Close()
	api, err := dockerClientSDK.NewClientWithOpts(
		dockerClientSDK.WithHost("tcp://"+server.Listener.Addr().String()),
		dockerClientSDK.WithHTTPClient(server.Client()))
	require.NoError(t, err)
	require.NoError(t, dockerClient{api: api}.RecoverContainers(fn))
	return changes
}

func TestRecoverContainers(t *testing.T) {
	const (
		kept    = "app.lighthouse-old.0123456789ab"
		rename  = "POST /containers/" + keptID + "/renameapp"
		start   = "POST /containers/" + keptID + "/start"
		discard = "DELETE /containers/new"
	)
	all := func(wt.FilterableContainer) bool { return true }
	onlyApp := func(c wt.FilterableContainer) bool { return c.Name() == "/app" }
	none := func(wt.FilterableContainer) bool { return false }

	for name, tc := range map[string]struct {
		kept        string
		running     bool
		replacement string
		filter      wt.Filter
		want        []string
	}{
		"no replacement yet":            {kept, false, "", all, []string{rename, start}},
		"filter sees the original name": {kept, false, "", onlyApp, []string{rename, start}},
		"still running":                 {kept, true, "", all, []string{rename}},
		"was not running before":        {kept + ".stopped", false, "", all, []string{rename}},
		"replacement never started":     {kept, false, "created", all, []string{discard, rename, start}},
		"replacement running":           {kept, false, "running", all, nil},
		"replacement ran":               {kept, false, "exited", all, nil},
		"filtered out":                  {kept, false, "", none, nil},
		"another container's ID":        {"app.lighthouse-old.ffffffffffff", false, "", all, nil},
		"ordinary container":            {"app", false, "", all, nil},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, recoverOn(t, tc.kept, tc.running, tc.replacement, tc.filter))
		})
	}
}
