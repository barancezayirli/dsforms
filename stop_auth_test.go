package main

import (
	"errors"
	"testing"
)

// F7, decided 4: the upload of a backup and an agent's connection have no limit.
// A stranger's post to their addresses is neither, and has no more time than any
// other post.
func TestAStrangerHasNoMoreTimeWhereSomeHaveNoLimit(t *testing.T) {
	t.Parallel()
	p := installed(t, strict)
	p.last = []string{"MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true"}
	site := p.start(t)
	kind, body := asAlways(text("text", "never whole, and not asked for"))
	for _, path := range []string{"/admin/backups/import", "/mcp"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			// It is refused without being read; net/http reads the rest before it
			// answers on a kept connection.
			b := asks(t, site, path, kind, body)
			go trickles(b.conn, b.rest[:len(b.rest)/2])
			if err := b.waits(longest); errors.Is(err, errSilent) {
				t.Errorf("F7 a stranger's post to %s is waited for: %v", path, err)
			}
		})
	}
}
