package session

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// The Pulsar admin REST shapes the panel depends on were each verified
// against the broker source; these tests pin them so a refactor cannot
// silently change a path, a verb or a request body.

// newPulsarTestSession serves the admin API from an httptest server.
func newPulsarTestSession(t *testing.T, handler http.HandlerFunc) *PulsarSession {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	s := NewPulsarSession("test")
	s.httpClient = srv.Client()
	s.adminURL = srv.URL
	s.connected = true
	return s
}

// recordedCall is one request the test server saw.
type recordedCall struct {
	Method string
	Path   string
	Query  string
	Body   string
}

func recorder(handler http.HandlerFunc) (http.HandlerFunc, *[]recordedCall) {
	calls := &[]recordedCall{}
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*calls = append(*calls, recordedCall{r.Method, r.URL.Path, r.URL.RawQuery, string(body)})
		if handler == nil {
			w.WriteHeader(http.StatusOK)
			return
		}
		handler(w, r)
	}, calls
}

// partitionedStatsFixture: two partitions sharing one subscription, served
// with the per-partition map embedded (perPartition=true).
const partitionedStatsFixture = `{
  "msgRateIn": 3, "msgRateOut": 3,
  "metadata": {"partitions": 2},
  "subscriptions": {"sub": {"type": "Key_Shared", "msgBacklog": 7}},
  "partitions": {
    "persistent://iot-core/sit/t-partition-0": {
      "msgRateIn": 1, "msgRateOut": 2, "storageSize": 100,
      "publishers": [{"producerName": "p0", "address": "/10.0.0.1:1"}],
      "subscriptions": {"sub": {"type": "Key_Shared", "msgBacklog": 2, "msgRateOut": 1.5,
        "consumers": [{"consumerName": "c1", "address": "/10.0.0.9:9"}]}}
    },
    "persistent://iot-core/sit/t-partition-1": {
      "msgRateIn": 2, "msgRateOut": 1, "storageSize": 50,
      "subscriptions": {"sub": {"type": "Key_Shared", "msgBacklog": 5, "msgRateOut": 0.5}}
    }
  }
}`

func TestPulsarTopicDetailSumsPartitions(t *testing.T) {
	handler, calls := recorder(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("perPartition") != "true" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, partitionedStatsFixture)
	})
	s := newPulsarTestSession(t, handler)

	d, err := s.TopicDetail("iot-core", "sit", "t", true, true)
	if err != nil {
		t.Fatalf("TopicDetail: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].Path != "/admin/v2/persistent/iot-core/sit/t/partitioned-stats" {
		t.Fatalf("unexpected calls: %+v", *calls)
	}
	if d.Partitions != 2 || d.MsgRateIn != 3 || d.MsgRateOut != 3 || d.StorageSize != 150 {
		t.Fatalf("aggregates: %+v", d)
	}
	if len(d.Subscriptions) != 1 {
		t.Fatalf("want 1 subscription, got %+v", d.Subscriptions)
	}
	sub := d.Subscriptions[0]
	if sub.Name != "sub" || sub.MsgBacklog != 7 || sub.MsgRateOut != 2 || sub.Consumers != 1 {
		t.Fatalf("subscription aggregate: %+v", sub)
	}
	wantParts := []PulsarSubPartition{
		{Partition: 0, Name: "t-partition-0", Type: "Key_Shared", MsgBacklog: 2, MsgRateOut: 1.5},
		{Partition: 1, Name: "t-partition-1", Type: "Key_Shared", MsgBacklog: 5, MsgRateOut: 0.5},
	}
	if !reflect.DeepEqual(sub.PerPartition, wantParts) {
		t.Fatalf("per-partition breakdown:\n got %+v\nwant %+v", sub.PerPartition, wantParts)
	}
	if len(d.PartitionList) != 2 || d.PartitionList[0].Producers != 1 || d.PartitionList[0].StorageSize != 100 ||
		d.PartitionList[1].Producers != 0 || d.PartitionList[1].StorageSize != 50 {
		t.Fatalf("partition list: %+v", d.PartitionList)
	}
}

func TestPulsarTopicDetailFallsBackToPerPartitionStats(t *testing.T) {
	// No embedded per-partition map: every partition's own stats are read.
	withoutMap := `{"metadata": {"partitions": 2}}`
	handler, _ := recorder(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/partitioned-stats"):
			_, _ = io.WriteString(w, withoutMap)
		case strings.HasSuffix(r.URL.Path, "/t-partition-0/stats"):
			_, _ = io.WriteString(w, `{"msgRateIn": 4, "storageSize": 10, "subscriptions": {"a": {"msgBacklog": 1}}}`)
		case strings.HasSuffix(r.URL.Path, "/t-partition-1/stats"):
			_, _ = io.WriteString(w, `{"msgRateIn": 6, "storageSize": 20, "subscriptions": {"a": {"msgBacklog": 2}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s := newPulsarTestSession(t, handler)

	d, err := s.TopicDetail("iot-core", "sit", "t", true, true)
	if err != nil {
		t.Fatalf("TopicDetail: %v", err)
	}
	if d.MsgRateIn != 10 || d.StorageSize != 30 || d.Partitions != 2 || len(d.Subscriptions) != 1 || d.Subscriptions[0].MsgBacklog != 3 {
		t.Fatalf("fallback aggregate: %+v", d)
	}
}

func TestPulsarPartitionDetailPlacement(t *testing.T) {
	handler, _ := recorder(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/partitioned-stats"):
			_, _ = io.WriteString(w, partitionedStatsFixture)
		case strings.HasSuffix(r.URL.Path, "/lookup/v2/topic/persistent/iot-core/sit/t-partition-0/bundle"):
			_, _ = io.WriteString(w, `"0x00000000_0x40000000"`)
		case r.URL.Path == "/lookup/v2/topic/persistent/iot-core/sit/t-partition-0":
			_, _ = io.WriteString(w, `{"brokerUrl":"pulsar://b:6650","httpUrl":"http://b:8080"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s := newPulsarTestSession(t, handler)

	d, err := s.PartitionDetail("iot-core", "sit", "t", true, true, 0)
	if err != nil {
		t.Fatalf("PartitionDetail: %v", err)
	}
	if d.Name != "t-partition-0" || d.Partition != 0 || d.Partitions != 2 {
		t.Fatalf("identity: %+v", d)
	}
	if d.Bundle != "0x00000000_0x40000000" || d.BrokerURL != "pulsar://b:6650" || d.HTTPURL != "http://b:8080" {
		t.Fatalf("placement: %+v", d)
	}
	if len(d.Producers) != 1 || d.Producers[0].ProducerName != "p0" {
		t.Fatalf("producers: %+v", d.Producers)
	}
	if len(d.Subscriptions) != 1 || d.Subscriptions[0].MsgBacklog != 2 || len(d.Subscriptions[0].Consumers) != 1 ||
		d.Subscriptions[0].Consumers[0].ConsumerName != "c1" {
		t.Fatalf("subscriptions: %+v", d.Subscriptions)
	}
}

func TestPulsarSubscriptionOperationRequests(t *testing.T) {
	handler, calls := recorder(nil)
	s := newPulsarTestSession(t, handler)
	const (
		domain, tenant, ns, part, sub = "persistent", "iot-core", "sit", "t-partition-0", "sub"
		base                          = "/admin/v2/persistent/iot-core/sit/t-partition-0"
	)

	steps := []struct {
		name string
		do   func() error
		want recordedCall
	}{
		{"skip", func() error { return s.SubscriptionSkip(domain, tenant, ns, part, sub, 5) },
			recordedCall{"POST", base + "/subscription/sub/skip/5", "", ""}},
		{"clear", func() error { return s.SubscriptionClearBacklog(domain, tenant, ns, part, sub) },
			recordedCall{"POST", base + "/subscription/sub/skip_all", "", ""}},
		{"expire", func() error { return s.SubscriptionExpire(domain, tenant, ns, part, sub, 2) },
			recordedCall{"POST", base + "/subscription/sub/expireMessages/120", "", ""}},
		{"unsubscribe", func() error { return s.SubscriptionUnsubscribe(domain, tenant, ns, part, sub) },
			recordedCall{"DELETE", base + "/subscription/sub", "", ""}},
		{"reset by time", func() error { return s.SubscriptionResetCursorByTime(domain, tenant, ns, part, sub, 1700000000000) },
			recordedCall{"POST", base + "/subscription/sub/resetcursor/1700000000000", "", ""}},
		{"reset by position", func() error {
			return s.SubscriptionResetCursorByPosition(domain, tenant, ns, part, sub, 3, 4)
		}, recordedCall{"POST", base + "/subscription/sub/resetcursor", "", `{"entryId":4,"ledgerId":3}`}},
		{"create latest", func() error { return s.SubscriptionCreate(domain, tenant, ns, part, "new", true) },
			recordedCall{"PUT", base + "/subscription/new", "", `{"entryId":9223372036854775807,"ledgerId":9223372036854775807}`}},
		{"create earliest", func() error { return s.SubscriptionCreate(domain, tenant, ns, part, "new", false) },
			recordedCall{"PUT", base + "/subscription/new", "", `{"entryId":-1,"ledgerId":-1}`}},
		{"unload", func() error { return s.UnloadTopic(domain, tenant, ns, part) },
			recordedCall{"PUT", base + "/unload", "", ""}},
	}
	for _, st := range steps {
		*calls = nil
		if err := st.do(); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if len(*calls) != 1 || (*calls)[0] != st.want {
			t.Fatalf("%s:\n got %+v\nwant %+v", st.name, *calls, st.want)
		}
	}
}

func TestPulsarSubscriptionPeek(t *testing.T) {
	peeked := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Pulsar-Message-ID", "12:34")
		w.Header().Set("X-Pulsar-publish-time", "1700000000000")
		w.Header().Set("X-Pulsar-num-batch-message", "3")
		w.Header().Add("X-Pulsar-PROPERTY", `{"key":"trace-id","value":"abc"}`)
		w.Header().Add("X-Pulsar-PROPERTY", `"solo"`)
		_, _ = io.WriteString(w, "{}")
	}
	serve := func(positions map[string]http.HandlerFunc, handler http.HandlerFunc) (http.HandlerFunc, *[]recordedCall) {
		return recorder(func(w http.ResponseWriter, r *http.Request) {
			if h, ok := positions[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]]; ok {
				h(w, r)
				return
			}
			if handler != nil {
				handler(w, r)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"reason":"Position not found"}`)
		})
	}

	// Two readable entries, then an exhausted backlog.
	handler, calls := serve(map[string]http.HandlerFunc{"1": peeked, "2": peeked}, nil)
	s := newPulsarTestSession(t, handler)
	msgs, err := s.SubscriptionPeek("persistent", "iot-core", "sit", "t", "sub", 10)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("got %d messages, err %v", len(msgs), err)
	}
	if msgs[1].Position != 2 || msgs[1].MessageID != "12:34" || msgs[1].PublishTime != 1700000000000 || msgs[1].BatchSize != 3 {
		t.Fatalf("message: %+v", msgs[1])
	}
	if msgs[0].Payload != base64.StdEncoding.EncodeToString([]byte("{}")) {
		t.Fatalf("payload: %q", msgs[0].Payload)
	}
	if msgs[0].Properties["trace-id"] != "abc" {
		t.Fatalf("properties: %+v", msgs[0].Properties)
	}

	// Empty backlog: a 404 on the first position is an empty result, not an error.
	handler, _ = serve(nil, nil)
	s = newPulsarTestSession(t, handler)
	if msgs, err = s.SubscriptionPeek("persistent", "iot-core", "sit", "t", "sub", 10); err != nil || len(msgs) != 0 {
		t.Fatalf("empty backlog: got %d messages, err %v", len(msgs), err)
	}

	// An older broker refuses the ordinal spelling: the head is re-read as
	// "earliest".
	handler, calls = serve(map[string]http.HandlerFunc{"earliest": peeked}, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"reason":"Invalid position"}`)
	})
	s = newPulsarTestSession(t, handler)
	if msgs, err = s.SubscriptionPeek("persistent", "iot-core", "sit", "t", "sub", 10); err != nil || len(msgs) != 1 {
		t.Fatalf("legacy spelling: got %d messages, err %v", len(msgs), err)
	}
	if len(*calls) != 2 || !strings.HasSuffix((*calls)[1].Path, "/position/earliest") {
		t.Fatalf("calls: %+v", *calls)
	}
}

func TestPulsarCreateTopicRequests(t *testing.T) {
	handler, calls := recorder(nil)
	s := newPulsarTestSession(t, handler)
	base := "/admin/v2/persistent/iot-core/sit/t"

	if err := s.CreateTopic("persistent", "iot-core", "sit", "t", 3); err != nil {
		t.Fatalf("partitioned: %v", err)
	}
	if err := s.CreateTopic("persistent", "iot-core", "sit", "t", 0); err != nil {
		t.Fatalf("non-partitioned: %v", err)
	}
	want := []recordedCall{
		{"PUT", base + "/partitions", "createLocalTopicOnly=false", "3"},
		{"PUT", base, "", "{}"},
	}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("\n got %+v\nwant %+v", *calls, want)
	}

	*calls = nil
	if err := s.CreateTopic("persistent", "iot-core", "sit", "t-partition-0", 3); err == nil {
		t.Fatal("a partition child name must be refused")
	}
	if err := s.CreateTenant("bad/name", nil, nil); err == nil {
		t.Fatal("an invalid tenant name must be refused")
	}
	if len(*calls) != 0 {
		t.Fatalf("refused names must not reach the broker: %+v", *calls)
	}
}

func TestPulsarNamespacePolicies(t *testing.T) {
	policies := `{
	  "replication_clusters": ["pulsar-cluster"],
	  "backlog_quota_map": {"destination_storage": {"limit": 10485760, "policy": "consumer_backlog_eviction"}},
	  "topic_dispatch_rate": {"dispatchThrottlingRateInMsg": 100, "dispatchThrottlingRateInByte": 2048, "ratePeriodInSeconds": 1},
	  "max_producers_per_topic": 8, "max_consumers_per_topic": 0, "max_consumers_per_subscription": 5,
	  "retention_policies": [{"retentionTimeInMinutes": 60, "retentionSizeInMB": 1024}],
	  "deduplication_enabled": true, "message_ttl_in_seconds": 600,
	  "subscription_auth_mode": "Prefix",
	  "schema_auto_update_compatibility_strategy": "BACKWARD",
	  "schema_validation_enforced": false
	}`
	handler, calls := recorder(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/admin/v2/namespaces/iot-core/sit" {
			_, _ = io.WriteString(w, policies)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	s := newPulsarTestSession(t, handler)

	p, err := s.NamespacePolicies("iot-core", "sit")
	if err != nil {
		t.Fatalf("NamespacePolicies: %v", err)
	}
	want := PulsarNamespacePolicies{
		RetentionTimeMinutes:        60,
		RetentionSizeMb:             1024,
		MessageTtlSeconds:           600,
		BacklogQuotaLimitBytes:      10485760,
		BacklogQuotaPolicy:          "consumer_backlog_eviction",
		Deduplication:               true,
		MaxProducersPerTopic:        8,
		MaxConsumersPerSubscription: 5,
		DispatchMsgRate:             100,
		DispatchByteRate:            2048,
		DispatchPeriodSeconds:       1,
		SchemaCompatibility:         "BACKWARD",
		ReplicationClusters:         []string{"pulsar-cluster"},
		SubscriptionAuthMode:        "Prefix",
	}
	if !reflect.DeepEqual(*p, want) {
		t.Fatalf("\n got %+v\nwant %+v", *p, want)
	}

	base := "/admin/v2/namespaces/iot-core/sit"
	steps := []struct {
		name, key, value string
		want             recordedCall
	}{
		{"retention", "retention", `{"retentionTimeMinutes":60,"retentionSizeMb":1024}`,
			recordedCall{"POST", base + "/retention", "", `[{"retentionSizeInMB":1024,"retentionTimeInMinutes":60}]`}},
		{"ttl", "messageTtl", `600`, recordedCall{"POST", base + "/messageTTL", "", "600"}},
		{"quota", "backlogQuota", `{"limitBytes":1048576,"policy":"producer_exception"}`,
			recordedCall{"POST", base + "/backlogQuota", "backlogQuotaType=destination_storage", `{"limit":1048576,"policy":"producer_exception"}`}},
		{"quota removed", "backlogQuota", `{"limitBytes":0,"policy":"producer_exception"}`,
			recordedCall{"DELETE", base + "/backlogQuota", "backlogQuotaType=destination_storage", ""}},
		{"dedup", "deduplication", `true`, recordedCall{"POST", base + "/deduplication", "", "true"}},
		{"max producers", "maxProducersPerTopic", `5`, recordedCall{"POST", base + "/maxProducersPerTopic", "", "5"}},
		{"dispatch", "dispatchRate", `{"dispatchMsgRate":10,"dispatchByteRate":-1,"dispatchPeriodSeconds":1}`,
			recordedCall{"POST", base + "/dispatchRate", "", `{"dispatchThrottlingRateInByte":-1,"dispatchThrottlingRateInMsg":10,"ratePeriodInSeconds":1}`}},
		{"schema", "schemaCompatibility", `"Full"`, recordedCall{"PUT", base + "/schemaAutoUpdateCompatibilityStrategy", "", `"Full"`}},
		{"auth mode", "subscriptionAuthMode", `"None"`, recordedCall{"POST", base + "/subscriptionAuthMode", "", `"None"`}},
		{"replication", "replicationClusters", `["a"]`, recordedCall{"POST", base + "/replication", "", `["a"]`}},
	}
	for _, st := range steps {
		*calls = nil
		if err := s.SetNamespacePolicy("iot-core", "sit", st.key, st.value); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if len(*calls) != 1 || (*calls)[0] != st.want {
			t.Fatalf("%s:\n got %+v\nwant %+v", st.name, *calls, st.want)
		}
	}

	if err := s.SetNamespacePolicy("iot-core", "sit", "nope", `1`); err == nil {
		t.Fatal("an unknown policy key must be refused")
	}
}

func TestPulsarNamespaceBundleRequests(t *testing.T) {
	handler, calls := recorder(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/admin/v2/namespaces/iot-core/sit/bundles" {
			_, _ = io.WriteString(w, `{"boundaries":["0x00000000","0x40000000","0x80000000","0xc0000000","0xffffffff"],"numBundles":4}`)
		}
	})
	s := newPulsarTestSession(t, handler)

	bundles, err := s.NamespaceBundles("iot-core", "sit")
	if err != nil {
		t.Fatalf("NamespaceBundles: %v", err)
	}
	want := []string{"0x00000000_0x40000000", "0x40000000_0x80000000", "0x80000000_0xc0000000", "0xc0000000_0xffffffff"}
	if !reflect.DeepEqual(bundles, want) {
		t.Fatalf("\n got %q\nwant %q", bundles, want)
	}

	base, bundle := "/admin/v2/namespaces/iot-core/sit", "0x00000000_0x40000000"
	steps := []struct {
		name string
		do   func() error
		want recordedCall
	}{
		{"unload all", func() error { return s.NamespaceUnload("iot-core", "sit") },
			recordedCall{"PUT", base + "/unload", "", ""}},
		{"clear all", func() error { return s.NamespaceClearBacklog("iot-core", "sit") },
			recordedCall{"POST", base + "/clearBacklog", "", ""}},
		{"bundle unload", func() error { return s.NamespaceBundleUnload("iot-core", "sit", bundle) },
			recordedCall{"PUT", base + "/" + bundle + "/unload", "", ""}},
		{"bundle split", func() error { return s.NamespaceBundleSplit("iot-core", "sit", bundle) },
			recordedCall{"PUT", base + "/" + bundle + "/split", "unload=false", ""}},
		{"bundle clear", func() error { return s.NamespaceBundleClearBacklog("iot-core", "sit", bundle) },
			recordedCall{"POST", base + "/" + bundle + "/clearBacklog", "", ""}},
	}
	for _, st := range steps {
		*calls = nil
		if err := st.do(); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if len(*calls) != 1 || (*calls)[0] != st.want {
			t.Fatalf("%s:\n got %+v\nwant %+v", st.name, *calls, st.want)
		}
	}

	// A bundle name is a path segment: anything but a range is refused.
	*calls = nil
	for _, bad := range []string{"", "0x0_0x1/unload", "0x0_0x1 ", "a/b"} {
		if err := s.NamespaceBundleSplit("iot-core", "sit", bad); err == nil {
			t.Fatalf("bundle %q must be refused", bad)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("refused bundles must not reach the broker: %+v", *calls)
	}
}

func TestPulsarTenantRequests(t *testing.T) {
	handler, calls := recorder(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/admin/v2/tenants/iot-core" {
			_, _ = io.WriteString(w, `{"adminRoles":["admin","ops"],"allowedClusters":["pulsar-cluster"]}`)
		}
	})
	s := newPulsarTestSession(t, handler)

	info, err := s.TenantInfo("iot-core")
	if err != nil {
		t.Fatalf("TenantInfo: %v", err)
	}
	want := &PulsarTenantInfo{AdminRoles: []string{"admin", "ops"}, AllowedClusters: []string{"pulsar-cluster"}}
	if !reflect.DeepEqual(info, want) {
		t.Fatalf("\n got %+v\nwant %+v", *info, *want)
	}

	steps := []struct {
		name string
		do   func() error
		want recordedCall
	}{
		{"update", func() error { return s.UpdateTenant("iot-core", []string{"admin"}, []string{"pulsar-cluster", "dr"}) },
			recordedCall{"POST", "/admin/v2/tenants/iot-core", "", `{"adminRoles":["admin"],"allowedClusters":["pulsar-cluster","dr"]}`}},
		{"delete tenant", func() error { return s.DeleteTenant("iot-core") },
			recordedCall{"DELETE", "/admin/v2/tenants/iot-core", "", ""}},
		{"delete namespace", func() error { return s.DeleteNamespace("iot-core", "sit") },
			recordedCall{"DELETE", "/admin/v2/namespaces/iot-core/sit", "", ""}},
	}
	for _, st := range steps {
		*calls = nil
		if err := st.do(); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if len(*calls) != 1 || (*calls)[0] != st.want {
			t.Fatalf("%s:\n got %+v\nwant %+v", st.name, *calls, st.want)
		}
	}

	// A tenant without clusters and invalid names are refused before any
	// request: the broker would reject the update halfway.
	*calls = nil
	if err := s.UpdateTenant("iot-core", nil, nil); err == nil {
		t.Fatal("an update without clusters must be refused")
	}
	if err := s.DeleteTenant("bad/name"); err == nil {
		t.Fatal("an invalid tenant name must be refused")
	}
	if err := s.DeleteNamespace("iot-core", "a/b"); err == nil {
		t.Fatal("an invalid namespace name must be refused")
	}
	if len(*calls) != 0 {
		t.Fatalf("refused calls must not reach the broker: %+v", *calls)
	}
}

func TestPulsarTenantNamespacesSumsTopics(t *testing.T) {
	handler, _ := recorder(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/admin/v2/namespaces/iot-core":
			_, _ = io.WriteString(w, `["iot-core/prd","iot-core/sit"]`)
		case "/admin/v2/persistent/iot-core/sit":
			_, _ = io.WriteString(w, `["persistent://iot-core/sit/a-partition-0","persistent://iot-core/sit/a-partition-1"]`)
		case "/admin/v2/persistent/iot-core/sit/partitioned":
			_, _ = io.WriteString(w, `["persistent://iot-core/sit/a"]`)
		case "/admin/v2/persistent/iot-core/sit/a/partitioned-stats":
			if r.URL.Query().Get("perPartition") != "true" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, partitionedStatsFixture)
		case "/admin/v2/persistent/iot-core/prd":
			_, _ = io.WriteString(w, `["persistent://iot-core/prd/b"]`)
		case "/admin/v2/persistent/iot-core/prd/partitioned":
			_, _ = io.WriteString(w, `[]`)
		case "/admin/v2/persistent/iot-core/prd/b/stats":
			// A topic whose stats cannot be read.
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			// No non-persistent topics: the listing answers 404.
			if !strings.HasPrefix(r.URL.Path, "/admin/v2/non-persistent/iot-core/") {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"reason":"Namespace not found"}`)
		}
	})
	s := newPulsarTestSession(t, handler)

	rows, err := s.TenantNamespaces("iot-core")
	if err != nil {
		t.Fatalf("TenantNamespaces: %v", err)
	}
	want := []PulsarNamespaceRow{
		{Namespace: "prd", Topics: 1, StatsError: "stats unavailable"},
		{Namespace: "sit", Topics: 1, MsgRateIn: 3, MsgRateOut: 3, StorageSize: 150},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("\n got %+v\nwant %+v", rows, want)
	}
}

func TestPulsarSubscriptionPeekTopic(t *testing.T) {
	// Partition 0 has one entry, partition 1 cannot be read, partition 2 has
	// an empty backlog.
	handler, calls := recorder(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/t-partition-0/subscription/sub/position/1"):
			w.Header().Set("X-Pulsar-Message-ID", "5:0")
			_, _ = io.WriteString(w, "p0")
		case strings.HasSuffix(r.URL.Path, "/t-partition-0/subscription/sub/position/2"):
			w.WriteHeader(http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/t-partition-1/subscription/sub/position/earliest"):
			w.WriteHeader(http.StatusBadRequest)
		case strings.HasSuffix(r.URL.Path, "/t-partition-1/subscription/sub/position/1"):
			w.WriteHeader(http.StatusServiceUnavailable)
		case strings.HasSuffix(r.URL.Path, "/t-partition-2/subscription/sub/position/1"):
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s := newPulsarTestSession(t, handler)

	peeks, err := s.SubscriptionPeekTopic("persistent", "iot-core", "sit", "t", "sub", 3, 10)
	if err != nil {
		t.Fatalf("SubscriptionPeekTopic: %v", err)
	}
	if len(peeks) != 3 || peeks[0].Partition != 0 || peeks[1].Partition != 1 || peeks[2].Partition != 2 {
		t.Fatalf("partitions: %+v", peeks)
	}
	if len(peeks[0].Messages) != 1 || peeks[0].Messages[0].MessageID != "5:0" || len(peeks[1].Messages) != 0 || len(peeks[2].Messages) != 0 {
		t.Fatalf("messages: %+v", peeks)
	}
	// Every partition is read on its own partition-level topic.
	seen := map[string]bool{}
	for _, c := range *calls {
		seen[strings.SplitN(c.Path, "/subscription/", 2)[0]] = true
	}
	for _, p := range []string{"/t-partition-0", "/t-partition-1", "/t-partition-2"} {
		if !seen["/admin/v2/persistent/iot-core/sit"+p] {
			t.Fatalf("partition topic %s was not read: %+v", p, *calls)
		}
	}

	if _, err = s.SubscriptionPeekTopic("persistent", "iot-core", "sit", "t", "sub", 0, 10); err == nil {
		t.Fatal("a partition count of 0 must be refused")
	}
}

func TestPulsarTopicPermissionAndDeleteRequests(t *testing.T) {
	handler, calls := recorder(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/permissions") {
			_, _ = io.WriteString(w, `{"admin":["produce","consume","functions"],"reader":["consume"]}`)
		}
	})
	s := newPulsarTestSession(t, handler)
	const base = "/admin/v2/persistent/iot-core/sit/t"

	perms, err := s.TopicPermissions("persistent", "iot-core", "sit", "t")
	if err != nil {
		t.Fatalf("TopicPermissions: %v", err)
	}
	want := map[string][]string{"admin": {"produce", "consume", "functions"}, "reader": {"consume"}}
	if !reflect.DeepEqual(perms, want) {
		t.Fatalf("\n got %v\nwant %v", perms, want)
	}

	steps := []struct {
		name string
		do   func() error
		want recordedCall
	}{
		{"grant", func() error { return s.GrantTopicPermission("persistent", "iot-core", "sit", "t", "reader", []string{"consume", "produce"}) },
			recordedCall{"POST", base + "/permissions/reader", "", `["consume","produce"]`}},
		{"grant none", func() error { return s.GrantTopicPermission("persistent", "iot-core", "sit", "t", "reader", nil) },
			recordedCall{"POST", base + "/permissions/reader", "", `[]`}},
		{"revoke", func() error { return s.RevokeTopicPermission("persistent", "iot-core", "sit", "t", "reader") },
			recordedCall{"DELETE", base + "/permissions/reader", "", ""}},
		{"delete", func() error { return s.DeleteTopic("persistent", "iot-core", "sit", "t", false) },
			recordedCall{"DELETE", base, "", ""}},
		{"delete partitioned", func() error { return s.DeleteTopic("persistent", "iot-core", "sit", "t", true) },
			recordedCall{"DELETE", base + "/partitions", "", ""}},
	}
	for _, st := range steps {
		*calls = nil
		if err := st.do(); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if len(*calls) != 1 || (*calls)[0] != st.want {
			t.Fatalf("%s:\n got %+v\nwant %+v", st.name, *calls, st.want)
		}
	}

	// An unknown action or an empty role never reaches the broker.
	*calls = nil
	if err := s.GrantTopicPermission("persistent", "iot-core", "sit", "t", "reader", []string{"consume", "admin"}); err == nil {
		t.Fatal("an unknown action must be refused")
	}
	if err := s.GrantTopicPermission("persistent", "iot-core", "sit", "t", "", []string{"consume"}); err == nil {
		t.Fatal("an empty role must be refused")
	}
	if err := s.RevokeTopicPermission("persistent", "iot-core", "sit", "t", ""); err == nil {
		t.Fatal("an empty role must be refused")
	}
	if len(*calls) != 0 {
		t.Fatalf("refused calls must not reach the broker: %+v", *calls)
	}
}

func TestPulsarPureHelpers(t *testing.T) {
	indexes := map[string]int{
		"iot-control-ack-partition-0":  0,
		"iot-control-ack-partition-12": 12,
		"iot-control-ack":              -1,
		"iot-partition-x":              -1,
	}
	for in, want := range indexes {
		if got := pulsarPartitionIndex(in); got != want {
			t.Fatalf("pulsarPartitionIndex(%q) = %d, want %d", in, got, want)
		}
	}
	if pulsarDomain(true) != "persistent" || pulsarDomain(false) != "non-persistent" {
		t.Fatal("pulsarDomain")
	}
	boundaries := []string{"0x0", "0x4", "0x8", "0xc", "0xf"}
	if got := pulsarBundleRanges(boundaries, 4); len(got) != 4 || got[3] != "0xc_0xf" {
		t.Fatalf("pulsarBundleRanges: %q", got)
	}
	if got := pulsarBundleRanges(boundaries, 0); len(got) != 4 {
		t.Fatalf("pulsarBundleRanges without a count: %q", got)
	}
	if got := pulsarBundleRanges([]string{"0x0"}, 1); len(got) != 0 {
		t.Fatalf("a single boundary is no range: %q", got)
	}
	for _, ok := range []string{"iot-core", "prd", "t_1", "a.b", "T"} {
		if err := validateResourceName("topic", ok); err != nil {
			t.Fatalf("%q should be valid: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "a/b", "a b", "a:b", "中文"} {
		if err := validateResourceName("topic", bad); err == nil {
			t.Fatalf("%q should be refused", bad)
		}
	}
}
