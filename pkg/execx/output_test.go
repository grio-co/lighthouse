package execx

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOutputIsLimited(t *testing.T) {
	old := maxOutput
	maxOutput = 10 << 10
	defer func() { maxOutput = old }()

	res, err := Local{}.Run(context.Background(), "sh", "-c", "head -c 100000 /dev/zero | tr '\\0' x")
	assert.ErrorContains(t, err, "output")
	assert.LessOrEqual(t, len(res.Stdout), maxOutput)

	res, err = Local{}.Run(context.Background(), "echo", "fine")
	assert.NoError(t, err)
	assert.Equal(t, "fine\n", res.Stdout)
}
