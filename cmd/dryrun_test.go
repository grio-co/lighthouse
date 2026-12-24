package cmd

import (
	"bytes"
	"testing"
	"time"

	"github.com/grio-co/lighthouse/v2/internal/actions/mocks"
	"github.com/grio-co/lighthouse/v2/internal/flags"
	"github.com/grio-co/lighthouse/v2/pkg/types"
	"github.com/grio-co/lighthouse/v2/pkg/window"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDryRunReport(t *testing.T) {
	data := &mocks.TestData{Containers: []types.Container{
		mocks.CreateMockContainer("new", "/new", "fake:latest", time.Now()),
		mocks.CreateMockContainer("old", "/old", "fake:latest", time.Now()),
	}, Staleness: map[string]bool{"/old": false}}
	// A window that is closed today.
	closed, err := window.Parse(time.Now().AddDate(0, 0, 3).Weekday().String() + " 02:00-03:00")
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, dryRun(&out, mocks.CreateMockClient(data, false, false), types.UpdateParams{}, closed))
	assert.Regexp(t, `(?m)^new +fake:latest +update `, out.String())
	assert.Regexp(t, `(?m)^old +fake:latest +up to date`, out.String())
	assert.Contains(t, out.String(), "2 checked, 1 to update, 0 to restart")
	assert.Contains(t, out.String(), "Updates would wait now: outside the update window")
	assert.Zero(t, data.SetAsideCount)
}

// The root command and `lighthouse proxmox` both have a --dry-run flag, with
// different defaults.
func TestProxmoxKeepsItsOwnDryRun(t *testing.T) {
	flags.SetDefaults()
	for _, tc := range []struct {
		args []string
		want bool
	}{{nil, true}, {[]string{"--dry-run=false"}, false}} {
		root := &cobra.Command{Use: "lighthouse"}
		flags.RegisterSystemFlags(root)
		sub := NewProxmoxCommand()
		root.AddCommand(sub)
		require.NoError(t, sub.ParseFlags(tc.args))
		got, err := sub.Flags().GetBool("dry-run")
		require.NoError(t, err)
		assert.Equal(t, tc.want, got)
	}
}
