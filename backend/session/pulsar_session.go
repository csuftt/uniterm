package session

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ys-ll/uniterm/backend/log"
)

// PulsarSession implements the Session interface for Pulsar connections.
// Phase 1 rides the broker's HTTP Admin REST API exclusively (the same
// surface pulsar-manager proves covers every management feature), so the
// session only needs an HTTP client + credential, not a binary-protocol
// connection. The produce/consume console (phase 2) will attach a
// pulsar-client-go client on the PulsarBinaryURL.
type PulsarSession struct {
	baseSession

	mu         sync.Mutex
	httpClient *http.Client
	adminURL   string
	token      string
	connected  bool

	// cfg is the connection config captured at Connect time — the message
	// browser/producer spins up short-lived pulsar-client-go clients that
	// need the binary URL + token from it.
	cfg ConnectionConfig
}

// NewPulsarSession creates a new PulsarSession with the given ID.
func NewPulsarSession(id string) *PulsarSession {
	return &PulsarSession{
		baseSession: baseSession{
			id:          id,
			sessionType: "pulsar",
			status:      StatusDisconnected,
		},
	}
}

// pulsarAdminBaseURL normalizes the admin service URL: it defaults a missing
// scheme to http and strips the trailing slash. An empty value falls back to
// the shared Host:Port fields.
func pulsarAdminBaseURL(config ConnectionConfig) (string, error) {
	raw := strings.TrimSpace(config.PulsarAdminURL)
	if raw == "" && config.Host != "" {
		if config.Port > 0 {
			raw = fmt.Sprintf("%s:%d", config.Host, config.Port)
		} else {
			raw = config.Host
		}
	}
	if raw == "" {
		return "", fmt.Errorf("pulsar: admin service URL is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("pulsar: invalid admin service URL %q", raw)
	}
	if u.Host == "" {
		return "", fmt.Errorf("pulsar: invalid admin service URL %q", raw)
	}
	return strings.TrimSuffix(raw, "/"), nil
}

// pulsarAdminClient builds the shared HTTP client: TLS with the system roots
// (skipping verification for self-signed brokers when requested). Admin
// lookups and topic requests answer 307 to the broker owning the resource;
// Go drops the Authorization header on a cross-host redirect, so it is
// restored here — otherwise every redirected call on a token-protected
// cluster would fail with 401.
func pulsarAdminClient(skipVerify bool, token string) *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: skipVerify},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if token != "" && req.Header.Get("Authorization") == "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			return nil
		},
	}
}

// Connect validates the admin URL + credential with the clusters list — the
// cheapest authenticated endpoint, and the one every panel view needs.
func (s *PulsarSession) Connect(config ConnectionConfig) error {
	log.Writef("[PulsarSession.Connect] id=%s", s.id)
	s.setStatus(StatusConnecting)

	base, err := pulsarAdminBaseURL(config)
	if err != nil {
		s.setStatus(StatusError)
		return err
	}
	if config.Name != "" {
		s.title = config.Name
	} else if u, perr := url.Parse(base); perr == nil {
		s.title = "pulsar:" + u.Host
	} else {
		s.title = "pulsar:" + base
	}

	s.mu.Lock()
	s.adminURL = base
	s.token = config.PulsarToken
	s.httpClient = pulsarAdminClient(config.PulsarSkipVerify, config.PulsarToken)
	s.cfg = config
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var clusters []string
	if err := s.getJSON(ctx, "/admin/v2/clusters", &clusters); err != nil {
		log.Writef("[PulsarSession.Connect] probe failed: %v", err)
		s.setStatus(StatusError)
		return err
	}
	log.Writef("[PulsarSession.Connect] connected successfully (%d clusters)", len(clusters))

	s.mu.Lock()
	s.connected = true
	s.mu.Unlock()
	s.setStatus(StatusConnected)
	return nil
}

// Disconnect drops the HTTP client.
func (s *PulsarSession) Disconnect() error {
	s.mu.Lock()
	s.connected = false
	s.httpClient = nil
	s.mu.Unlock()
	s.setStatus(StatusDisconnected)
	return nil
}

func (s *PulsarSession) IsConnected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected && s.httpClient != nil
}

// Non-terminal panel kinds keep the Session interface no-ops (mirrors Redis).
func (s *PulsarSession) Write(data []byte) error { return nil }

func (s *PulsarSession) Resize(cols, rows int) error { return nil }

// getJSON issues an authenticated GET and decodes the JSON body into out.
// Pulsar admin REST reports failures as {"reason": "..."} with a 4xx/5xx
// status; the reason is surfaced so the panel shows the broker's own words.
func (s *PulsarSession) getJSON(ctx context.Context, path string, out any) error {
	return s.doJSON(ctx, http.MethodGet, path, nil, out)
}

// ---------- admin data structures (serialized to the frontend) ----------

// PulsarTopicInfo is one topic in the namespace tree. Partitioned topics
// carry the partition count derived from their -partition-N children.
type PulsarTopicInfo struct {
	Name        string `json:"name"`
	Persistent  bool   `json:"persistent"`
	Partitioned bool   `json:"partitioned"`
	Partitions  int    `json:"partitions"`
}

// PulsarProducerStats is one active producer on a partition of a topic.
type PulsarProducerStats struct {
	ProducerName    string  `json:"producerName"`
	AvgMsgSize      float64 `json:"avgMsgSize"`
	Address         string  `json:"address"`
	ConnectedSince  string  `json:"connectedSince"`
	MsgRateIn       float64 `json:"msgRateIn"`
	MsgThroughputIn float64 `json:"msgThroughputIn"`
}

// Clusters lists the replication clusters registered on the target.
func (s *PulsarSession) Clusters() ([]string, error) {
	var clusters []string
	if err := s.getJSON(context.Background(), "/admin/v2/clusters", &clusters); err != nil {
		return nil, err
	}
	sort.Strings(clusters)
	return clusters, nil
}

// PulsarBrokerInfo describes one active broker in a cluster.
type PulsarBrokerInfo struct {
	WebURL    string   `json:"webUrl,omitempty"`
	BinaryURL string   `json:"binaryUrl,omitempty"`
	Protocols []string `json:"protocols,omitempty"`
}

// PulsarClusterInfo is one replication cluster with its endpoints and the
// brokers currently registered on it (the cluster overview tab).
type PulsarClusterInfo struct {
	Name             string             `json:"name"`
	ServiceURL       string             `json:"serviceUrl,omitempty"`
	BrokerServiceURL string             `json:"brokerServiceUrl,omitempty"`
	Brokers          []PulsarBrokerInfo `json:"brokers"`
}

// ClusterInfos builds the per-cluster overview: cluster endpoints plus the
// active broker list. A failing per-cluster sub-call degrades that row
// instead of failing the whole overview.
func (s *PulsarSession) ClusterInfos() ([]PulsarClusterInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	names, err := s.Clusters()
	if err != nil {
		return nil, err
	}
	out := make([]PulsarClusterInfo, 0, len(names))
	for _, name := range names {
		info := PulsarClusterInfo{Name: name}
		var cd struct {
			ServiceURL       string `json:"serviceUrl"`
			BrokerServiceURL string `json:"brokerServiceUrl"`
		}
		if err := s.getJSON(ctx, "/admin/v2/clusters/"+url.PathEscape(name), &cd); err == nil {
			info.ServiceURL = cd.ServiceURL
			info.BrokerServiceURL = cd.BrokerServiceURL
		} else {
			log.Writef("[PulsarSession] cluster detail %s: %v", name, err)
		}
		var brokers []struct {
			WebURL    string   `json:"webServiceUrl"`
			BinaryURL string   `json:"pulsarServiceUrl"`
			Protocols []string `json:"protocols"`
		}
		if err := s.getJSON(ctx, "/admin/v2/brokers/"+url.PathEscape(name), &brokers); err == nil {
			for _, b := range brokers {
				info.Brokers = append(info.Brokers, PulsarBrokerInfo{WebURL: b.WebURL, BinaryURL: b.BinaryURL, Protocols: b.Protocols})
			}
		} else {
			// Some custom admin layers return the broker list as a plain
			// array of web-service URL strings (observed on a production
			// environment: ["http://host:8080", ...]). Degrade gracefully.
			var brokerURLs []string
			if err2 := s.getJSON(ctx, "/admin/v2/brokers/"+url.PathEscape(name), &brokerURLs); err2 == nil {
				for _, u := range brokerURLs {
					info.Brokers = append(info.Brokers, PulsarBrokerInfo{WebURL: u})
				}
			} else {
				log.Writef("[PulsarSession] brokers list %s: %v / %v", name, err, err2)
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// Tenants lists the tenant names on the target.
func (s *PulsarSession) Tenants() ([]string, error) {
	var tenants []string
	if err := s.getJSON(context.Background(), "/admin/v2/tenants", &tenants); err != nil {
		return nil, err
	}
	sort.Strings(tenants)
	return tenants, nil
}

// Namespaces lists the namespaces under a tenant as "tenant/ns" strings.
func (s *PulsarSession) Namespaces(tenant string) ([]string, error) {
	var namespaces []string
	path := fmt.Sprintf("/admin/v2/namespaces/%s", url.PathEscape(tenant))
	if err := s.getJSON(context.Background(), path, &namespaces); err != nil {
		return nil, err
	}
	sort.Strings(namespaces)
	return namespaces, nil
}

// pulsarListRaw fetches a topics-under-namespace listing and decodes either
// the plain List<String> form or, for newer brokers, an object wrapper.
func (s *PulsarSession) pulsarListRaw(ctx context.Context, path string) ([]string, error) {
	var names []string
	if err := s.getJSON(ctx, path, &names); err != nil {
		return nil, err
	}
	return names, nil
}

// Topics returns every topic in a namespace (persistent + non-persistent).
// The plain listing already includes partitioned children as
// "-partition-N" entries, so partition counts are derived the same way
// pulsar-manager derives them: group children by their base topic.
func (s *PulsarSession) Topics(tenant, ns string) ([]PulsarTopicInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	escTenant, escNs := url.PathEscape(tenant), url.PathEscape(ns)
	persistent, err := s.pulsarListRaw(ctx, fmt.Sprintf("/admin/v2/persistent/%s/%s", escTenant, escNs))
	if err != nil {
		return nil, err
	}
	nonPersistent, err := s.pulsarListRaw(ctx, fmt.Sprintf("/admin/v2/non-persistent/%s/%s", escTenant, escNs))
	if err != nil {
		// Older brokers may 404 on the non-persistent listing when the
		// namespace has none; treat "not found" as an empty list.
		if !strings.Contains(err.Error(), "HTTP 404") {
			return nil, err
		}
		nonPersistent = nil
	}
	// Partitioned base names (persistent domain only lists children, so the
	// base topic itself never appears in the plain listing).
	partitioned := map[string]bool{}
	var partitionedNames []string
	if err := s.getJSON(ctx, fmt.Sprintf("/admin/v2/persistent/%s/%s/partitioned", escTenant, escNs), &partitionedNames); err != nil {
		if !strings.Contains(err.Error(), "HTTP 404") {
			return nil, err
		}
	}
	for _, name := range partitionedNames {
		partitioned[pulsarLocalName(name)] = true
	}

	// Non-partitioned persistent topics + every partition child.
	byLocal := map[string]*PulsarTopicInfo{}
	var order []string
	add := func(raw string, persistent bool) {
		local := pulsarLocalName(raw)
		if base := pulsarPartitionBase(local); base != "" {
			// Child of a partitioned topic: bump the base's count.
			if _, ok := byLocal[base]; !ok {
				byLocal[base] = &PulsarTopicInfo{Name: base, Persistent: persistent, Partitioned: true}
				order = append(order, base)
			}
			byLocal[base].Partitions++
			return
		}
		if _, ok := byLocal[local]; !ok {
			byLocal[local] = &PulsarTopicInfo{Name: local, Persistent: persistent}
			order = append(order, local)
		}
	}
	for _, raw := range persistent {
		add(raw, true)
	}
	for _, raw := range nonPersistent {
		add(raw, false)
	}
	// Partitioned topics with zero children still deserve a row.
	for name := range partitioned {
		if _, ok := byLocal[name]; !ok {
			byLocal[name] = &PulsarTopicInfo{Name: name, Persistent: true, Partitioned: true}
			order = append(order, name)
		} else {
			byLocal[name].Partitioned = true
		}
	}

	sort.Strings(order)
	out := make([]PulsarTopicInfo, 0, len(order))
	for _, name := range order {
		out = append(out, *byLocal[name])
	}
	return out, nil
}

// PulsarNamespaceTopics groups one namespace's topics for the resource tree.
type PulsarNamespaceTopics struct {
	Namespace string            `json:"ns"`
	Topics    []PulsarTopicInfo `json:"topics"`
}

// PulsarTenantTree is one tenant with its namespaces and their topics — the
// full resource tree payload. Search / expand-collapse run locally on this
// snapshot, so the panel fetches it once instead of walking it lazily.
type PulsarTenantTree struct {
	Tenant     string                  `json:"tenant"`
	Namespaces []PulsarNamespaceTopics `json:"namespaces"`
}

// ResourceTree enumerates tenants → namespaces → topics with bounded
// concurrency (8 tenants at a time). Hard caps keep a pathological
// environment from flooding the panel. Per-namespace failures degrade that
// namespace to an empty topic list instead of failing the whole tree.
func (s *PulsarSession) ResourceTree() ([]PulsarTenantTree, error) {
	tenants, err := s.Tenants()
	if err != nil {
		return nil, err
	}
	if len(tenants) > 300 {
		tenants = tenants[:300]
	}
	out := make([]PulsarTenantTree, len(tenants))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, tenant := range tenants {
		wg.Add(1)
		go func(idx int, tenant string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			tree := PulsarTenantTree{Tenant: tenant}
			nss, err := s.Namespaces(tenant)
			if err != nil {
				log.Writef("[PulsarSession] resource tree namespaces %s: %v", tenant, err)
				out[idx] = tree
				return
			}
			if len(nss) > 200 {
				nss = nss[:200]
			}
			tree.Namespaces = make([]PulsarNamespaceTopics, 0, len(nss))
			for _, full := range nss {
				ns := full
				if j := strings.Index(full, "/"); j >= 0 {
					ns = full[j+1:]
				}
				nt := PulsarNamespaceTopics{Namespace: ns}
				topics, err := s.Topics(tenant, ns)
				if err != nil {
					log.Writef("[PulsarSession] resource tree topics %s/%s: %v", tenant, ns, err)
				} else {
					if len(topics) > 1000 {
						topics = topics[:1000]
					}
					nt.Topics = topics
				}
				tree.Namespaces = append(tree.Namespaces, nt)
			}
			out[idx] = tree
		}(i, tenant)
	}
	wg.Wait()
	return out, nil
}

// pulsarLocalName reduces any topic reference the broker may return to the
// bare local topic name. Brokers (and proxy layers) have been observed to
// return "persistent://tenant/ns/topic", "tenant/ns/topic" or a bare local
// name depending on version — topic names never contain "/", so the last
// path segment is the local name in every form.
func pulsarLocalName(raw string) string {
	if idx := strings.LastIndex(raw, "/"); idx >= 0 {
		return raw[idx+1:]
	}
	return raw
}

// pulsarPartitionBase splits "topic-partition-0" into its base topic;
// empty when raw is not a partition child.
func pulsarPartitionBase(raw string) string {
	const suffix = "-partition-"
	idx := strings.LastIndex(raw, suffix)
	if idx < 0 {
		return ""
	}
	num := raw[idx+len(suffix):]
	if num == "" {
		return ""
	}
	for _, r := range num {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return raw[:idx]
}
