package session

// Pulsar management operations over the Admin REST API: subscription backlog
// operations (skip / expire / clear / reset / unsubscribe / peek), topic
// unload, namespace bundles (unload / split / clear backlog), tenant and
// namespace administration, topic authorization and deletion, resource
// creation (tenant / namespace / topic / subscription) and the namespace
// policies form. Every write goes straight to the broker; the UI owns the
// confirmation step.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ys-ll/uniterm/backend/log"
)

// pulsarHTTPError is a failed admin call. Status lets callers branch on the
// broker's answer (peek stops on 404).
type pulsarHTTPError struct {
	Method string
	Path   string
	Status int
	Reason string
}

func (e *pulsarHTTPError) Error() string {
	return fmt.Sprintf("pulsar admin %s: %s (HTTP %d)", e.Path, e.Reason, e.Status)
}

func pulsarStatus(err error) int {
	var he *pulsarHTTPError
	if errors.As(err, &he) {
		return he.Status
	}
	return 0
}

// pulsarReason extracts the broker's failure text: {"reason": "..."} when
// present, otherwise a trimmed prefix of the raw body.
func pulsarReason(body []byte) string {
	var errBody struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(body, &errBody) == nil && errBody.Reason != "" {
		return errBody.Reason
	}
	reason := strings.TrimSpace(string(body))
	if len(reason) > 400 {
		reason = reason[:400]
	}
	return reason
}

// doRaw issues an authenticated admin request and returns the raw response.
// Non-2xx answers come back as a *pulsarHTTPError.
func (s *PulsarSession) doRaw(ctx context.Context, method, path string, body []byte) (int, http.Header, []byte, error) {
	s.mu.Lock()
	client := s.httpClient
	base := s.adminURL
	token := s.token
	s.mu.Unlock()
	if client == nil {
		return 0, nil, nil, fmt.Errorf("pulsar session is not connected")
	}

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("pulsar request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("pulsar admin: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return resp.StatusCode, resp.Header, nil, fmt.Errorf("pulsar admin: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		he := &pulsarHTTPError{Method: method, Path: path, Status: resp.StatusCode, Reason: pulsarReason(data)}
		log.Writef("[PulsarSession] %s %s failed: %s (HTTP %d)", method, path, he.Reason, resp.StatusCode)
		return resp.StatusCode, resp.Header, data, he
	}
	return resp.StatusCode, resp.Header, data, nil
}

// doJSON issues an authenticated admin request with an optional JSON body and
// decodes a 2xx JSON response into out (a nil out ignores the body).
func (s *PulsarSession) doJSON(ctx context.Context, method, path string, body any, out any) error {
	var raw []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("pulsar request: %w", err)
		}
		raw = b
	}
	_, _, data, err := s.doRaw(ctx, method, path, raw)
	if err != nil {
		return err
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("pulsar admin %s: decode response: %w", path, err)
	}
	return nil
}

// pulsarTopicPath builds the admin path of a topic from its LOCAL name — a
// partition child ("topic-partition-N") for partition-level operations.
func pulsarTopicPath(domain, tenant, ns, topic string) string {
	return fmt.Sprintf("/admin/v2/%s/%s/%s/%s", domain, url.PathEscape(tenant), url.PathEscape(ns), url.PathEscape(topic))
}

func pulsarSubscriptionPath(domain, tenant, ns, topic, sub string) string {
	return pulsarTopicPath(domain, tenant, ns, topic) + "/subscription/" + url.PathEscape(sub)
}

// validateResourceName rejects names that cannot address a Pulsar resource.
func validateResourceName(kind, name string) error {
	if name == "" {
		return fmt.Errorf("pulsar: %s name is required", kind)
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
		default:
			return fmt.Errorf("pulsar: invalid %s name %q (letters, digits, '-', '_' and '.' only)", kind, name)
		}
	}
	return nil
}

// ---------- subscription backlog operations ----------

// SubscriptionSkip advances a subscription's cursor by num messages on one
// topic (a partition child for partitioned topics), dropping them.
func (s *PulsarSession) SubscriptionSkip(domain, tenant, ns, topic, sub string, num int) error {
	if num <= 0 {
		return fmt.Errorf("pulsar: messages to skip must be a positive number")
	}
	p := pulsarSubscriptionPath(domain, tenant, ns, topic, sub) + "/skip/" + strconv.Itoa(num)
	return s.doJSON(context.Background(), http.MethodPost, p, nil, nil)
}

// SubscriptionClearBacklog drops the whole backlog of a subscription on one
// topic.
func (s *PulsarSession) SubscriptionClearBacklog(domain, tenant, ns, topic, sub string) error {
	p := pulsarSubscriptionPath(domain, tenant, ns, topic, sub) + "/skip_all"
	return s.doJSON(context.Background(), http.MethodPost, p, nil, nil)
}

// SubscriptionExpire drops the messages a subscription has not acknowledged
// for at least the given number of minutes (per the namespace TTL rules).
func (s *PulsarSession) SubscriptionExpire(domain, tenant, ns, topic, sub string, minutes int) error {
	if minutes <= 0 {
		return fmt.Errorf("pulsar: expire time must be a positive number of minutes")
	}
	p := pulsarSubscriptionPath(domain, tenant, ns, topic, sub) + "/expireMessages/" + strconv.Itoa(minutes*60)
	return s.doJSON(context.Background(), http.MethodPost, p, nil, nil)
}

// SubscriptionUnsubscribe deletes a subscription on one topic.
func (s *PulsarSession) SubscriptionUnsubscribe(domain, tenant, ns, topic, sub string) error {
	p := pulsarSubscriptionPath(domain, tenant, ns, topic, sub)
	return s.doJSON(context.Background(), http.MethodDelete, p, nil, nil)
}

// SubscriptionResetCursorByTime rewinds a subscription's cursor to the first
// message published at or after the given timestamp (milliseconds).
func (s *PulsarSession) SubscriptionResetCursorByTime(domain, tenant, ns, topic, sub string, timestampMs int64) error {
	p := pulsarSubscriptionPath(domain, tenant, ns, topic, sub) + "/resetcursor/" + strconv.FormatInt(timestampMs, 10)
	return s.doJSON(context.Background(), http.MethodPost, p, nil, nil)
}

// SubscriptionResetCursorByPosition rewinds a subscription's cursor to a
// ledger:entry position.
func (s *PulsarSession) SubscriptionResetCursorByPosition(domain, tenant, ns, topic, sub string, ledgerID, entryID int64) error {
	if ledgerID < 0 || entryID < 0 {
		return fmt.Errorf("pulsar: ledger id and entry id must not be negative")
	}
	p := pulsarSubscriptionPath(domain, tenant, ns, topic, sub) + "/resetcursor"
	return s.doJSON(context.Background(), http.MethodPost, p, map[string]int64{"ledgerId": ledgerID, "entryId": entryID}, nil)
}

// SubscriptionCreate creates a subscription on a topic, positioned at the
// latest message (the default) or at the earliest one. On a partitioned
// topic the broker fans it out to every partition.
func (s *PulsarSession) SubscriptionCreate(domain, tenant, ns, topic, sub string, fromLatest bool) error {
	// MessageId.latest is (Long.MAX_VALUE, Long.MAX_VALUE); earliest is (-1, -1).
	ledgerID, entryID := int64(-1), int64(-1)
	if fromLatest {
		ledgerID, entryID = math.MaxInt64, math.MaxInt64
	}
	p := pulsarSubscriptionPath(domain, tenant, ns, topic, sub)
	return s.doJSON(context.Background(), http.MethodPut, p, map[string]int64{"ledgerId": ledgerID, "entryId": entryID}, nil)
}

// PulsarPartitionPeek is one partition's share of a whole-subscription
// inspect: the entries at the head of the backlog on that partition.
type PulsarPartitionPeek struct {
	Partition int                   `json:"partition"`
	Messages  []PulsarPeekedMessage `json:"messages"`
}

// SubscriptionPeekTopic inspects a subscription across every partition of a
// partitioned topic. The broker refuses to peek a partitioned topic as a
// whole, so each partition's backlog head is read on its own; the result
// comes back in partition order. A partition that cannot be read is left
// empty, and only a read that fails on every partition is an error.
func (s *PulsarSession) SubscriptionPeekTopic(domain, tenant, ns, topic, sub string, partitions, count int) ([]PulsarPartitionPeek, error) {
	if partitions <= 0 || partitions > 1024 {
		return nil, fmt.Errorf("pulsar: partitions must be between 1 and 1024")
	}
	out := make([]PulsarPartitionPeek, partitions)
	failed := make([]error, partitions)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := 0; i < partitions; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			name := fmt.Sprintf("%s-partition-%d", topic, idx)
			msgs, err := s.SubscriptionPeek(domain, tenant, ns, name, sub, count)
			if err != nil {
				failed[idx] = err
				return
			}
			out[idx] = PulsarPartitionPeek{Partition: idx, Messages: msgs}
		}(i)
	}
	wg.Wait()

	failures := 0
	var first error
	for i, err := range failed {
		if err == nil {
			continue
		}
		failures++
		if first == nil {
			first = err
		}
		out[i] = PulsarPartitionPeek{Partition: i, Messages: []PulsarPeekedMessage{}}
	}
	if failures == partitions {
		return nil, first
	}
	return out, nil
}

// UnloadTopic closes a topic (or one partition of it) on its serving broker,
// so the next lookup reassigns it.
func (s *PulsarSession) UnloadTopic(domain, tenant, ns, topic string) error {
	return s.doJSON(context.Background(), http.MethodPut, pulsarTopicPath(domain, tenant, ns, topic)+"/unload", nil, nil)
}

// ---------- inspect (peek) ----------

// PulsarPeekedMessage is one backlog entry read by INSPECT.
type PulsarPeekedMessage struct {
	Position     int    `json:"position"`    // 1-based ordinal in the backlog
	MessageID    string `json:"messageId"`   // ledgerId:entryId
	Payload      string `json:"payload"`     // base64
	PublishTime  int64  `json:"publishTime"` // milliseconds
	EventTime    int64  `json:"eventTime,omitempty"`
	ProducerName string `json:"producerName,omitempty"`
	PartitionKey string `json:"partitionKey,omitempty"`
	SequenceID   string `json:"sequenceId,omitempty"`
	Compression  string `json:"compression,omitempty"`
	// BatchSize > 0 marks an entry that carries a batch of messages; its
	// payload is the batch envelope.
	BatchSize  int               `json:"batchSize,omitempty"`
	Properties map[string]string `json:"properties,omitempty"`
}

// SubscriptionPeek reads up to count entries from the head of a
// subscription's backlog without moving its cursor: GET .../position/{n}, n
// being the 1-based ordinal of the entry in the backlog. Each call returns
// one raw entry — the payload as the response body, its metadata in
// X-Pulsar-* headers. A 404 means the backlog is exhausted.
func (s *PulsarSession) SubscriptionPeek(domain, tenant, ns, topic, sub string, count int) ([]PulsarPeekedMessage, error) {
	if count <= 0 || count > 100 {
		count = 10
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	base := pulsarSubscriptionPath(domain, tenant, ns, topic, sub) + "/position/"
	read := func(pos string) (http.Header, []byte, error) {
		_, hdr, data, err := s.doRaw(ctx, http.MethodGet, base+pos, nil)
		return hdr, data, err
	}

	out := []PulsarPeekedMessage{}
	for i := 1; i <= count; i++ {
		hdr, data, err := read(strconv.Itoa(i))
		if err != nil && i == 1 && pulsarStatus(err) != http.StatusNotFound {
			// Older brokers address the head of the backlog by name.
			hdr, data, err = read("earliest")
			if err == nil {
				return append(out, peekedFromHeaders(i, hdr, data)), nil
			}
		}
		if err != nil {
			if pulsarStatus(err) == http.StatusNotFound || len(out) > 0 {
				return out, nil // backlog exhausted
			}
			return nil, err
		}
		out = append(out, peekedFromHeaders(i, hdr, data))
	}
	return out, nil
}

// peekedFromHeaders builds the view of one peeked entry from its
// X-Pulsar-* headers and raw payload.
func peekedFromHeaders(position int, hdr http.Header, data []byte) PulsarPeekedMessage {
	msg := PulsarPeekedMessage{
		Position:     position,
		MessageID:    hdr.Get("X-Pulsar-Message-ID"),
		Payload:      base64.StdEncoding.EncodeToString(data),
		PublishTime:  headerMillis(hdr.Get("X-Pulsar-publish-time")),
		EventTime:    headerMillis(hdr.Get("X-Pulsar-event-time")),
		ProducerName: hdr.Get("X-Pulsar-producer-name"),
		PartitionKey: hdr.Get("X-Pulsar-partition-key"),
		SequenceID:   hdr.Get("X-Pulsar-sequence-id"),
		Compression:  hdr.Get("X-Pulsar-compression"),
		Properties:   map[string]string{},
	}
	msg.BatchSize, _ = strconv.Atoi(hdr.Get("X-Pulsar-num-batch-message"))
	// Each property arrives as its own header holding a {"key","value"} JSON
	// object (older brokers send the JSON-encoded value alone).
	for _, raw := range hdr.Values("X-Pulsar-PROPERTY") {
		var kv struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if json.Unmarshal([]byte(raw), &kv) == nil && kv.Key != "" {
			msg.Properties[kv.Key] = kv.Value
			continue
		}
		var v string
		if json.Unmarshal([]byte(raw), &v) == nil {
			msg.Properties[raw] = v
		}
	}
	return msg
}

func headerMillis(raw string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// ---------- resource creation ----------

// CreateTenant registers a tenant with its admin roles and the clusters it
// may use.
func (s *PulsarSession) CreateTenant(name string, adminRoles, allowedClusters []string) error {
	if err := validateResourceName("tenant", name); err != nil {
		return err
	}
	return s.putTenant(http.MethodPut, name, adminRoles, allowedClusters)
}

// putTenant sends a tenant's whole configuration — the broker stores admin
// roles and allowed clusters as one TenantInfo, so there is no way to change
// one without resending the other.
func (s *PulsarSession) putTenant(method, name string, adminRoles, allowedClusters []string) error {
	if adminRoles == nil {
		adminRoles = []string{}
	}
	if allowedClusters == nil {
		allowedClusters = []string{}
	}
	return s.doJSON(context.Background(), method, "/admin/v2/tenants/"+url.PathEscape(name),
		map[string][]string{"adminRoles": adminRoles, "allowedClusters": allowedClusters}, nil)
}

// CreateNamespace creates a namespace under a tenant.
func (s *PulsarSession) CreateNamespace(tenant, ns string) error {
	if err := validateResourceName("namespace", ns); err != nil {
		return err
	}
	return s.doJSON(context.Background(), http.MethodPut,
		"/admin/v2/namespaces/"+url.PathEscape(tenant)+"/"+url.PathEscape(ns), nil, nil)
}

// CreateTopic creates a topic: a partitioned one with the given number of
// partitions, or a non-partitioned one when partitions is 0.
func (s *PulsarSession) CreateTopic(domain, tenant, ns, name string, partitions int) error {
	if err := validateResourceName("topic", name); err != nil {
		return err
	}
	if partitions < 0 || partitions > 10000 {
		return fmt.Errorf("pulsar: partitions must be between 0 and 10000")
	}
	if strings.Contains(name, "-partition-") {
		return fmt.Errorf("pulsar: topic name must not contain \"-partition-\"")
	}
	base := pulsarTopicPath(domain, tenant, ns, name)
	if partitions == 0 {
		return s.doJSON(context.Background(), http.MethodPut, base, map[string]string{}, nil)
	}
	// The admin client puts the partition count in the body of the
	// "partitions" resource.
	return s.doJSON(context.Background(), http.MethodPut, base+"/partitions?createLocalTopicOnly=false", partitions, nil)
}

// ---------- namespace policies ----------

// PulsarNamespacePolicies is the editable core subset of a namespace's
// policies (the namespace tab's policies form). Zero/empty means "not set"
// wherever the broker treats it as the default.
type PulsarNamespacePolicies struct {
	RetentionTimeMinutes        int      `json:"retentionTimeMinutes"`
	RetentionSizeMb             int      `json:"retentionSizeMb"`
	MessageTtlSeconds           int      `json:"messageTtlSeconds"`
	BacklogQuotaLimitBytes      int64    `json:"backlogQuotaLimitBytes"`
	BacklogQuotaPolicy          string   `json:"backlogQuotaPolicy"`
	Deduplication               bool     `json:"deduplication"`
	MaxProducersPerTopic        int      `json:"maxProducersPerTopic"`
	MaxConsumersPerTopic        int      `json:"maxConsumersPerTopic"`
	MaxConsumersPerSubscription int      `json:"maxConsumersPerSubscription"`
	DispatchMsgRate             int      `json:"dispatchMsgRate"`
	DispatchByteRate            int      `json:"dispatchByteRate"`
	DispatchPeriodSeconds       int      `json:"dispatchPeriodSeconds"`
	SchemaCompatibility         string   `json:"schemaCompatibility"`
	SchemaValidationEnforced    bool     `json:"schemaValidationEnforced"`
	ReplicationClusters         []string `json:"replicationClusters"`
	SubscriptionAuthMode        string   `json:"subscriptionAuthMode"`
}

// NamespacePolicies reads a namespace's policies and projects the core
// subset.
func (s *PulsarSession) NamespacePolicies(tenant, ns string) (*PulsarNamespacePolicies, error) {
	var raw struct {
		ReplicationClusters []string `json:"replication_clusters"`
		BacklogQuotaMap     map[string]struct {
			Limit  int64  `json:"limit"`
			Policy string `json:"policy"`
		} `json:"backlog_quota_map"`
		TopicDispatchRate *struct {
			DispatchThrottlingRateInMsg  int `json:"dispatchThrottlingRateInMsg"`
			DispatchThrottlingRateInByte int `json:"dispatchThrottlingRateInByte"`
			RatePeriodInSeconds          int `json:"ratePeriodInSeconds"`
		} `json:"topic_dispatch_rate"`
		MaxProducersPerTopic        int `json:"max_producers_per_topic"`
		MaxConsumersPerTopic        int `json:"max_consumers_per_topic"`
		MaxConsumersPerSubscription int `json:"max_consumers_per_subscription"`
		RetentionPolicies           []struct {
			RetentionTimeInMinutes int `json:"retentionTimeInMinutes"`
			RetentionSizeInMB      int `json:"retentionSizeInMB"`
		} `json:"retention_policies"`
		DeduplicationEnabled                  bool   `json:"deduplication_enabled"`
		MessageTTLInSeconds                   int    `json:"message_ttl_in_seconds"`
		SubscriptionAuthMode                  string `json:"subscription_auth_mode"`
		SchemaAutoUpdateCompatibilityStrategy string `json:"schema_auto_update_compatibility_strategy"`
		SchemaValidationEnforced              bool   `json:"schema_validation_enforced"`
	}
	if err := s.getJSON(context.Background(), "/admin/v2/namespaces/"+url.PathEscape(tenant)+"/"+url.PathEscape(ns), &raw); err != nil {
		return nil, err
	}

	p := &PulsarNamespacePolicies{
		BacklogQuotaPolicy:          "producer_exception",
		DispatchPeriodSeconds:       1,
		SchemaCompatibility:         raw.SchemaAutoUpdateCompatibilityStrategy,
		ReplicationClusters:         raw.ReplicationClusters,
		SubscriptionAuthMode:        raw.SubscriptionAuthMode,
		Deduplication:               raw.DeduplicationEnabled,
		MaxProducersPerTopic:        raw.MaxProducersPerTopic,
		MaxConsumersPerTopic:        raw.MaxConsumersPerTopic,
		MaxConsumersPerSubscription: raw.MaxConsumersPerSubscription,
		MessageTtlSeconds:           raw.MessageTTLInSeconds,
		SchemaValidationEnforced:    raw.SchemaValidationEnforced,
	}
	if p.ReplicationClusters == nil {
		p.ReplicationClusters = []string{}
	}
	if len(raw.RetentionPolicies) > 0 {
		p.RetentionTimeMinutes = raw.RetentionPolicies[0].RetentionTimeInMinutes
		p.RetentionSizeMb = raw.RetentionPolicies[0].RetentionSizeInMB
	}
	// destination_storage is the backlog quota in use nearly everywhere; any
	// other configured type is read when it is the only one.
	if q, ok := raw.BacklogQuotaMap["destination_storage"]; ok {
		p.BacklogQuotaLimitBytes, p.BacklogQuotaPolicy = q.Limit, q.Policy
	} else if len(raw.BacklogQuotaMap) == 1 {
		for _, q := range raw.BacklogQuotaMap {
			p.BacklogQuotaLimitBytes, p.BacklogQuotaPolicy = q.Limit, q.Policy
		}
	}
	if raw.TopicDispatchRate != nil {
		p.DispatchMsgRate = raw.TopicDispatchRate.DispatchThrottlingRateInMsg
		p.DispatchByteRate = raw.TopicDispatchRate.DispatchThrottlingRateInByte
		if raw.TopicDispatchRate.RatePeriodInSeconds > 0 {
			p.DispatchPeriodSeconds = raw.TopicDispatchRate.RatePeriodInSeconds
		}
	}
	if p.DispatchMsgRate == 0 {
		p.DispatchMsgRate = -1 // -1 is the broker's "not throttled"
	}
	if p.DispatchByteRate == 0 {
		p.DispatchByteRate = -1
	}
	return p, nil
}

// SetNamespacePolicy applies ONE policy of the namespace policies form. key
// names the policy; value is its JSON-encoded argument. The broker stores
// each policy under its own endpoint, so one field change is one request.
func (s *PulsarSession) SetNamespacePolicy(tenant, ns, key, value string) error {
	base := "/admin/v2/namespaces/" + url.PathEscape(tenant) + "/" + url.PathEscape(ns)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw := json.RawMessage(value)

	var err error
	switch key {
	case "retention":
		var v struct {
			RetentionTimeMinutes int `json:"retentionTimeMinutes"`
			RetentionSizeMb      int `json:"retentionSizeMb"`
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			break
		}
		if v.RetentionTimeMinutes < 0 || v.RetentionSizeMb < 0 {
			return fmt.Errorf("pulsar: retention values must not be negative")
		}
		return s.doJSON(ctx, http.MethodPost, base+"/retention",
			[]map[string]int{{"retentionTimeInMinutes": v.RetentionTimeMinutes, "retentionSizeInMB": v.RetentionSizeMb}}, nil)
	case "messageTtl":
		var seconds int
		if err = json.Unmarshal(raw, &seconds); err != nil {
			break
		}
		if seconds < 0 {
			return fmt.Errorf("pulsar: TTL must not be negative")
		}
		return s.doJSON(ctx, http.MethodPost, base+"/messageTTL", seconds, nil)
	case "backlogQuota":
		var v struct {
			LimitBytes int64  `json:"limitBytes"`
			Policy     string `json:"policy"`
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			break
		}
		if v.LimitBytes < 0 {
			return fmt.Errorf("pulsar: backlog quota limit must not be negative")
		}
		if v.LimitBytes == 0 {
			// A zero limit means "no quota": remove the policy.
			return s.doJSON(ctx, http.MethodDelete, base+"/backlogQuota?backlogQuotaType=destination_storage", nil, nil)
		}
		body := map[string]any{"limit": v.LimitBytes, "policy": v.Policy}
		err = s.doJSON(ctx, http.MethodPost, base+"/backlogQuota?backlogQuotaType=destination_storage", body, nil)
		if err != nil {
			// Older brokers take the quota type in the body instead.
			body["type"] = "destination_storage"
			err = s.doJSON(ctx, http.MethodPut, base+"/backlogQuota", body, nil)
		}
		return err
	case "deduplication", "schemaValidationEnforced":
		var enabled bool
		if err = json.Unmarshal(raw, &enabled); err != nil {
			break
		}
		return s.doJSON(ctx, http.MethodPost, base+"/"+key, enabled, nil)
	case "maxProducersPerTopic", "maxConsumersPerTopic", "maxConsumersPerSubscription":
		var n int
		if err = json.Unmarshal(raw, &n); err != nil {
			break
		}
		if n < 0 {
			return fmt.Errorf("pulsar: %s must not be negative", key)
		}
		return s.doJSON(ctx, http.MethodPost, base+"/"+key, n, nil)
	case "dispatchRate":
		var v struct {
			DispatchMsgRate       int `json:"dispatchMsgRate"`
			DispatchByteRate      int `json:"dispatchByteRate"`
			DispatchPeriodSeconds int `json:"dispatchPeriodSeconds"`
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			break
		}
		if v.DispatchMsgRate < -1 || v.DispatchByteRate < -1 || v.DispatchPeriodSeconds <= 0 {
			return fmt.Errorf("pulsar: dispatch rates must be -1 (off) or a positive number, period must be positive")
		}
		return s.doJSON(ctx, http.MethodPost, base+"/dispatchRate", map[string]int{
			"dispatchThrottlingRateInMsg":  v.DispatchMsgRate,
			"dispatchThrottlingRateInByte": v.DispatchByteRate,
			"ratePeriodInSeconds":          v.DispatchPeriodSeconds,
		}, nil)
	case "schemaCompatibility":
		var strategy string
		if err = json.Unmarshal(raw, &strategy); err != nil {
			break
		}
		return s.doJSON(ctx, http.MethodPut, base+"/schemaAutoUpdateCompatibilityStrategy", strategy, nil)
	case "subscriptionAuthMode":
		var mode string
		if err = json.Unmarshal(raw, &mode); err != nil {
			break
		}
		return s.doJSON(ctx, http.MethodPost, base+"/subscriptionAuthMode", mode, nil)
	case "replicationClusters":
		var clusters []string
		if err = json.Unmarshal(raw, &clusters); err != nil {
			break
		}
		if clusters == nil {
			clusters = []string{}
		}
		return s.doJSON(ctx, http.MethodPost, base+"/replication", clusters, nil)
	default:
		return fmt.Errorf("pulsar: unknown namespace policy %q", key)
	}
	return fmt.Errorf("pulsar: invalid value for policy %s: %w", key, err)
}

// ---------- topic authorization and deletion ----------

// TopicPermissions lists the roles allowed on a topic with their actions. The
// broker answers with the namespace-level roles merged with the topic's own.
func (s *PulsarSession) TopicPermissions(domain, tenant, ns, topic string) (map[string][]string, error) {
	var perms map[string][]string
	if err := s.getJSON(context.Background(), pulsarTopicPath(domain, tenant, ns, topic)+"/permissions", &perms); err != nil {
		return nil, err
	}
	if perms == nil {
		perms = map[string][]string{}
	}
	return perms, nil
}

var pulsarAuthActions = map[string]bool{"produce": true, "consume": true, "functions": true}

// GrantTopicPermission sets the actions a role is allowed on a topic,
// replacing its topic-level set (an empty set leaves the role listed with no
// access). On a partitioned topic the broker applies it to every partition.
func (s *PulsarSession) GrantTopicPermission(domain, tenant, ns, topic, role string, actions []string) error {
	if role == "" {
		return fmt.Errorf("pulsar: role is required")
	}
	for _, a := range actions {
		if !pulsarAuthActions[a] {
			return fmt.Errorf("pulsar: unknown permission action %q", a)
		}
	}
	if actions == nil {
		actions = []string{}
	}
	p := pulsarTopicPath(domain, tenant, ns, topic) + "/permissions/" + url.PathEscape(role)
	return s.doJSON(context.Background(), http.MethodPost, p, actions, nil)
}

// RevokeTopicPermission removes a role's topic-level permissions. A role
// that only has namespace-level permissions is refused by the broker.
func (s *PulsarSession) RevokeTopicPermission(domain, tenant, ns, topic, role string) error {
	if role == "" {
		return fmt.Errorf("pulsar: role is required")
	}
	p := pulsarTopicPath(domain, tenant, ns, topic) + "/permissions/" + url.PathEscape(role)
	return s.doJSON(context.Background(), http.MethodDelete, p, nil, nil)
}

// DeleteTopic removes a topic — a partitioned one together with all of its
// partitions. The broker refuses (412) while it has active producers or
// subscriptions.
func (s *PulsarSession) DeleteTopic(domain, tenant, ns, topic string, partitioned bool) error {
	p := pulsarTopicPath(domain, tenant, ns, topic)
	if partitioned {
		p += "/partitions"
	}
	return s.doJSON(context.Background(), http.MethodDelete, p, nil, nil)
}

// ---------- namespace bundles ----------

func pulsarNamespacePath(tenant, ns string) string {
	return "/admin/v2/namespaces/" + url.PathEscape(tenant) + "/" + url.PathEscape(ns)
}

var pulsarBundleName = regexp.MustCompile(`^[0-9A-Za-z]+_[0-9A-Za-z]+$`)

// validateBundleName accepts only a bundle range ("0x00000000_0x40000000"):
// it becomes a path segment.
func validateBundleName(bundle string) error {
	if !pulsarBundleName.MatchString(bundle) {
		return fmt.Errorf("pulsar: invalid bundle %q", bundle)
	}
	return nil
}

// NamespaceBundles lists a namespace's bundle ranges
// ("0x00000000_0x40000000"), the unit the unload / split / clear-backlog
// operations act on.
func (s *PulsarSession) NamespaceBundles(tenant, ns string) ([]string, error) {
	var data struct {
		Boundaries []string `json:"boundaries"`
		NumBundles int      `json:"numBundles"`
	}
	if err := s.getJSON(context.Background(), pulsarNamespacePath(tenant, ns)+"/bundles", &data); err != nil {
		return nil, err
	}
	return pulsarBundleRanges(data.Boundaries, data.NumBundles), nil
}

// pulsarBundleRanges pairs consecutive boundaries into ranges, bounded by the
// bundle count the broker reports.
func pulsarBundleRanges(boundaries []string, num int) []string {
	out := []string{}
	for i := 0; i+1 < len(boundaries); i++ {
		if num > 0 && len(out) >= num {
			break
		}
		out = append(out, boundaries[i]+"_"+boundaries[i+1])
	}
	return out
}

// NamespaceUnload closes every bundle of the namespace on the broker serving
// it, so the load manager reassigns them. Producers and consumers on its
// topics are disconnected.
func (s *PulsarSession) NamespaceUnload(tenant, ns string) error {
	return s.doJSON(context.Background(), http.MethodPut, pulsarNamespacePath(tenant, ns)+"/unload", nil, nil)
}

// NamespaceClearBacklog drops the backlog of every subscription on every
// topic of the namespace.
func (s *PulsarSession) NamespaceClearBacklog(tenant, ns string) error {
	return s.doJSON(context.Background(), http.MethodPost, pulsarNamespacePath(tenant, ns)+"/clearBacklog", nil, nil)
}

// NamespaceBundleUnload closes one bundle on its serving broker.
func (s *PulsarSession) NamespaceBundleUnload(tenant, ns, bundle string) error {
	if err := validateBundleName(bundle); err != nil {
		return err
	}
	return s.doJSON(context.Background(), http.MethodPut, pulsarNamespacePath(tenant, ns)+"/"+bundle+"/unload", nil, nil)
}

// NamespaceBundleSplit splits one bundle in two at a boundary the broker
// picks; the halves stay on their broker until unloaded (unload=false, as the
// reference admin UI does).
func (s *PulsarSession) NamespaceBundleSplit(tenant, ns, bundle string) error {
	if err := validateBundleName(bundle); err != nil {
		return err
	}
	return s.doJSON(context.Background(), http.MethodPut, pulsarNamespacePath(tenant, ns)+"/"+bundle+"/split?unload=false", nil, nil)
}

// NamespaceBundleClearBacklog drops the backlog of every subscription on the
// topics served by one bundle.
func (s *PulsarSession) NamespaceBundleClearBacklog(tenant, ns, bundle string) error {
	if err := validateBundleName(bundle); err != nil {
		return err
	}
	return s.doJSON(context.Background(), http.MethodPost, pulsarNamespacePath(tenant, ns)+"/"+bundle+"/clearBacklog", nil, nil)
}

// ---------- tenant and namespace administration ----------

// PulsarTenantInfo is a tenant's admin configuration.
type PulsarTenantInfo struct {
	AdminRoles      []string `json:"adminRoles"`
	AllowedClusters []string `json:"allowedClusters"`
}

// TenantInfo reads a tenant's admin roles and the clusters it may use.
func (s *PulsarSession) TenantInfo(tenant string) (*PulsarTenantInfo, error) {
	var info PulsarTenantInfo
	if err := s.getJSON(context.Background(), "/admin/v2/tenants/"+url.PathEscape(tenant), &info); err != nil {
		return nil, err
	}
	if info.AdminRoles == nil {
		info.AdminRoles = []string{}
	}
	if info.AllowedClusters == nil {
		info.AllowedClusters = []string{}
	}
	return &info, nil
}

// UpdateTenant replaces a tenant's admin roles and allowed clusters.
func (s *PulsarSession) UpdateTenant(name string, adminRoles, allowedClusters []string) error {
	if err := validateResourceName("tenant", name); err != nil {
		return err
	}
	if len(allowedClusters) == 0 {
		return fmt.Errorf("pulsar: a tenant needs at least one allowed cluster")
	}
	return s.putTenant(http.MethodPost, name, adminRoles, allowedClusters)
}

// DeleteTenant removes a tenant. The broker refuses (409) while it still has
// namespaces.
func (s *PulsarSession) DeleteTenant(name string) error {
	if err := validateResourceName("tenant", name); err != nil {
		return err
	}
	return s.doJSON(context.Background(), http.MethodDelete, "/admin/v2/tenants/"+url.PathEscape(name), nil, nil)
}

// DeleteNamespace removes a namespace. The broker refuses (412) while it
// still has topics.
func (s *PulsarSession) DeleteNamespace(tenant, ns string) error {
	if err := validateResourceName("namespace", ns); err != nil {
		return err
	}
	return s.doJSON(context.Background(), http.MethodDelete, pulsarNamespacePath(tenant, ns), nil, nil)
}
