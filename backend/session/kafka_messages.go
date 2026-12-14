package session

// Kafka message browsing + producing. The browser uses short-lived consumer
// clients built from the same bootstrap/auth options as the session client,
// so a browse never disturbs the long-lived client's consumer state.

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
	"github.com/twmb/franz-go/pkg/kgo"
)

func base64Of(b []byte) string {
	if b == nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b)
}

func mustBase64Decode(s string) []byte {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil
	}
	return b
}

func mustBase64DecodeErr(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

// KafkaHeader is one record header; Value travels base64-encoded.
type KafkaHeader struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// KafkaProduceResult reports where the produced record landed.
type KafkaProduceResult struct {
	Partition int32 `json:"partition"`
	Offset    int64 `json:"offset"`
}

// KafkaMessageView is one browsed message; Key/Value travel base64-encoded
// so the frontend can render text / base64 / hex views losslessly.
type KafkaMessageView struct {
	Partition int32         `json:"partition"`
	Offset    int64         `json:"offset"`
	Timestamp int64         `json:"timestamp"` // broker timestamp, milliseconds
	Key       string        `json:"key"`       // base64
	Value     string        `json:"value"`     // base64
	Headers   []KafkaHeader `json:"headers"`
}

func ensureClient(s *KafkaSession) (*kgo.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cl == nil || s.closed {
		return nil, fmt.Errorf("kafka session is not connected")
	}
	return s.cl, nil
}

// kafkaMessageFilter compiles a CEL expression over a `record` variable
// (partition/offset/timestamp/key/value/headers) — the same language the
// reference web UIs settled on. nil return means "no filter".
func kafkaMessageFilter(expr string) (cel.Program, error) {
	if strings.TrimSpace(expr) == "" {
		return nil, nil
	}
	env, err := cel.NewEnv(cel.Variable("record", cel.DynType))
	if err != nil {
		return nil, fmt.Errorf("cel env: %w", err)
	}
	ast, issues := env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		return nil, fmt.Errorf("cel compile: %w", issues.Err())
	}
	prg, err := env.Program(ast)
	if err != nil {
		return nil, fmt.Errorf("cel program: %w", err)
	}
	return prg, nil
}

func kafkaRecordString(b []byte) string {
	if b == nil {
		return ""
	}
	return string(b)
}

// kafkaHeadersToMap flattens headers for CEL (duplicate keys: last wins).
func kafkaHeadersToMap(headers []KafkaHeader) map[string]string {
	m := make(map[string]string, len(headers))
	for _, h := range headers {
		m[h.Key] = h.Value
	}
	return m
}

// kafkaEvalFilter evaluates the compiled program for one record. A non-true
// result (false, non-bool, error) drops the record.
func kafkaEvalFilter(prg cel.Program, rec KafkaMessageView) bool {
	if prg == nil {
		return true
	}
	out, _, err := prg.Eval(map[string]any{
		"record": map[string]any{
			"partition": int64(rec.Partition),
			"offset":    rec.Offset,
			"timestamp": rec.Timestamp,
			"key":       kafkaRecordString(mustBase64Decode(rec.Key)),
			"value":     kafkaRecordString(mustBase64Decode(rec.Value)),
			"headers":   kafkaHeadersToMap(rec.Headers),
		},
	})
	if err != nil || out == nil {
		return false
	}
	v, ok := out.Value().(bool)
	return ok && v
}

// FetchMessages browses up to limit messages of a topic. mode selects the
// start position: "latest" (the last limit messages), "earliest", "offset"
// (every selected partition from the given offset), "timestamp" (first
// record after the given millisecond timestamp). partitions empty = all.
func (s *KafkaSession) FetchMessages(topic string, partitions []int32, mode string, offset int64, timestampMs int64, limit int, filter string) ([]KafkaMessageView, error) {
	admin, err := s.ensureAdmin()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 5000 {
		limit = 100
	}
	prg, err := kafkaMessageFilter(filter)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Resolve the partition set (empty = every partition of the topic).
	if len(partitions) == 0 {
		details, err := admin.ListTopicsWithInternal(ctx, topic)
		if err != nil {
			return nil, fmt.Errorf("kafka topic metadata: %w", err)
		}
		d, ok := details[topic]
		if !ok || d.Err != nil {
			return nil, fmt.Errorf("kafka topic %s not found", topic)
		}
		for _, p := range d.Partitions {
			partitions = append(partitions, p.Partition)
		}
		sort.Slice(partitions, func(i, j int) bool { return partitions[i] < partitions[j] })
	}
	if len(partitions) == 0 {
		return []KafkaMessageView{}, nil
	}

	// Resolve start offsets per partition for the requested mode.
	starts := make(map[int32]int64, len(partitions))
	switch mode {
	case "latest":
		ends, err := admin.ListEndOffsets(ctx, topic)
		if err != nil {
			return nil, fmt.Errorf("kafka end offsets: %w", err)
		}
		for _, p := range partitions {
			start := int64(0)
			if resp, ok := ends[topic][p]; ok && resp.Err == nil && resp.Offset > 0 {
				start = resp.Offset - int64(limit)
				if start < 0 {
					start = 0
				}
			}
			starts[p] = start
		}
	case "earliest":
		offs, err := admin.ListStartOffsets(ctx, topic)
		if err != nil {
			return nil, fmt.Errorf("kafka start offsets: %w", err)
		}
		for _, p := range partitions {
			start := int64(0)
			if resp, ok := offs[topic][p]; ok && resp.Err == nil {
				start = resp.Offset
			}
			starts[p] = start
		}
	case "offset":
		for _, p := range partitions {
			starts[p] = offset
		}
	case "timestamp":
		offs, err := admin.ListOffsetsAfterMilli(ctx, timestampMs, topic)
		if err != nil {
			return nil, fmt.Errorf("kafka offsets after timestamp: %w", err)
		}
		ends, _ := admin.ListEndOffsets(ctx, topic)
		for _, p := range partitions {
			start := int64(0)
			if resp, ok := offs[topic][p]; ok && resp.Err == nil && resp.Offset >= 0 {
				start = resp.Offset
			} else if resp, ok := ends[topic][p]; ok && resp.Err == nil {
				// No record past the timestamp: nothing to show for this
				// partition unless the end offset is 0 (empty partition).
				start = resp.Offset
			}
			starts[p] = start
		}
	default:
		return nil, fmt.Errorf("kafka: unknown browse mode %q", mode)
	}

	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()
	opts, err := kafkaClientOptions(cfg)
	if err != nil {
		return nil, err
	}
	assign := make(map[string]map[int32]kgo.Offset, 1)
	pset := make(map[int32]kgo.Offset, len(partitions))
	for _, p := range partitions {
		pset[p] = kgo.NewOffset().At(starts[p])
	}
	assign[topic] = pset
	// No ConsumerGroup is given, so there is nothing to autocommit — and
	// franz-go rejects ANY autocommit option (DisableAutoCommit included)
	// without a group: "invalid autocommit options specified when a group
	// was not specified".
	opts = append(opts, kgo.ConsumePartitions(assign))

	fetchCl, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka browse client: %w", err)
	}
	defer fetchCl.Close()

	out := make([]KafkaMessageView, 0, limit)
	deadline := time.Now().Add(15 * time.Second)
	for len(out) < limit && time.Now().Before(deadline) {
		pollCtx, pollCancel := context.WithTimeout(context.Background(), 2*time.Second)
		fetches := fetchCl.PollRecords(pollCtx, limit-len(out))
		pollCancel()
		recs := fetches.Records()
		if len(recs) == 0 {
			if len(out) > 0 {
				break // caught up on every partition
			}
			continue // keep waiting for the first page within the deadline
		}
		for _, rec := range recs {
			if rec.Topic != topic {
				continue
			}
			headers := make([]KafkaHeader, 0, len(rec.Headers))
			for _, h := range rec.Headers {
				headers = append(headers, KafkaHeader{Key: h.Key, Value: base64Of(h.Value)})
			}
			view := KafkaMessageView{
				Partition: rec.Partition,
				Offset:    rec.Offset,
				Timestamp: rec.Timestamp.UnixMilli(),
				Key:       base64Of(rec.Key),
				Value:     base64Of(rec.Value),
				Headers:   headers,
			}
			if kafkaEvalFilter(prg, view) {
				out = append(out, view)
				if len(out) >= limit {
					break
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Partition != out[j].Partition {
			return out[i].Partition < out[j].Partition
		}
		return out[i].Offset < out[j].Offset
	})
	return out, nil
}

// ProduceMessage sends one record. partition < 0 lets the client pick the
// partition (key hash or sticky); the resolved partition/offset come back.
func (s *KafkaSession) ProduceMessage(topic string, partition int32, key, value []byte, headers []KafkaHeader) (int32, int64, error) {
	cl, err := ensureClient(s)
	if err != nil {
		return 0, 0, err
	}
	rec := &kgo.Record{Topic: topic, Key: key, Value: value}
	if partition >= 0 {
		rec.Partition = partition
	}
	for _, h := range headers {
		hv, err := mustBase64DecodeErr(h.Value)
		if err != nil {
			return 0, 0, fmt.Errorf("kafka header %s: %w", h.Key, err)
		}
		rec.Headers = append(rec.Headers, kgo.RecordHeader{Key: h.Key, Value: hv})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	cl.Produce(ctx, rec, func(r *kgo.Record, perr error) {
		done <- perr
	})
	if err := <-done; err != nil {
		return rec.Partition, rec.Offset, fmt.Errorf("kafka produce: %w", err)
	}
	return rec.Partition, rec.Offset, nil
}
