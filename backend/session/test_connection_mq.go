package session

// Connectivity probes for the message-queue connection types. Mirrors the
// probe contract of test_connection.go: success returns a short human
// description, failure returns a readable error that never echoes secrets.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

func probeKafka(config ConnectionConfig) (string, error) {
	opts, err := kafkaClientOptions(config)
	if err != nil {
		return "", err
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return "", fmt.Errorf("kafka client: %w", err)
	}
	defer cl.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := cl.Ping(ctx); err != nil {
		return "", fmt.Errorf("kafka ping: %w", err)
	}
	meta, err := kadm.NewClient(cl).BrokerMetadata(ctx)
	if err != nil {
		return fmt.Sprintf("kafka: connected to %s", probeKafkaBrokers(config)), nil
	}
	return fmt.Sprintf("kafka: connected to %s (%d brokers)", probeKafkaBrokers(config), len(meta.Brokers)), nil
}

func probeKafkaBrokers(config ConnectionConfig) string {
	brokers := kafkaBrokersFromConfig(config)
	if len(brokers) == 0 {
		return fmt.Sprintf("%s:%d", config.Host, config.Port)
	}
	return brokers[0]
}

func probePulsar(config ConnectionConfig) (string, error) {
	base, err := pulsarAdminBaseURL(config)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/admin/v2/clusters", nil)
	if err != nil {
		return "", fmt.Errorf("pulsar request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if config.PulsarToken != "" {
		req.Header.Set("Authorization", "Bearer "+config.PulsarToken)
	}

	resp, err := pulsarAdminClient(config.PulsarSkipVerify, config.PulsarToken).Do(req)
	if err != nil {
		return "", fmt.Errorf("pulsar admin: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", fmt.Errorf("pulsar admin: authentication failed (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		reason := strings.TrimSpace(string(body))
		var errBody struct {
			Reason string `json:"reason"`
		}
		if json.Unmarshal(body, &errBody) == nil && errBody.Reason != "" {
			reason = errBody.Reason
		}
		return "", fmt.Errorf("pulsar admin: %s (HTTP %d)", reason, resp.StatusCode)
	}
	var clusters []string
	if err := json.Unmarshal(body, &clusters); err != nil {
		return "", fmt.Errorf("pulsar admin: decode response: %w", err)
	}
	return fmt.Sprintf("pulsar: connected to %s (%d clusters)", base, len(clusters)), nil
}
