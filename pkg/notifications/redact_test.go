package notifications

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRedactURLs(t *testing.T) {
	for in, want := range map[string]string{
		`Post "https://gotify.lan:80/message?token=SECRET": refused`: `Post "https://gotify.lan:80/...": refused`,
		`Post "https://user:SECRET@ntfy.sh/topic": refused`:          `Post "https://ntfy.sh/...": refused`,
		`Post "https://hooks.example/SECRET/SECRET": refused`:        `Post "https://hooks.example/...": refused`,
		`Post "https://host.example?key=SECRET": refused`:            `Post "https://host.example/...": refused`,
		`no address here`: `no address here`,
	} {
		got := redactURLs(in)
		assert.NotContains(t, got, "SECRET")
		assert.Equal(t, want, got)
	}
}
