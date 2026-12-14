package session

// Pulsar message browse + producing over the binary data plane
// (pulsar-client-go). Browsing uses a Reader — it never acknowledges, so no
// subscription cursor moves and consumers are unaffected. Both the reader
// and the producer are short-lived per request: the session keeps no
// long-lived data-plane client.

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"

	"github.com/ys-ll/uniterm/backend/log"
)

// PulsarMessageView is one browsed message; Payload travels base64-encoded.
type PulsarMessageView struct {
	Key         string            `json:"key,omitempty"`
	Payload     string            `json:"payload"` // base64
	Properties  map[string]string `json:"properties,omitempty"`
	PublishTime int64             `json:"publishTime"` // milliseconds
	EventTime   int64             `json:"eventTime,omitempty"`
	Partition   int32             `json:"partition"`
}

// PulsarProduceResult reports the produced message's id.
type PulsarProduceResult struct {
	MessageID string `json:"messageId"`
}

// pulsarFullTopicURL builds the fully-qualified topic URL for the data
// plane: persistent://tenant/ns/topic[-partition-N]. The local name may
// arrive with a scheme/rest prefix from earlier REST responses, so it is
// normalized first.
func pulsarFullTopicURL(tenant, ns, topic string, persistent bool, partition int32) string {
	local := pulsarLocalName(topic)
	domain := "persistent"
	if !persistent {
		domain = "non-persistent"
	}
	if partition >= 0 {
		local = fmt.Sprintf("%s-partition-%d", local, partition)
	}
	return fmt.Sprintf("%s://%s/%s/%s", domain, tenant, ns, local)
}

// pulsarDataClient builds a short-lived pulsar-client-go client from the
// session's stored config. The binary service URL is REQUIRED here — the
// admin REST URL cannot carry the binary protocol.
func (s *PulsarSession) pulsarDataClient() (pulsar.Client, error) {
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()

	binaryURL := strings.TrimSpace(cfg.PulsarBinaryURL)
	if binaryURL == "" {
		if cfg.PulsarAdminURL != "" {
			if u, ok := strings.CutPrefix(strings.TrimSpace(cfg.PulsarAdminURL), "http://"); ok {
				binaryURL = "pulsar://" + strings.SplitN(u, ":", 2)[0] + ":6650"
			} else if u, ok := strings.CutPrefix(strings.TrimSpace(cfg.PulsarAdminURL), "https://"); ok {
				binaryURL = "pulsar+ssl://" + strings.SplitN(u, ":", 2)[0] + ":6650"
			}
		}
		if binaryURL == "" {
			return nil, fmt.Errorf("pulsar: binary service URL is required for message browse/send — fill it in the connection form")
		}
	}
	if !strings.Contains(binaryURL, "://") {
		binaryURL = "pulsar://" + binaryURL
	}

	opts := pulsar.ClientOptions{
		URL:               binaryURL,
		ConnectionTimeout: 10 * time.Second,
		OperationTimeout:  15 * time.Second,
	}
	if cfg.PulsarToken != "" {
		opts.Authentication = pulsar.NewAuthenticationToken(cfg.PulsarToken)
	}
	return pulsar.NewClient(opts)
}

// FetchMessages browses messages with a Reader (no cursor acknowledgement,
// consumers unaffected). partition >= 0 browses that one partition;
// partition < 0 browses EVERY partition of a partitioned topic — each
// partition is read on its own (up to limit messages), the results merge
// into one publish-time-ordered list capped at limit. mode "earliest" reads
// from the oldest retained message; "latest" tails for up to 3 seconds
// collecting newly published messages.
func (s *PulsarSession) FetchMessages(tenant, ns, topic string, persistent bool, partition int32, mode string, limit int) ([]PulsarMessageView, error) {
	if limit <= 0 || limit > 5000 {
		limit = 100
	}
	if partition >= 0 {
		return s.fetchOnePartition(tenant, ns, topic, persistent, partition, mode, limit)
	}
	return s.fetchAllPartitions(tenant, ns, topic, persistent, mode, limit)
}

// fetchOnePartition browses one partition; partition < 0 addresses the base
// topic itself (a non-partitioned topic).
func (s *PulsarSession) fetchOnePartition(tenant, ns, topic string, persistent bool, partition int32, mode string, limit int) ([]PulsarMessageView, error) {
	client, err := s.pulsarDataClient()
	if err != nil {
		return nil, err
	}
	defer client.Close()
	return readPartition(client, pulsarFullTopicURL(tenant, ns, topic, persistent, partition), partition, mode, limit)
}

// fetchAllPartitions browses every partition of a partitioned topic. The
// partition count comes from the admin metadata (the data plane has no
// listing); a partition that cannot be read degrades to absent rather than
// failing the whole browse — only a browse that fails on every partition is
// an error.
func (s *PulsarSession) fetchAllPartitions(tenant, ns, topic string, persistent bool, mode string, limit int) ([]PulsarMessageView, error) {
	domain := pulsarDomain(persistent)
	tns := fmt.Sprintf("%s/%s/%s", url.PathEscape(tenant), url.PathEscape(ns), url.PathEscape(pulsarLocalName(topic)))
	metaCtx, metaCancel := context.WithTimeout(context.Background(), 15*time.Second)
	var meta struct {
		Partitions int `json:"partitions"`
	}
	if err := s.getJSON(metaCtx, fmt.Sprintf("/admin/v2/%s/%s/partitions", domain, tns), &meta); err != nil {
		metaCancel()
		return nil, fmt.Errorf("pulsar: partition metadata: %w", err)
	}
	metaCancel()
	single := meta.Partitions <= 0 // not partitioned: the base topic is the only "partition"
	count := meta.Partitions
	if single {
		count = 1
	}
	if count > 256 {
		count = 256
	}
	local := pulsarLocalName(topic)

	client, err := s.pulsarDataClient()
	if err != nil {
		return nil, err
	}
	defer client.Close()

	results := make([][]PulsarMessageView, count)
	errs := make([]error, count)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			full, tag := partitionTarget(tenant, ns, local, persistent, idx, single)
			msgs, err := readPartition(client, full, tag, mode, limit)
			if err != nil {
				errs[idx] = err
			} else {
				results[idx] = msgs
			}
		}(i)
	}
	wg.Wait()

	failed, first := 0, error(nil)
	for _, err := range errs {
		if err == nil {
			continue
		}
		failed++
		if first == nil {
			first = err
		}
	}
	if failed == count {
		return nil, first
	}
	if failed > 0 {
		log.Writef("[PulsarSession] browse all partitions %s/%s/%s: %d/%d partitions failed (%v)", tenant, ns, local, failed, count, first)
	}
	return mergePartitionFetch(results, limit), nil
}

// partitionTarget resolves the data-plane URL and the row tag of one
// partition; a topic without partitions browses its base URL as partition 0.
func partitionTarget(tenant, ns, local string, persistent bool, idx int, single bool) (string, int32) {
	if single {
		return pulsarFullTopicURL(tenant, ns, local, persistent, -1), 0
	}
	return pulsarFullTopicURL(tenant, ns, local, persistent, int32(idx)), int32(idx)
}

// readPartition browses one topic URL with a short-lived Reader on the given
// client; rows carry the given partition tag.
func readPartition(client pulsar.Client, full string, partition int32, mode string, limit int) ([]PulsarMessageView, error) {
	ropts := pulsar.ReaderOptions{
		Topic:                   full,
		StartMessageIDInclusive: true,
	}
	if mode == "latest" {
		ropts.StartMessageID = pulsar.LatestMessageID()
		ropts.StartMessageIDInclusive = false
	} else {
		ropts.StartMessageID = pulsar.EarliestMessageID()
	}
	reader, err := client.CreateReader(ropts)
	if err != nil {
		return nil, fmt.Errorf("pulsar reader: %w", err)
	}
	defer reader.Close()

	out := make([]PulsarMessageView, 0, limit)
	wait := 5 * time.Second
	if mode == "latest" {
		wait = 3 * time.Second
	}
	deadline := time.Now().Add(wait)
	for len(out) < limit {
		readCtx, readCancel := context.WithDeadline(context.Background(), deadline)
		msg, err := reader.Next(readCtx)
		readCancel()
		if err != nil {
			if ctxErr(readCtx) || strings.Contains(err.Error(), "context deadline exceeded") {
				break // collected whatever arrived within the window
			}
			return nil, fmt.Errorf("pulsar read: %w", err)
		}
		eventTime := int64(0)
		if et := msg.EventTime(); !et.IsZero() {
			eventTime = et.UnixMilli()
		}
		out = append(out, PulsarMessageView{
			Key:         msg.Key(),
			Payload:     base64.StdEncoding.EncodeToString(msg.Payload()),
			Properties:  msg.Properties(),
			PublishTime: msg.PublishTime().UnixMilli(),
			EventTime:   eventTime,
			Partition:   partition,
		})
		if mode != "latest" && !reader.HasNext() {
			break
		}
		if mode == "latest" && time.Now().After(deadline) {
			break
		}
	}
	return out, nil
}

// mergePartitionFetch flattens per-partition results into one list ordered
// by publish time (stable, so each partition keeps its own order among equal
// timestamps) capped at limit.
func mergePartitionFetch(parts [][]PulsarMessageView, limit int) []PulsarMessageView {
	total := 0
	for _, p := range parts {
		total += len(p)
	}
	out := make([]PulsarMessageView, 0, total)
	for _, p := range parts {
		out = append(out, p...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].PublishTime < out[j].PublishTime })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func ctxErr(ctx context.Context) bool {
	return ctx != nil && ctx.Err() != nil
}

// ProduceMessage sends one message. For partitioned topics partition < 0
// lets the client route (key hash / round robin); partition >= 0 pins the
// partition. Payload travels base64-encoded.
func (s *PulsarSession) ProduceMessage(tenant, ns, topic string, persistent bool, partition int32, payload []byte, key string, properties map[string]string) (*PulsarProduceResult, error) {
	full := pulsarFullTopicURL(tenant, ns, topic, persistent, partition)
	client, err := s.pulsarDataClient()
	if err != nil {
		return nil, err
	}
	defer client.Close()

	producer, err := client.CreateProducer(pulsar.ProducerOptions{Topic: full})
	if err != nil {
		return nil, fmt.Errorf("pulsar producer: %w", err)
	}
	defer producer.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	msgID, err := producer.Send(ctx, &pulsar.ProducerMessage{
		Payload:    payload,
		Key:        key,
		Properties: properties,
	})
	if err != nil {
		return nil, fmt.Errorf("pulsar send: %w", err)
	}
	return &PulsarProduceResult{MessageID: msgID.String()}, nil
}
