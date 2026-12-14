// Message-queue panel payload types (Kafka + Pulsar). Mirrors the JSON
// structs in backend/session/kafka_session.go and pulsar_session.go.

// ---------- Kafka ----------

export interface KafkaLogDir {
  path: string
  error?: string
  topics: number
  partitions: number
  sizeBytes: number
  totalBytes: number // -1: unreported
  usableBytes: number // -1: unreported
}

export interface KafkaBrokerInfo {
  nodeId: number
  host: string
  port: number
  rack?: string
  leaders: number // partitions this broker leads
  replicas: number // replica assignments hosted
  inSync: number // hosted replicas currently in sync
  leadersSkew: number // deviation from the cluster mean
  replicasSkew: number
  diskUsage: number // bytes summed over log dirs
  logDirs?: KafkaLogDir[]
}

export interface KafkaClusterInfo {
  clusterId: string
  controllerId: number
  brokers: KafkaBrokerInfo[]
  topicCount: number
  partitionTotal: number
  online: number // fully in-sync partitions
  urp: number // under-replicated partitions
  inSyncReplicas: number
  outOfSyncReplicas: number
}

export interface KafkaPartitionInfo {
  partition: number
  leader: number
  replicas: number[]
  isr: number[]
  startOffset: number
  endOffset: number
  messageCount: number
}

export interface KafkaTopicSummary {
  name: string
  partitions: number
  replicationFactor: number
  internal: boolean
}

export interface KafkaTopicInfo extends KafkaTopicSummary {
  partitionsDetail: KafkaPartitionInfo[]
  totalMessages: number
}

export interface KafkaGroupInfo {
  group: string
  state: string
  groupType?: string
  members: number
  topics: number // distinct topics the group consumes
  totalLag: number
  coordinator: number
  lagByTopic?: Record<string, number>
}

export interface KafkaTopicPartition {
  topic: string
  partition: number
}

export interface KafkaGroupMember {
  memberId: string
  instanceId?: string
  clientId: string
  clientHost: string
  assigned?: KafkaTopicPartition[]
}

export interface KafkaGroupPartitionOffset {
  topic: string
  partition: number
  committed: number // -1: never committed
  logEnd: number
  lag: number // -1: not computable
  memberId?: string
  host?: string
}

export interface KafkaGroupDetail {
  group: string
  state: string
  coordinator: number
  assignor?: string
  members: KafkaGroupMember[]
  offsets: KafkaGroupPartitionOffset[]
  totalLag: number
}

export interface KafkaConfigEntry {
  name: string
  value: string
  isDefault: boolean
  sensitive: boolean
}

export interface KafkaHeader {
  key: string
  value: string // base64
}

export interface KafkaMessageView {
  partition: number
  offset: number
  timestamp: number // milliseconds
  key: string // base64
  value: string // base64
  headers: KafkaHeader[]
}

export interface KafkaProduceResult {
  partition: number
  offset: number
}

// ---------- Pulsar ----------

export interface PulsarBrokerInfo {
  webUrl?: string
  binaryUrl?: string
  protocols?: string[]
}

export interface PulsarClusterInfo {
  name: string
  serviceUrl?: string
  brokerServiceUrl?: string
  brokers: PulsarBrokerInfo[]
}

export interface PulsarNamespaceTopics {
  ns: string
  topics: PulsarTopicInfo[]
}

export interface PulsarTenantTree {
  tenant: string
  namespaces: PulsarNamespaceTopics[]
}

export interface PulsarTopicInfo {
  name: string
  persistent: boolean
  partitioned: boolean
  partitions: number
}

export interface PulsarProducerStats {
  producerName: string
  avgMsgSize: number
  address: string
  connectedSince: string
  msgRateIn: number
  msgThroughputIn: number
}

// One partition's share of a subscription — the unit the backlog operations
// (skip / expire / clear / reset / unsubscribe / peek) act on.
export interface PulsarSubPartition {
  partition: number
  name: string // partition topic name, "topic-partition-N"
  type: string
  msgBacklog: number
  msgRateOut: number
  msgRateExpired: number
  msgThroughputOut: number
}

// A subscription summed over a topic's partitions.
export interface PulsarSubscriptionAgg {
  name: string
  type: string
  msgBacklog: number
  msgRateOut: number
  msgRateExpired: number
  msgThroughputOut: number
  consumers: number
  perPartition: PulsarSubPartition[]
}

export interface PulsarPartitionRow {
  partition: number
  name: string
  producers: number
  subscriptions: number
  msgRateIn: number
  msgRateOut: number
  msgThroughputIn: number
  msgThroughputOut: number
  storageSize: number
}

// Topic tab payload: summed rates, the subscriptions with their
// per-partition breakdown and the partition list.
export interface PulsarTopicDetail {
  topic: string
  tenant: string
  namespace: string
  domain: string // "persistent" | "non-persistent"
  partitioned: boolean
  partitions: number
  msgRateIn: number
  msgRateOut: number
  msgThroughputIn: number
  msgThroughputOut: number
  storageSize: number
  subscriptions: PulsarSubscriptionAgg[]
  partitionList: PulsarPartitionRow[]
}

export interface PulsarConsumerInfo {
  consumerName: string
  address: string
  connectedSince: string
  msgRateOut: number
  messageAckRate: number
  msgThroughputOut: number
  avgMsgSize: number
  unackedMessages: number
}

// One subscription of a single partition, with its consumers.
export interface PulsarSubscriptionDetail {
  name: string
  type: string
  msgBacklog: number
  msgRateOut: number
  msgRateExpired: number
  msgThroughputOut: number
  unackedMessages: number
  consumers: PulsarConsumerInfo[]
}

// Partition tab payload: placement, rates, producers and subscriptions.
export interface PulsarPartitionDetail {
  topic: string
  tenant: string
  namespace: string
  partition: number
  name: string
  domain: string
  partitioned: boolean
  partitions: number
  bundle?: string
  brokerUrl?: string
  httpUrl?: string
  msgRateIn: number
  msgRateOut: number
  msgThroughputIn: number
  msgThroughputOut: number
  storageSize: number
  producers: PulsarProducerStats[]
  subscriptions: PulsarSubscriptionDetail[]
}

// One topic of the namespace tab's topic list.
export interface PulsarTopicRow {
  name: string
  domain: string
  partitioned: boolean
  partitions: number
  producers: number
  subscriptions: number
  msgRateIn: number
  msgRateOut: number
  msgThroughputIn: number
  msgThroughputOut: number
  storageSize: number
  statsError?: string
}

// One backlog entry read by INSPECT.
export interface PulsarPeekedMessage {
  position: number
  messageId: string
  payload: string // base64
  publishTime: number
  eventTime?: number
  producerName?: string
  partitionKey?: string
  sequenceId?: string
  compression?: string
  batchSize?: number
  properties?: Record<string, string>
}

export interface PulsarNamespacePolicies {
  retentionTimeMinutes: number
  retentionSizeMb: number
  messageTtlSeconds: number
  backlogQuotaLimitBytes: number
  backlogQuotaPolicy: string
  deduplication: boolean
  maxProducersPerTopic: number
  maxConsumersPerTopic: number
  maxConsumersPerSubscription: number
  dispatchMsgRate: number
  dispatchByteRate: number
  dispatchPeriodSeconds: number
  schemaCompatibility: string
  schemaValidationEnforced: boolean
  replicationClusters: string[]
  subscriptionAuthMode: string
}

export interface PulsarMessageView {
  key?: string
  payload: string // base64
  properties?: Record<string, string>
  publishTime: number
  eventTime?: number
  partition: number
}

export interface PulsarProduceResult {
  messageId: string
}

// Target of a subscription backlog operation. topicName is the partition-level
// topic ("topic-partition-N"); wholeTopic marks the opposite case — the
// partitioned topic itself, whose operation the broker applies to every one
// of its `partitions` partitions.
export interface PulsarSubOpsCtx {
  topicName: string
  subscription: string
  backlog?: number
  wholeTopic?: boolean
  partitions?: number
}

export type PulsarSubOpsAction = 'inspect' | 'skip' | 'expire' | 'clear' | 'reset' | 'unsubscribe'

// One partition's share of a whole-subscription inspect.
export interface PulsarPartitionPeek {
  partition: number
  messages: PulsarPeekedMessage[]
}

// One namespace of the tenant tab's list: its topic count and the stats
// summed over its topics.
export interface PulsarNamespaceRow {
  namespace: string
  topics: number
  msgRateIn: number
  msgRateOut: number
  msgThroughputIn: number
  msgThroughputOut: number
  storageSize: number
  statsError?: string
}

// A tenant's admin configuration.
export interface PulsarTenantInfo {
  adminRoles: string[]
  allowedClusters: string[]
}

// What the topic tab asks its parent to open: a partition tab, optionally
// focused on one of its subscriptions.
export interface PulsarOpenPartition {
  partition: number
  subscription?: string
}

// A resource the create dialogs just made; the panel reloads its tree and
// opens the new resource from it.
export interface PulsarCreatedResource {
  mode: 'tenant' | 'namespace' | 'topic'
  tenant: string
  namespace?: string
  topic?: { name: string; persistent: boolean; partitioned: boolean; partitions: number }
}
