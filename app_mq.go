package main

// Wails bindings for the message-queue connection types (kafka, pulsar).
// All methods follow the app_database.go convention: resolve the session by
// id, delegate to the session's typed helpers, return JSON-ready payloads.

import (
	"encoding/base64"
	"fmt"
	"time"

	"github.com/ys-ll/uniterm/backend/session"
)

func b64decode(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

// ---------- session resolution ----------

// waitMQConnected bridges the async-connect race: CreateSession returns (and
// the frontend binds the panel) while Connect() is still running in the
// background, so the first bindings a panel fires on mount would otherwise
// hit a not-yet-connected session. Bounded wait; a connect that FAILED
// (bad credentials) surfaces through the session status, not this loop.
func waitMQConnected(s session.Session) error {
	type connectedChecker interface{ IsConnected() bool }
	type statusGetter interface{ Status() session.SessionStatus }
	checker, ok := s.(connectedChecker)
	if !ok {
		return nil
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if checker.IsConnected() {
			return nil
		}
		if sg, ok := s.(statusGetter); ok && sg.Status() == session.StatusError {
			return fmt.Errorf("session failed to connect (see session status)")
		}
		time.Sleep(150 * time.Millisecond)
	}
	if checker.IsConnected() {
		return nil
	}
	return fmt.Errorf("session is not connected yet")
}

func (a *App) kafkaSession(sessionID string) (*session.KafkaSession, error) {
	s, ok := a.sessionManager.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	ks, ok := s.(*session.KafkaSession)
	if !ok {
		return nil, fmt.Errorf("session is not a kafka session: %s (type=%s)", sessionID, s.Type())
	}
	if err := waitMQConnected(ks); err != nil {
		return nil, err
	}
	return ks, nil
}

func (a *App) pulsarSession(sessionID string) (*session.PulsarSession, error) {
	s, ok := a.sessionManager.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	ps, ok := s.(*session.PulsarSession)
	if !ok {
		return nil, fmt.Errorf("session is not a pulsar session: %s (type=%s)", sessionID, s.Type())
	}
	if err := waitMQConnected(ps); err != nil {
		return nil, err
	}
	return ps, nil
}

// ---------- Kafka ----------

// KafkaGetClusterInfo returns the cluster overview: brokers, controller and
// total topic count.
func (a *App) KafkaGetClusterInfo(sessionID string) (*session.KafkaClusterInfo, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ks.ClusterInfo()
}

// KafkaListTopics returns the topic list for the left tree. `search` filters
// by name substring; internal topics are hidden unless requested; the result
// is capped so huge clusters don't flood the panel.
func (a *App) KafkaListTopics(sessionID string, search string, includeInternal bool, limit int) ([]session.KafkaTopicSummary, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ks.ListTopics(search, includeInternal, limit)
}

// KafkaGetTopicDetail returns one topic's partition layout with start/end
// offsets (the topic overview tab).
func (a *App) KafkaGetTopicDetail(sessionID string, topic string) (*session.KafkaTopicInfo, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ks.TopicDetail(topic)
}

// KafkaListConsumerGroups lists consumer groups with member counts and lag.
func (a *App) KafkaListConsumerGroups(sessionID string, search string) ([]session.KafkaGroupInfo, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ks.ConsumerGroups(search)
}

// KafkaGetTopicConfig returns the topic's effective configuration entries.
func (a *App) KafkaGetTopicConfig(sessionID string, topic string) ([]session.KafkaConfigEntry, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ks.TopicConfig(topic)
}

// KafkaFetchMessages browses topic messages: positioning mode, partition
// selection and an optional CEL filter (record.key/value/headers/...).
// Key/value travel base64-encoded.
func (a *App) KafkaFetchMessages(sessionID string, topic string, partitions []int32, mode string, offset int64, timestampMs int64, limit int, filter string) ([]session.KafkaMessageView, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ks.FetchMessages(topic, partitions, mode, offset, timestampMs, limit, filter)
}

// KafkaProduceMessage sends one record; partition < 0 lets the client pick.
// Key/value/headers travel base64-encoded; the resolved partition/offset
// come back.
func (a *App) KafkaProduceMessage(sessionID string, topic string, partition int32, key string, value string, headers []session.KafkaHeader) (*session.KafkaProduceResult, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	kb, err := b64decode(key)
	if err != nil {
		return nil, fmt.Errorf("kafka key: %w", err)
	}
	vb, err := b64decode(value)
	if err != nil {
		return nil, fmt.Errorf("kafka value: %w", err)
	}
	p, o, err := ks.ProduceMessage(topic, partition, kb, vb, headers)
	if err != nil {
		return nil, err
	}
	return &session.KafkaProduceResult{Partition: p, Offset: o}, nil
}

// ---------- Kafka: management operations ----------
// Like the Pulsar management bindings, the backend applies an operation
// unconditionally; the frontend owns the confirmation step.

// KafkaCreateTopic creates a topic with the given partition count,
// replication factor and initial config overrides (retention.ms,
// cleanup.policy, ...).
func (a *App) KafkaCreateTopic(sessionID string, name string, partitions int32, replicationFactor int16, configs map[string]string) error {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return err
	}
	return ks.CreateTopic(name, partitions, replicationFactor, configs)
}

// KafkaAlterTopicConfig incrementally alters a topic config: `set` entries
// are overwritten, `unset` names revert to the inherited default.
func (a *App) KafkaAlterTopicConfig(sessionID string, topic string, set map[string]string, unset []string) error {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return err
	}
	return ks.AlterTopicConfig(topic, set, unset)
}

// KafkaCreatePartitions grows a topic to `total` partitions (Kafka can only
// add partitions, never remove them).
func (a *App) KafkaCreatePartitions(sessionID string, topic string, total int32) error {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return err
	}
	return ks.CreatePartitions(topic, total)
}

// KafkaDeleteTopic deletes a topic.
func (a *App) KafkaDeleteTopic(sessionID string, topic string) error {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return err
	}
	return ks.DeleteTopic(topic)
}

// KafkaRecreateTopic deletes and re-creates a topic with its original layout
// and config overrides — the immediate way to reclaim disk space.
func (a *App) KafkaRecreateTopic(sessionID string, topic string) error {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return err
	}
	return ks.RecreateTopic(topic)
}

// KafkaPurgeRecords truncates every partition of a topic to its end offset
// (drops all currently existing messages, keeps the topic and its config).
func (a *App) KafkaPurgeRecords(sessionID string, topic string) error {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return err
	}
	return ks.PurgeRecords(topic)
}

// KafkaDeleteRecords truncates one partition: records with an offset below
// `at` are deleted.
func (a *App) KafkaDeleteRecords(sessionID string, topic string, partition int32, at int64) error {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return err
	}
	return ks.DeleteRecords(topic, partition, at)
}

// KafkaGetConsumerGroupDetail describes a consumer group: members plus the
// per-partition committed/log-end/lag table.
func (a *App) KafkaGetConsumerGroupDetail(sessionID string, group string) (*session.KafkaGroupDetail, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ks.ConsumerGroupDetail(group)
}

// KafkaResetConsumerGroupOffsets moves a group's committed offsets. strategy
// is "earliest" | "latest" | "timestamp" (first offset at/after timestampMs)
// | "offset" (commit `target` everywhere). topics empty = all committed
// topics. The refreshed group detail comes back.
func (a *App) KafkaResetConsumerGroupOffsets(sessionID string, group string, topics []string, strategy string, timestampMs int64, target int64) (*session.KafkaGroupDetail, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ks.ResetConsumerGroupOffsets(group, topics, strategy, timestampMs, target)
}

// KafkaDeleteConsumerGroups removes consumer groups (brokers only allow
// deleting groups without active members).
func (a *App) KafkaDeleteConsumerGroups(sessionID string, groups []string) error {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return err
	}
	return ks.DeleteConsumerGroups(groups)
}

// KafkaGetBrokerConfig returns one broker's effective configuration entries.
func (a *App) KafkaGetBrokerConfig(sessionID string, nodeID int32) ([]session.KafkaConfigEntry, error) {
	ks, err := a.kafkaSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ks.BrokerConfig(nodeID)
}

// ---------- Pulsar ----------

// PulsarListClusters lists the replication clusters registered on the target.
func (a *App) PulsarListClusters(sessionID string) ([]string, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.Clusters()
}

// PulsarGetResourceTree returns the full tenant → namespace → topic tree in
// one aggregated call (bounded concurrency); the panel's search and
// expand/collapse run locally on this snapshot.
func (a *App) PulsarGetResourceTree(sessionID string) ([]session.PulsarTenantTree, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.ResourceTree()
}

// PulsarGetClusterInfo returns the per-cluster overview: endpoints plus the
// active brokers of every cluster.
func (a *App) PulsarGetClusterInfo(sessionID string) ([]session.PulsarClusterInfo, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.ClusterInfos()
}

// PulsarListTenants lists the tenant names (the tree root level).
func (a *App) PulsarListTenants(sessionID string) ([]string, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.Tenants()
}

// PulsarListNamespaces lists the namespaces of a tenant ("tenant/ns").
func (a *App) PulsarListNamespaces(sessionID string, tenant string) ([]string, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.Namespaces(tenant)
}

// PulsarListTopics lists every topic of a namespace with its partition info.
func (a *App) PulsarListTopics(sessionID string, tenant string, ns string) ([]session.PulsarTopicInfo, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.Topics(tenant, ns)
}

// PulsarFetchMessages browses partition messages with a Reader (no cursor
// movement). mode: "earliest" | "latest" (tail). Payload travels base64.
func (a *App) PulsarFetchMessages(sessionID string, tenant string, ns string, topic string, persistent bool, partition int32, mode string, limit int) ([]session.PulsarMessageView, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.FetchMessages(tenant, ns, topic, persistent, partition, mode, limit)
}

// PulsarProduceMessage sends one message. partition < 0 lets the client
// route partitioned topics; payload travels base64.
func (a *App) PulsarProduceMessage(sessionID string, tenant string, ns string, topic string, persistent bool, partition int32, payload string, key string, properties map[string]string) (*session.PulsarProduceResult, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	pb, err := b64decode(payload)
	if err != nil {
		return nil, fmt.Errorf("pulsar payload: %w", err)
	}
	return ps.ProduceMessage(tenant, ns, topic, persistent, partition, pb, key, properties)
}

// ---------- Pulsar: resource views ----------

// PulsarGetNamespaceTopics lists a namespace's topics with their summed
// stats (rates, producer/subscription counts, storage size) — the namespace
// tab's topic list.
func (a *App) PulsarGetNamespaceTopics(sessionID string, tenant string, ns string) ([]session.PulsarTopicRow, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.NamespaceTopics(tenant, ns)
}

// PulsarGetTopicDetail returns a topic's summed rates, its subscriptions with
// the per-partition breakdown and its partition list — the topic tab.
func (a *App) PulsarGetTopicDetail(sessionID string, tenant string, ns string, topic string, persistent bool, partitioned bool) (*session.PulsarTopicDetail, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.TopicDetail(tenant, ns, topic, persistent, partitioned)
}

// PulsarGetPartitionDetail returns one partition's placement, rates,
// producers and subscriptions with their consumers — the partition tab.
func (a *App) PulsarGetPartitionDetail(sessionID string, tenant string, ns string, topic string, persistent bool, partitioned bool, partition int) (*session.PulsarPartitionDetail, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.PartitionDetail(tenant, ns, topic, persistent, partitioned, partition)
}

// ---------- Pulsar: management operations ----------
// The backend applies an operation unconditionally; the frontend owns the
// confirmation step. `topic` is the partition-level resource the operation
// acts on ("topic-partition-N" for one partition of a partitioned topic).

// PulsarTopicUnload closes a topic on its serving broker so the next lookup
// reassigns it.
func (a *App) PulsarTopicUnload(sessionID string, domain string, tenant string, ns string, topic string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.UnloadTopic(domain, tenant, ns, topic)
}

// PulsarSubscriptionCreate creates a subscription on a topic, starting from
// the latest message (fromLatest) or the earliest one.
func (a *App) PulsarSubscriptionCreate(sessionID string, domain string, tenant string, ns string, topic string, sub string, fromLatest bool) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.SubscriptionCreate(domain, tenant, ns, topic, sub, fromLatest)
}

// PulsarSubscriptionSkip advances a subscription's cursor by num messages,
// dropping them from its backlog.
func (a *App) PulsarSubscriptionSkip(sessionID string, domain string, tenant string, ns string, topic string, sub string, num int) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.SubscriptionSkip(domain, tenant, ns, topic, sub, num)
}

// PulsarSubscriptionClearBacklog drops a subscription's whole backlog.
func (a *App) PulsarSubscriptionClearBacklog(sessionID string, domain string, tenant string, ns string, topic string, sub string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.SubscriptionClearBacklog(domain, tenant, ns, topic, sub)
}

// PulsarSubscriptionExpire drops the messages a subscription has held
// unacknowledged for at least the given number of minutes.
func (a *App) PulsarSubscriptionExpire(sessionID string, domain string, tenant string, ns string, topic string, sub string, minutes int) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.SubscriptionExpire(domain, tenant, ns, topic, sub, minutes)
}

// PulsarSubscriptionUnsubscribe deletes a subscription.
func (a *App) PulsarSubscriptionUnsubscribe(sessionID string, domain string, tenant string, ns string, topic string, sub string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.SubscriptionUnsubscribe(domain, tenant, ns, topic, sub)
}

// PulsarSubscriptionResetCursorByTime rewinds a subscription's cursor to the
// first message published at or after timestampMs.
func (a *App) PulsarSubscriptionResetCursorByTime(sessionID string, domain string, tenant string, ns string, topic string, sub string, timestampMs int64) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.SubscriptionResetCursorByTime(domain, tenant, ns, topic, sub, timestampMs)
}

// PulsarSubscriptionResetCursorByPosition rewinds a subscription's cursor to
// a ledger:entry position.
func (a *App) PulsarSubscriptionResetCursorByPosition(sessionID string, domain string, tenant string, ns string, topic string, sub string, ledgerID int64, entryID int64) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.SubscriptionResetCursorByPosition(domain, tenant, ns, topic, sub, ledgerID, entryID)
}

// PulsarSubscriptionPeek reads up to count entries from the head of a
// subscription's backlog without moving its cursor (INSPECT).
func (a *App) PulsarSubscriptionPeek(sessionID string, domain string, tenant string, ns string, topic string, sub string, count int) ([]session.PulsarPeekedMessage, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.SubscriptionPeek(domain, tenant, ns, topic, sub, count)
}

// PulsarCreateTenant registers a tenant with its admin roles and the
// clusters it may use.
func (a *App) PulsarCreateTenant(sessionID string, name string, adminRoles []string, allowedClusters []string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.CreateTenant(name, adminRoles, allowedClusters)
}

// PulsarCreateNamespace creates a namespace under a tenant.
func (a *App) PulsarCreateNamespace(sessionID string, tenant string, ns string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.CreateNamespace(tenant, ns)
}

// PulsarCreateTopic creates a topic: partitioned when partitions > 0,
// non-partitioned otherwise. domain is "persistent" or "non-persistent".
func (a *App) PulsarCreateTopic(sessionID string, domain string, tenant string, ns string, name string, partitions int) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.CreateTopic(domain, tenant, ns, name, partitions)
}

// PulsarGetNamespacePolicies reads a namespace's core policies (the
// namespace tab's policies form).
func (a *App) PulsarGetNamespacePolicies(sessionID string, tenant string, ns string) (*session.PulsarNamespacePolicies, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.NamespacePolicies(tenant, ns)
}

// PulsarSetNamespacePolicy applies one policy of the namespace policies form;
// value is the policy's JSON-encoded argument.
func (a *App) PulsarSetNamespacePolicy(sessionID string, tenant string, ns string, key string, value string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.SetNamespacePolicy(tenant, ns, key, value)
}

// ---------- Pulsar: namespace bundles ----------

// PulsarGetNamespaceBundles lists a namespace's bundle ranges.
func (a *App) PulsarGetNamespaceBundles(sessionID string, tenant string, ns string) ([]string, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.NamespaceBundles(tenant, ns)
}

// PulsarNamespaceUnload closes every bundle of the namespace so the load
// manager reassigns them.
func (a *App) PulsarNamespaceUnload(sessionID string, tenant string, ns string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.NamespaceUnload(tenant, ns)
}

// PulsarNamespaceClearBacklog drops the backlog of every subscription in the
// namespace.
func (a *App) PulsarNamespaceClearBacklog(sessionID string, tenant string, ns string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.NamespaceClearBacklog(tenant, ns)
}

// PulsarNamespaceBundleSplit splits one bundle in two.
func (a *App) PulsarNamespaceBundleSplit(sessionID string, tenant string, ns string, bundle string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.NamespaceBundleSplit(tenant, ns, bundle)
}

// PulsarNamespaceBundleUnload closes one bundle on its serving broker.
func (a *App) PulsarNamespaceBundleUnload(sessionID string, tenant string, ns string, bundle string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.NamespaceBundleUnload(tenant, ns, bundle)
}

// PulsarNamespaceBundleClearBacklog drops the backlog of the topics served by
// one bundle.
func (a *App) PulsarNamespaceBundleClearBacklog(sessionID string, tenant string, ns string, bundle string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.NamespaceBundleClearBacklog(tenant, ns, bundle)
}

// ---------- Pulsar: tenant and namespace administration ----------

// PulsarGetTenantNamespaces lists a tenant's namespaces with their topic
// count and summed stats — the tenant tab's namespace list.
func (a *App) PulsarGetTenantNamespaces(sessionID string, tenant string) ([]session.PulsarNamespaceRow, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.TenantNamespaces(tenant)
}

// PulsarGetTenantInfo reads a tenant's admin roles and allowed clusters (the
// tenant tab's configuration form).
func (a *App) PulsarGetTenantInfo(sessionID string, tenant string) (*session.PulsarTenantInfo, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.TenantInfo(tenant)
}

// PulsarUpdateTenant replaces a tenant's admin roles and allowed clusters.
func (a *App) PulsarUpdateTenant(sessionID string, tenant string, adminRoles []string, allowedClusters []string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.UpdateTenant(tenant, adminRoles, allowedClusters)
}

// PulsarDeleteTenant removes an empty tenant.
func (a *App) PulsarDeleteTenant(sessionID string, tenant string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.DeleteTenant(tenant)
}

// PulsarDeleteNamespace removes an empty namespace.
func (a *App) PulsarDeleteNamespace(sessionID string, tenant string, ns string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.DeleteNamespace(tenant, ns)
}

// ---------- Pulsar: whole-subscription inspect ----------

// PulsarSubscriptionPeekTopic reads up to count entries from the head of a
// subscription's backlog on every partition of a partitioned topic, without
// moving any cursor.
func (a *App) PulsarSubscriptionPeekTopic(sessionID string, domain string, tenant string, ns string, topic string, sub string, partitions int, count int) ([]session.PulsarPartitionPeek, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.SubscriptionPeekTopic(domain, tenant, ns, topic, sub, partitions, count)
}

// ---------- Pulsar: topic authorization and deletion ----------

// PulsarGetTopicPermissions lists the roles allowed on a topic with their
// actions (the topic tab's policies form).
func (a *App) PulsarGetTopicPermissions(sessionID string, domain string, tenant string, ns string, topic string) (map[string][]string, error) {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ps.TopicPermissions(domain, tenant, ns, topic)
}

// PulsarGrantTopicPermission sets the actions a role is allowed on a topic.
func (a *App) PulsarGrantTopicPermission(sessionID string, domain string, tenant string, ns string, topic string, role string, actions []string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.GrantTopicPermission(domain, tenant, ns, topic, role, actions)
}

// PulsarRevokeTopicPermission removes a role's topic-level permissions.
func (a *App) PulsarRevokeTopicPermission(sessionID string, domain string, tenant string, ns string, topic string, role string) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.RevokeTopicPermission(domain, tenant, ns, topic, role)
}

// PulsarDeleteTopic removes a topic; a partitioned one goes with all of its
// partitions. domain is "persistent" or "non-persistent".
func (a *App) PulsarDeleteTopic(sessionID string, domain string, tenant string, ns string, topic string, partitioned bool) error {
	ps, err := a.pulsarSession(sessionID)
	if err != nil {
		return err
	}
	return ps.DeleteTopic(domain, tenant, ns, topic, partitioned)
}
