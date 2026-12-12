package types

import log "github.com/sirupsen/logrus"

// Notifier is the interface that all notification services have in common
type Notifier interface {
	StartNotification()
	SendNotification(Report)
	AddLogHook()
	// SendEntries sends the given log entries, for a caller that decides
	// itself what is worth a notification and doesn't use the log hook.
	SendEntries([]*log.Entry)
	GetNames() []string
	GetURLs() []string
	Close()
}
