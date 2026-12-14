package session

import (
	"context"
	"crypto/tls"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"
	"github.com/ys-ll/uniterm/backend/log"
)

// KafkaSession implements the Session interface for Kafka connections on top
// of franz-go. The kgo client owns the broker connections and re-dials
// internally, so "connected" means the seed metadata ping succeeded at
// Connect time; there is no long-lived interactive stream behind the panel.
type KafkaSession struct {
	baseSession

	mu    sync.Mutex
	cl    *kgo.Client
	admin *kadm.Client

	// cfg is the connection config captured at Connect time — the message
	// browser spins up short-lived consumer clients that need the same
	// bootstrap/auth options.
	cfg ConnectionConfig

	// endpoint is the seed broker list the session dialed (never the display
	// title, which may be a user-chosen connection name).
	endpoint string
	closed   bool
}

// NewKafkaSession creates a new KafkaSession with the given ID.
func NewKafkaSession(id string) *KafkaSession {
	return &KafkaSession{
		baseSession: baseSession{
			id:          id,
			sessionType: "kafka",
			status:      StatusDisconnected,
		},
	}
}

// kafkaBrokersFromConfig resolves the bootstrap list: the dedicated
// KafkaBrokers field wins, an empty value falls back to the shared Host:Port.
// Entries are split on commas and whitespace so "b1:9092, b2:9092" works.
func kafkaBrokersFromConfig(config ConnectionConfig) []string {
	raw := config.KafkaBrokers
	if raw == "" && config.Host != "" {
		if config.Port > 0 {
			raw = fmt.Sprintf("%s:%d", config.Host, config.Port)
		} else {
			raw = config.Host
		}
	}
	var brokers []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if part = strings.TrimSpace(part); part != "" {
			brokers = append(brokers, part)
		}
	}
	return brokers
}

// kafkaClientOptions builds the kgo options shared by the session, the probe
// and the phase-2 data plane: seed brokers, client id, optional SASL and TLS.
// Proxy egress is intentionally not wired: an SSH tunnel rewrites Host to the
// local forwarder, which covers the common "Kafka behind a jump host" case.
func kafkaClientOptions(config ConnectionConfig) ([]kgo.Opt, error) {
	brokers := kafkaBrokersFromConfig(config)
	if len(brokers) == 0 {
		return nil, fmt.Errorf("kafka: no bootstrap servers configured")
	}
	opts := []kgo.Opt{
		kgo.SeedBrokers(brokers...),
		kgo.ClientID("uniterm"),
	}
	switch strings.TrimSpace(config.KafkaMechanism) {
	case "PLAIN":
		opts = append(opts, kgo.SASL(plain.Auth{User: config.User, Pass: config.Password}.AsMechanism()))
	case "SCRAM-SHA-256":
		opts = append(opts, kgo.SASL(scram.Auth{User: config.User, Pass: config.Password}.AsSha256Mechanism()))
	case "SCRAM-SHA-512":
		opts = append(opts, kgo.SASL(scram.Auth{User: config.User, Pass: config.Password}.AsSha512Mechanism()))
	case "", "none":
		// no authentication
	default:
		return nil, fmt.Errorf("kafka: unsupported SASL mechanism %q", config.KafkaMechanism)
	}
	if config.KafkaUseSSL {
		opts = append(opts, kgo.DialTLSConfig(&tls.Config{InsecureSkipVerify: config.KafkaSkipVerify}))
	}
	return opts, nil
}

// Connect establishes the broker client and validates reachability with a
// metadata ping.
func (s *KafkaSession) Connect(config ConnectionConfig) error {
	log.Writef("[KafkaSession.Connect] id=%s", s.id)
	s.setStatus(StatusConnecting)

	opts, err := kafkaClientOptions(config)
	if err != nil {
		s.setStatus(StatusError)
		return err
	}
	if config.Name != "" {
		s.title = config.Name
	} else {
		s.title = fmt.Sprintf("kafka:%s", kafkaBrokersFromConfig(config)[0])
	}
	s.endpoint = strings.Join(kafkaBrokersFromConfig(config), ",")

	s.mu.Lock()
	s.cfg = config
	s.mu.Unlock()

	cl, err := kgo.NewClient(opts...)
	if err != nil {
		log.Writef("[KafkaSession.Connect] client init failed: %v", err)
		s.setStatus(StatusError)
		return fmt.Errorf("kafka client: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := cl.Ping(ctx); err != nil {
		log.Writef("[KafkaSession.Connect] ping failed: %v", err)
		cl.Close()
		s.setStatus(StatusError)
		return fmt.Errorf("kafka ping: %w", err)
	}

	s.mu.Lock()
	s.cl = cl
	s.admin = kadm.NewClient(cl)
	s.mu.Unlock()

	log.Writef("[KafkaSession.Connect] connected successfully")
	s.setStatus(StatusConnected)
	return nil
}

// Disconnect closes the client and every admin helper derived from it.
func (s *KafkaSession) Disconnect() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cl != nil {
		s.cl.Close()
	}
	s.admin = nil
	s.cl = nil
	s.closed = true
	s.setStatus(StatusDisconnected)
	return nil
}

func (s *KafkaSession) IsConnected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cl != nil && !s.closed
}

// Non-terminal panel kinds keep the Session interface no-ops (mirrors Redis).
func (s *KafkaSession) Write(data []byte) error { return nil }

func (s *KafkaSession) Resize(cols, rows int) error { return nil }

// ---------- admin data structures (serialized to the frontend) ----------

// KafkaLogDir is one log directory on a broker (DescribeLogDirs): its path,
// the topics/partitions it hosts and how much disk the log segments use.
type KafkaLogDir struct {
	Path        string `json:"path"`
	Error       string `json:"error,omitempty"`
	Topics      int    `json:"topics"`
	Partitions  int    `json:"partitions"`
	SizeBytes   int64  `json:"sizeBytes"`
	TotalBytes  int64  `json:"totalBytes"`  // volume size, -1 if unreported
	UsableBytes int64  `json:"usableBytes"` // volume free, -1 if unreported
}

// KafkaBrokerInfo describes one cluster broker with the per-broker replica
// statistics and log directories of the cluster overview.
type KafkaBrokerInfo struct {
	NodeID       int32         `json:"nodeId"`
	Host         string        `json:"host"`
	Port         int32         `json:"port"`
	Rack         string        `json:"rack,omitempty"`
	Leaders      int           `json:"leaders"`           // partitions this broker leads
	Replicas     int           `json:"replicas"`          // replica assignments hosted
	InSync       int           `json:"inSync"`            // hosted replicas currently in sync
	LeadersSkew  int           `json:"leadersSkew"`       // deviation from the cluster mean
	ReplicasSkew int           `json:"replicasSkew"`      // deviation from the cluster mean
	DiskUsage    int64         `json:"diskUsage"`         // sum of log-dir sizes, bytes
	LogDirs      []KafkaLogDir `json:"logDirs,omitempty"` // per-directory breakdown
}

// KafkaClusterInfo is the cluster overview payload (Brokers tab): brokers
// plus the partition-health cards (online / under-replicated / replicas).
type KafkaClusterInfo struct {
	ClusterID         string            `json:"clusterId"`
	ControllerID      int32             `json:"controllerId"`
	Brokers           []KafkaBrokerInfo `json:"brokers"`
	TopicCount        int               `json:"topicCount"`
	PartitionTotal    int               `json:"partitionTotal"`
	Online            int               `json:"online"`           // partitions fully in sync
	URP               int               `json:"urp"`              // under-replicated partitions
	InSyncReplicas    int               `json:"inSyncReplicas"`   // replicas currently in sync
	OutOfSyncReplicas int               `json:"outOfSyncReplicas"` // replicas behind their ISR
}

// KafkaPartitionInfo is one partition with its leader/replica layout and the
// start/end offsets resolved at read time.
type KafkaPartitionInfo struct {
	Partition    int32   `json:"partition"`
	Leader       int32   `json:"leader"`
	Replicas     []int32 `json:"replicas"`
	ISR          []int32 `json:"isr"`
	StartOffset  int64   `json:"startOffset"`
	EndOffset    int64   `json:"endOffset"`
	MessageCount int64   `json:"messageCount"`
}

// KafkaTopicSummary is a topic list row (left tree / search results).
type KafkaTopicSummary struct {
	Name              string `json:"name"`
	Partitions        int    `json:"partitions"`
	ReplicationFactor int32  `json:"replicationFactor"`
	Internal          bool   `json:"internal"`
}

// KafkaTopicInfo is the topic detail payload (topic tab).
type KafkaTopicInfo struct {
	KafkaTopicSummary
	PartitionsDetail []KafkaPartitionInfo `json:"partitionsDetail"`
	TotalMessages    int64                `json:"totalMessages"`
}

// KafkaGroupInfo is one consumer group with its lag summary (Consumers tab).
type KafkaGroupInfo struct {
	Group       string           `json:"group"`
	State       string           `json:"state"`
	GroupType   string           `json:"groupType,omitempty"`
	Members     int              `json:"members"`
	Topics      int              `json:"topics"` // distinct topics the group consumes
	TotalLag    int64            `json:"totalLag"`
	Coordinator int32            `json:"coordinator"`
	LagByTopic  map[string]int64 `json:"lagByTopic,omitempty"`
}

// KafkaConfigEntry is one dynamic/static topic config value (Settings tab).
type KafkaConfigEntry struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	IsDefault bool   `json:"isDefault"`
	Sensitive bool   `json:"sensitive"`
}

// ensureAdmin returns the admin client or an error when the session is closed.
func (s *KafkaSession) ensureAdmin() (*kadm.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.admin == nil || s.closed {
		return nil, fmt.Errorf("kafka session is not connected")
	}
	return s.admin, nil
}

// KafkaPartitionStats is the replica health of one topic's partitions,
// aggregated from metadata (mirrors the reference UI's partition cards).
type kafkaPartitionStats struct {
	// Partition totals across the cluster.
	Total    int
	Online   int // fully in-sync partitions
	URP      int // under-replicated partitions (ISR smaller than replicas)
	InSync   int // replicas currently in the ISR
	OutOfSyn int // replicas missing from the ISR
	// Per-broker counters (node id -> count).
	Leaders  map[int32]int
	Replicas map[int32]int
	InSyncB  map[int32]int
}

// kafkaAggregatePartitions walks topic metadata and accumulates replica
// health. Pure function: testable without a broker.
func kafkaAggregatePartitions(details kadm.TopicDetails) kafkaPartitionStats {
	st := kafkaPartitionStats{
		Leaders:  make(map[int32]int),
		Replicas: make(map[int32]int),
		InSyncB:  make(map[int32]int),
	}
	for _, d := range details {
		if d.Err != nil {
			continue
		}
		for _, p := range d.Partitions {
			st.Total++
			st.InSync += len(p.ISR)
			if len(p.ISR) < len(p.Replicas) {
				st.URP++
				st.OutOfSyn += len(p.Replicas) - len(p.ISR)
			} else {
				st.Online++
			}
			if p.Leader >= 0 {
				st.Leaders[p.Leader]++
			}
			for _, r := range p.Replicas {
				st.Replicas[r]++
				for _, isr := range p.ISR {
					if isr == r {
						st.InSyncB[r]++
						break
					}
				}
			}
		}
	}
	return st
}

// ClusterInfo snapshots brokers, the controller, partition health and the
// per-broker replica/log-dir statistics (the overview's two card rows and
// broker table).
func (s *KafkaSession) ClusterInfo() (*KafkaClusterInfo, error) {
	admin, err := s.ensureAdmin()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	meta, err := admin.Metadata(ctx)
	if err != nil {
		return nil, fmt.Errorf("kafka metadata: %w", err)
	}
	stats := kafkaAggregatePartitions(meta.Topics)

	info := &KafkaClusterInfo{
		ClusterID:         meta.Cluster,
		ControllerID:      meta.Controller,
		TopicCount:        len(meta.Topics),
		PartitionTotal:    stats.Total,
		Online:            stats.Online,
		URP:               stats.URP,
		InSyncReplicas:    stats.InSync,
		OutOfSyncReplicas: stats.OutOfSyn,
	}

	brokerCount := len(meta.Brokers)
	for _, b := range meta.Brokers {
		rack := ""
		if b.Rack != nil {
			rack = *b.Rack
		}
		bi := KafkaBrokerInfo{
			NodeID: b.NodeID,
			Host:   b.Host,
			Port:   b.Port,
			Rack:   rack,
			// Skew vs the cluster mean: 0 for a balanced cluster, positive
			// when the broker hosts more than its share.
			LeadersSkew:  stats.Leaders[b.NodeID]*brokerCount - stats.Total,
			ReplicasSkew: stats.Replicas[b.NodeID]*brokerCount - stats.Total,
		}
		bi.Leaders = stats.Leaders[b.NodeID]
		bi.Replicas = stats.Replicas[b.NodeID]
		bi.InSync = stats.InSyncB[b.NodeID]
		info.Brokers = append(info.Brokers, bi)
	}

	// Log directories: DescribeLogDirs with an empty topic set describes
	// everything. Best-effort — a broker that refuses the request simply
	// shows no disk numbers, the rest of the overview stays intact.
	if dirs, err := admin.DescribeAllLogDirs(ctx, kadm.TopicsSet{}); err == nil {
		for i, bi := range info.Brokers {
			brokerDirs, ok := dirs[bi.NodeID]
			if !ok {
				continue
			}
			for _, d := range brokerDirs.Sorted() {
				ld := KafkaLogDir{
					Path:        d.Dir,
					Topics:      len(d.Topics),
					SizeBytes:   d.Size(),
					TotalBytes:  d.TotalBytes,
					UsableBytes: d.UsableBytes,
				}
				if d.Err != nil {
					ld.Error = d.Err.Error()
				}
				for _, ps := range d.Topics {
					ld.Partitions += len(ps)
				}
				bi.LogDirs = append(bi.LogDirs, ld)
				bi.DiskUsage += ld.SizeBytes
			}
			info.Brokers[i] = bi
		}
	}
	return info, nil
}

// ListTopics returns the topic list filtered by a name substring. Internal
// topics are hidden unless requested; the result is capped at limit rows
// (<=0 means the 500 default) so huge clusters don't flood the tree.
func (s *KafkaSession) ListTopics(search string, includeInternal bool, limit int) ([]KafkaTopicSummary, error) {
	admin, err := s.ensureAdmin()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	details, err := admin.ListTopicsWithInternal(ctx)
	if err != nil {
		return nil, fmt.Errorf("kafka list topics: %w", err)
	}
	search = strings.ToLower(strings.TrimSpace(search))
	out := make([]KafkaTopicSummary, 0, 64)
	for _, d := range details.Sorted() {
		if d.Err != nil {
			continue
		}
		if d.IsInternal && !includeInternal {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(d.Topic), search) {
			continue
		}
		sum := KafkaTopicSummary{Name: d.Topic, Partitions: len(d.Partitions), Internal: d.IsInternal}
		for _, p := range d.Partitions {
			sum.ReplicationFactor = int32(len(p.Replicas))
			break
		}
		out = append(out, sum)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// TopicDetail returns one topic's partition layout plus start/end offsets.
func (s *KafkaSession) TopicDetail(topic string) (*KafkaTopicInfo, error) {
	admin, err := s.ensureAdmin()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	details, err := admin.ListTopicsWithInternal(ctx, topic)
	if err != nil {
		return nil, fmt.Errorf("kafka topic metadata: %w", err)
	}
	d, ok := details[topic]
	if !ok || d.Err != nil {
		if ok && d.Err != nil {
			return nil, fmt.Errorf("kafka topic %s: %w", topic, d.Err)
		}
		return nil, fmt.Errorf("kafka topic %s not found", topic)
	}

	ends, err := admin.ListEndOffsets(ctx, topic)
	if err != nil {
		return nil, fmt.Errorf("kafka end offsets: %w", err)
	}
	starts, err := admin.ListStartOffsets(ctx, topic)
	if err != nil {
		return nil, fmt.Errorf("kafka start offsets: %w", err)
	}

	info := &KafkaTopicInfo{
		KafkaTopicSummary: KafkaTopicSummary{
			Name:       d.Topic,
			Partitions: len(d.Partitions),
			Internal:   d.IsInternal,
		},
	}
	for _, pn := range sortedInt32Keys(d.Partitions) {
		p := d.Partitions[pn]
		pi := KafkaPartitionInfo{
			Partition: p.Partition,
			Leader:    p.Leader,
			Replicas:  p.Replicas,
			ISR:       p.ISR,
		}
		if resp, ok := ends[topic][pn]; ok && resp.Err == nil {
			pi.EndOffset = resp.Offset
		}
		if resp, ok := starts[topic][pn]; ok && resp.Err == nil {
			pi.StartOffset = resp.Offset
		}
		pi.MessageCount = pi.EndOffset - pi.StartOffset
		info.TotalMessages += pi.MessageCount
		if info.ReplicationFactor == 0 {
			info.ReplicationFactor = int32(len(p.Replicas))
		}
		info.PartitionsDetail = append(info.PartitionsDetail, pi)
	}
	return info, nil
}

// ConsumerGroups lists consumer groups with member counts and lag. The lag
// pass walks every group's committed offsets against partition end offsets,
// mirroring kafka-ui's lag computation.
func (s *KafkaSession) ConsumerGroups(search string) ([]KafkaGroupInfo, error) {
	admin, err := s.ensureAdmin()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	groups, err := admin.ListGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("kafka list groups: %w", err)
	}
	names := groups.Groups()
	if len(names) == 0 {
		return []KafkaGroupInfo{}, nil
	}
	lags, err := admin.Lag(ctx, names...)
	if err != nil {
		return nil, fmt.Errorf("kafka group lag: %w", err)
	}
	search = strings.ToLower(strings.TrimSpace(search))
	out := make([]KafkaGroupInfo, 0, len(names))
	for name, l := range lags {
		if search != "" && !strings.Contains(strings.ToLower(name), search) {
			continue
		}
		info := KafkaGroupInfo{
			Group:       name,
			State:       l.State,
			Members:     len(l.Members),
			Topics:      len(l.Lag),
			Coordinator: l.Coordinator.NodeID,
		}
		if l.FetchErr == nil && l.DescribeErr == nil {
			info.TotalLag = l.Lag.Total()
			info.LagByTopic = map[string]int64{}
			for topic, topicLag := range l.Lag {
				var sum int64
				for _, m := range topicLag {
					sum += m.Lag
				}
				info.LagByTopic[topic] = sum
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out, nil
}

// TopicConfig returns the topic's effective configuration entries.
func (s *KafkaSession) TopicConfig(topic string) ([]KafkaConfigEntry, error) {
	admin, err := s.ensureAdmin()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	configs, err := admin.DescribeTopicConfigs(ctx, topic)
	if err != nil {
		return nil, fmt.Errorf("kafka topic config: %w", err)
	}
	out := make([]KafkaConfigEntry, 0, len(configs))
	for _, rc := range configs {
		if rc.Err != nil {
			continue
		}
		for _, c := range rc.Configs {
			value := ""
			if c.Value != nil {
				value = *c.Value
			}
			out = append(out, KafkaConfigEntry{
				Name:      c.Key,
				Value:     value,
				IsDefault: c.Source == kmsg.ConfigSourceDefaultConfig,
				Sensitive: c.Sensitive,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// sortedInt32Keys returns partition-detail keys in ascending order so the
// frontend gets a stable partition table without re-sorting.
func sortedInt32Keys(m kadm.PartitionDetails) []int32 {
	keys := make([]int32, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}
