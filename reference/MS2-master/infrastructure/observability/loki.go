package observability

import (
	"fmt"
	"time"

	"github.com/afiskon/promtail-client/promtail"
)

// LokiWriter implements io.Writer to send logs to Loki.
type LokiWriter struct {
	client promtail.Client
}

// NewLokiWriter creates a new LokiWriter.
// url: "http://localhost:3100/loki/api/v1/push"
func NewLokiWriter(sendUrl string) (*LokiWriter, error) {
	// Configure Promtail client
	conf := promtail.ClientConfig{
		PushURL:            sendUrl,
		Labels:             "{source=\"ms2-f1\", job=\"ms2\"}",
		BatchWait:          1 * time.Second,
		BatchEntriesNumber: 1000,
		SendLevel:          promtail.INFO,
		PrintLevel:         promtail.DEBUG,
	}

	client, err := promtail.NewClientProto(conf)
	if err != nil {
		return nil, fmt.Errorf("failed to create loki client: %w", err)
	}

	return &LokiWriter{
		client: client,
	}, nil
}

func (w *LokiWriter) Write(p []byte) (n int, err error) {
	// Send log as info level for now.
	// In a real implementation with zerolog, we might want to parse the level.
	// But zerolog writes JSON, so we send the whole JSON string as the log line.
	w.client.Infof("%s", string(p))
	return len(p), nil
}

func (w *LokiWriter) Close() {
	w.client.Shutdown()
}


