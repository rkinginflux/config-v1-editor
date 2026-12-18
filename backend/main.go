package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	defaultNamespace     = "v1-enterprise"
	defaultMetaCM        = "influxdb-enterprise-v1-meta"
	defaultDataCM        = "influxdb-enterprise-v1-data"
	defaultMetaKey       = "influxdb-meta.conf"
	defaultDataKey       = "influxdb.conf"
	defaultMetaSTS       = "influxdb-enterprise-v1-meta"
	defaultDataSTS       = "influxdb-enterprise-v1-data"
	defaultLicenseSecret = "influxdb-license"
)

type Setting struct {
	Section string `json:"section"`
	Key     string `json:"key"`
	Value   string `json:"value"`
	RawLine string `json:"-"`
}

type ConfigSection struct {
	Name     string    `json:"name"`
	Settings []Setting `json:"settings"`
}

type SchemaSetting struct {
	Scope       string `json:"scope"`
	Section     string `json:"section"`
	Key         string `json:"key"`
	Type        string `json:"type"`
	Default     string `json:"default"`
	Description string `json:"description"`
	Env         string `json:"env,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
	HighImpact  bool   `json:"highImpact,omitempty"`
}

type SchemaDoc struct {
	Version       string          `json:"version"`
	GeneratedFrom string          `json:"generatedFrom"`
	Settings      []SchemaSetting `json:"settings"`
}

type PreflightFinding struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Section  string `json:"section"`
	Key      string `json:"key"`
	Message  string `json:"message"`
}

type AppTargets struct {
	Namespace       string `json:"namespace"`
	MetaConfigMap   string `json:"metaConfigMap"`
	DataConfigMap   string `json:"dataConfigMap"`
	MetaConfigKey   string `json:"metaConfigKey"`
	DataConfigKey   string `json:"dataConfigKey"`
	MetaStatefulSet string `json:"metaStatefulSet"`
	DataStatefulSet string `json:"dataStatefulSet"`
}

type ReindexNode struct {
	Ordinal  int    `json:"ordinal"`
	PodName  string `json:"podName"`
	Phase    string `json:"phase"`
	Ready    bool   `json:"ready"`
	Node     string `json:"node"`
	PVC      string `json:"pvc"`
	PVCFound bool   `json:"pvcFound"`
}

type ReindexCheck struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type ReindexStatus struct {
	Namespace        string            `json:"namespace"`
	StatefulSet      string            `json:"statefulSet"`
	Replicas         int               `json:"replicas"`
	ReadyReplicas    int               `json:"readyReplicas"`
	Image            string            `json:"image"`
	DataDir          string            `json:"dataDir"`
	WalDir           string            `json:"walDir"`
	VolumeMountPath  string            `json:"volumeMountPath"`
	DataRelativePath string            `json:"dataRelativePath"`
	WalRelativePath  string            `json:"walRelativePath"`
	Config           map[string]string `json:"config"`
	Nodes            []ReindexNode     `json:"nodes"`
	Checks           []ReindexCheck    `json:"checks"`
	GeneratedAt      string            `json:"generatedAt"`
}

type ReindexRunRequest struct {
	Confirmation string `json:"confirmation"`
	CleanIndexes bool   `json:"cleanIndexes"`
}

type ReindexJobNode struct {
	Ordinal int    `json:"ordinal"`
	PVC     string `json:"pvc"`
	PodName string `json:"podName"`
	State   string `json:"state"`
	Message string `json:"message"`
	Logs    string `json:"logs"`
}

type ReindexJob struct {
	ID               string           `json:"id"`
	State            string           `json:"state"`
	Phase            string           `json:"phase"`
	Message          string           `json:"message"`
	Error            string           `json:"error,omitempty"`
	StartedAt        string           `json:"startedAt"`
	FinishedAt       string           `json:"finishedAt,omitempty"`
	OriginalReplicas int              `json:"originalReplicas"`
	CleanIndexes     bool             `json:"cleanIndexes"`
	Nodes            []ReindexJobNode `json:"nodes"`
}

var (
	reindexJobMu sync.Mutex
	reindexJob   *ReindexJob
)

type K8sConnection struct {
	Mode          string
	APIServer     string
	Token         string
	CAData        []byte
	InsecureTLS   bool
	ClientCert    *tls.Certificate
	ContextName   string
	Targets       AppTargets
	Connected     bool
	LastTestError string
}

type ConnectionRequest struct {
	Mode            string `json:"mode"`
	Kubeconfig      string `json:"kubeconfig"`
	Context         string `json:"context"`
	Namespace       string `json:"namespace"`
	MetaConfigMap   string `json:"metaConfigMap"`
	DataConfigMap   string `json:"dataConfigMap"`
	MetaConfigKey   string `json:"metaConfigKey"`
	DataConfigKey   string `json:"dataConfigKey"`
	MetaStatefulSet string `json:"metaStatefulSet"`
	DataStatefulSet string `json:"dataStatefulSet"`
	InsecureTLS     *bool  `json:"insecureTLS"`
}

type kubeconfigFile struct {
	CurrentContext string `yaml:"current-context"`
	Clusters       []struct {
		Name    string `yaml:"name"`
		Cluster struct {
			Server                   string `yaml:"server"`
			CertificateAuthorityData string `yaml:"certificate-authority-data"`
			CertificateAuthority     string `yaml:"certificate-authority"`
			InsecureSkipTLSVerify    bool   `yaml:"insecure-skip-tls-verify"`
		} `yaml:"cluster"`
	} `yaml:"clusters"`
	Users []struct {
		Name string `yaml:"name"`
		User struct {
			Token                 string `yaml:"token"`
			ClientCertificateData string `yaml:"client-certificate-data"`
			ClientKeyData         string `yaml:"client-key-data"`
			ClientCertificate     string `yaml:"client-certificate"`
			ClientKey             string `yaml:"client-key"`
		} `yaml:"user"`
	} `yaml:"users"`
	Contexts []struct {
		Name    string `yaml:"name"`
		Context struct {
			Cluster   string `yaml:"cluster"`
			User      string `yaml:"user"`
			Namespace string `yaml:"namespace"`
		} `yaml:"context"`
	} `yaml:"contexts"`
}

var (
	connMu          sync.RWMutex
	currentConn     *K8sConnection
	pendingMu       sync.Mutex
	pendingChanges  = map[string]map[string]string{}
	inClusterToken  string
	inClusterCAData []byte
	schemaMu        sync.RWMutex
	settingsSchema  SchemaDoc
)

var influxDurationTokenRE = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)(ns|us|µs|u|ms|s|m|h|d|w)`)

func withDefaults(req ConnectionRequest) AppTargets {
	t := AppTargets{
		Namespace:       firstNonEmpty(req.Namespace, defaultNamespace),
		MetaConfigMap:   firstNonEmpty(req.MetaConfigMap, defaultMetaCM),
		DataConfigMap:   firstNonEmpty(req.DataConfigMap, defaultDataCM),
		MetaConfigKey:   firstNonEmpty(req.MetaConfigKey, defaultMetaKey),
		DataConfigKey:   firstNonEmpty(req.DataConfigKey, defaultDataKey),
		MetaStatefulSet: firstNonEmpty(req.MetaStatefulSet, defaultMetaSTS),
		DataStatefulSet: firstNonEmpty(req.DataStatefulSet, defaultDataSTS),
	}
	return t
}

func firstNonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func parseINI(raw string) []ConfigSection {
	var sections []ConfigSection
	var currentSection string
	sectionIndex := map[string]int{}

	lines := strings.Split(raw, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			currentSection = trimmed[1 : len(trimmed)-1]
			if _, exists := sectionIndex[currentSection]; !exists {
				sections = append(sections, ConfigSection{Name: currentSection})
				sectionIndex[currentSection] = len(sections) - 1
			}
			continue
		}

		eqIdx := strings.Index(line, "=")
		if eqIdx < 0 {
			continue
		}

		if currentSection == "" {
			currentSection = "global"
			if _, exists := sectionIndex["global"]; !exists {
				sections = append([]ConfigSection{{Name: "global"}}, sections...)
				sectionIndex = map[string]int{}
				for i, s := range sections {
					sectionIndex[s.Name] = i
				}
			}
		}

		key := strings.TrimSpace(line[:eqIdx])
		value := strings.Trim(strings.TrimSpace(line[eqIdx+1:]), "\"")
		idx := sectionIndex[currentSection]
		sections[idx].Settings = append(sections[idx].Settings, Setting{
			Section: currentSection,
			Key:     key,
			Value:   value,
			RawLine: line,
		})
	}

	return sections
}

func loadSettingsSchema() error {
	paths := []string{"settings_schema.json", "backend/settings_schema.json", "/app/settings_schema.json"}
	var lastErr error
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			lastErr = err
			continue
		}
		var doc SchemaDoc
		if err := json.Unmarshal(b, &doc); err != nil {
			lastErr = err
			continue
		}
		schemaMu.Lock()
		settingsSchema = doc
		schemaMu.Unlock()
		log.Printf("loaded settings schema from %s with %d settings", p, len(doc.Settings))
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("settings schema not found")
}

func getSchemaSetting(configType, section, key string) (SchemaSetting, bool) {
	schemaMu.RLock()
	defer schemaMu.RUnlock()
	for _, set := range settingsSchema.Settings {
		if set.Section != section || set.Key != key {
			continue
		}
		if set.Scope == "both" || set.Scope == configType {
			return set, true
		}
	}
	return SchemaSetting{}, false
}

func listSchemaSettings(configType string) []SchemaSetting {
	schemaMu.RLock()
	defer schemaMu.RUnlock()
	out := make([]SchemaSetting, 0, len(settingsSchema.Settings))
	for _, set := range settingsSchema.Settings {
		if set.Scope == "both" || set.Scope == configType {
			out = append(out, set)
		}
	}
	return out
}

func normalizeDurationForParse(value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return v
	}
	return strings.TrimSpace(influxDurationTokenRE.ReplaceAllString(v, `${1}${2} `))
}

func validateValueByType(vType, value string) error {
	v := strings.TrimSpace(value)
	switch vType {
	case "bool":
		if v != "true" && v != "false" {
			return fmt.Errorf("must be true or false")
		}
	case "int", "bytes":
		if _, err := strconv.ParseInt(v, 10, 64); err != nil {
			return fmt.Errorf("must be an integer")
		}
	case "duration":
		n := normalizeDurationForParse(v)
		if _, err := time.ParseDuration(n); err != nil {
			return fmt.Errorf("must be a valid duration (examples: 500ms, 10s, 5m, 1h30m, 7d)")
		}
	case "string":
		// any value allowed
	default:
		// unknown type: skip strict validation
	}
	return nil
}

func validateSetting(configType, section, key, value string) (SchemaSetting, error) {
	set, found := getSchemaSetting(configType, section, key)
	if !found {
		return SchemaSetting{}, fmt.Errorf("setting [%s].%s is not in schema for %s nodes", section, key, configType)
	}
	if err := validateValueByType(set.Type, value); err != nil {
		return set, fmt.Errorf("invalid value for [%s].%s: %w", section, key, err)
	}
	return set, nil
}

func buildHighImpactFinding(set SchemaSetting, value string) PreflightFinding {
	v := strings.TrimSpace(value)
	f := PreflightFinding{
		Severity: "warn",
		Code:     "HIGH_IMPACT_CHANGE",
		Section:  set.Section,
		Key:      set.Key,
		Message:  fmt.Sprintf("[%s].%s is high-impact: review restart plan and rollback path before apply", set.Section, set.Key),
	}
	if set.Key == "license-key" || set.Key == "license-path" {
		if v != "" {
			f.Code = "LICENSE_CHANGE"
			f.Severity = "critical"
			f.Message = fmt.Sprintf("[%s].%s changes license behavior: verify key/path exclusivity and coordinated node rollout", set.Section, set.Key)
		}
		return f
	}
	if set.Key == "auth-enabled" {
		f.Code = "AUTH_CHANGE"
		f.Severity = "critical"
		f.Message = fmt.Sprintf("[%s].%s affects authentication: ensure admin/user credentials and client auth settings are ready", set.Section, set.Key)
		return f
	}
	if strings.Contains(set.Key, "https") || strings.Contains(set.Key, "tls") {
		f.Code = "TLS_CHANGE"
		f.Severity = "critical"
		f.Message = fmt.Sprintf("[%s].%s affects TLS/certs: bad values can break inter-node or client connectivity", set.Section, set.Key)
		return f
	}
	if strings.Contains(set.Key, "shared-secret") {
		f.Code = "SECRET_CHANGE"
		f.Severity = "critical"
		f.Message = fmt.Sprintf("[%s].%s changes shared secrets: all participating nodes/services must match", set.Section, set.Key)
		return f
	}
	return f
}

func getConnection() (*K8sConnection, error) {
	connMu.RLock()
	defer connMu.RUnlock()
	if currentConn == nil {
		return nil, errors.New("no Kubernetes connection configured")
	}
	copyConn := *currentConn
	return &copyConn, nil
}

func saveConnection(conn *K8sConnection) {
	connMu.Lock()
	defer connMu.Unlock()
	currentConn = conn
}

func httpClientFromConn(conn *K8sConnection) *http.Client {
	tlsConfig := &tls.Config{InsecureSkipVerify: conn.InsecureTLS}

	if len(conn.CAData) > 0 {
		pool := x509.NewCertPool()
		if pool.AppendCertsFromPEM(conn.CAData) {
			tlsConfig.RootCAs = pool
		}
	}
	if conn.ClientCert != nil {
		tlsConfig.Certificates = []tls.Certificate{*conn.ClientCert}
	}

	return &http.Client{Transport: &http.Transport{TLSClientConfig: tlsConfig}, Timeout: 20 * time.Second}
}

func k8sRequest(conn *K8sConnection, method, path string, body []byte) ([]byte, int, error) {
	url := strings.TrimRight(conn.APIServer, "/") + path
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	if strings.TrimSpace(conn.Token) != "" {
		req.Header.Set("Authorization", "Bearer "+conn.Token)
	}
	if method == http.MethodPatch {
		req.Header.Set("Content-Type", "application/strategic-merge-patch+json")
	} else {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpClientFromConn(conn).Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("k8s request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode >= 400 {
		return nil, resp.StatusCode, fmt.Errorf("k8s API error %d: %s", resp.StatusCode, string(respBody))
	}
	return respBody, resp.StatusCode, nil
}

func getConfigMap(conn *K8sConnection, name string) (map[string]string, error) {
	path := fmt.Sprintf("/api/v1/namespaces/%s/configmaps/%s", conn.Targets.Namespace, name)
	body, _, err := k8sRequest(conn, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var cm struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(body, &cm); err != nil {
		return nil, fmt.Errorf("failed to parse ConfigMap: %w", err)
	}
	return cm.Data, nil
}

func updateConfigMap(conn *K8sConnection, name string, data map[string]string) error {
	path := fmt.Sprintf("/api/v1/namespaces/%s/configmaps/%s", conn.Targets.Namespace, name)
	patchPayload := map[string]interface{}{"data": data}
	body, _ := json.Marshal(patchPayload)
	_, _, err := k8sRequest(conn, http.MethodPatch, path, body)
	return err
}

func buildInClusterConnection(req ConnectionRequest) (*K8sConnection, error) {
	if strings.TrimSpace(inClusterToken) == "" {
		return nil, errors.New("in-cluster service account token not available")
	}
	targets := withDefaults(req)
	conn := &K8sConnection{
		Mode:        "in-cluster",
		APIServer:   "https://kubernetes.default.svc",
		Token:       inClusterToken,
		CAData:      inClusterCAData,
		InsecureTLS: req.InsecureTLS != nil && *req.InsecureTLS,
		Targets:     targets,
		Connected:   false,
	}
	return conn, nil
}

func decodeB64(name, value string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return nil, fmt.Errorf("invalid %s: %w", name, err)
	}
	return decoded, nil
}

func buildKubeconfigConnection(req ConnectionRequest) (*K8sConnection, []string, string, error) {
	if strings.TrimSpace(req.Kubeconfig) == "" {
		return nil, nil, "", errors.New("kubeconfig is required")
	}
	var kc kubeconfigFile
	if err := yaml.Unmarshal([]byte(req.Kubeconfig), &kc); err != nil {
		return nil, nil, "", fmt.Errorf("failed to parse kubeconfig YAML: %w", err)
	}
	if len(kc.Contexts) == 0 {
		return nil, nil, "", errors.New("kubeconfig has no contexts")
	}
	contexts := make([]string, 0, len(kc.Contexts))
	for _, c := range kc.Contexts {
		contexts = append(contexts, c.Name)
	}
	sort.Strings(contexts)

	selectedContext := strings.TrimSpace(req.Context)
	if selectedContext == "" {
		selectedContext = strings.TrimSpace(kc.CurrentContext)
	}
	if selectedContext == "" {
		selectedContext = kc.Contexts[0].Name
	}

	contextMap := map[string]struct {
		Cluster   string
		User      string
		Namespace string
	}{}
	for _, c := range kc.Contexts {
		contextMap[c.Name] = struct {
			Cluster   string
			User      string
			Namespace string
		}{Cluster: c.Context.Cluster, User: c.Context.User, Namespace: c.Context.Namespace}
	}
	selected, ok := contextMap[selectedContext]
	if !ok {
		return nil, contexts, selectedContext, fmt.Errorf("context %q not found", selectedContext)
	}

	clusterMap := map[string]struct {
		Server                string
		CAData                string
		CAFile                string
		InsecureSkipTLSVerify bool
	}{}
	for _, c := range kc.Clusters {
		clusterMap[c.Name] = struct {
			Server                string
			CAData                string
			CAFile                string
			InsecureSkipTLSVerify bool
		}{
			Server:                c.Cluster.Server,
			CAData:                c.Cluster.CertificateAuthorityData,
			CAFile:                c.Cluster.CertificateAuthority,
			InsecureSkipTLSVerify: c.Cluster.InsecureSkipTLSVerify,
		}
	}
	cluster, ok := clusterMap[selected.Cluster]
	if !ok {
		return nil, contexts, selectedContext, fmt.Errorf("cluster %q not found for context %q", selected.Cluster, selectedContext)
	}

	userMap := map[string]struct {
		Token          string
		ClientCertData string
		ClientKeyData  string
		ClientCertFile string
		ClientKeyFile  string
	}{}
	for _, u := range kc.Users {
		userMap[u.Name] = struct {
			Token          string
			ClientCertData string
			ClientKeyData  string
			ClientCertFile string
			ClientKeyFile  string
		}{
			Token:          u.User.Token,
			ClientCertData: u.User.ClientCertificateData,
			ClientKeyData:  u.User.ClientKeyData,
			ClientCertFile: u.User.ClientCertificate,
			ClientKeyFile:  u.User.ClientKey,
		}
	}
	user, ok := userMap[selected.User]
	if !ok {
		return nil, contexts, selectedContext, fmt.Errorf("user %q not found for context %q", selected.User, selectedContext)
	}

	if strings.TrimSpace(cluster.Server) == "" {
		return nil, contexts, selectedContext, errors.New("selected kubeconfig cluster has empty server URL")
	}

	targets := withDefaults(req)
	if strings.TrimSpace(req.Namespace) == "" {
		targets.Namespace = firstNonEmpty(selected.Namespace, defaultNamespace)
	}

	conn := &K8sConnection{
		Mode:        "kubeconfig",
		APIServer:   strings.TrimSpace(cluster.Server),
		Token:       strings.TrimSpace(user.Token),
		ContextName: selectedContext,
		Targets:     targets,
		Connected:   false,
		InsecureTLS: cluster.InsecureSkipTLSVerify,
	}

	if req.InsecureTLS != nil {
		conn.InsecureTLS = *req.InsecureTLS
	}

	if strings.TrimSpace(cluster.CAData) != "" {
		ca, err := decodeB64("certificate-authority-data", cluster.CAData)
		if err != nil {
			return nil, contexts, selectedContext, err
		}
		conn.CAData = ca
	} else if strings.TrimSpace(cluster.CAFile) != "" {
		return nil, contexts, selectedContext, errors.New("kubeconfig uses certificate-authority file path; paste kubeconfig with inline certificate-authority-data")
	}

	if strings.TrimSpace(user.ClientCertData) != "" || strings.TrimSpace(user.ClientKeyData) != "" {
		if strings.TrimSpace(user.ClientCertData) == "" || strings.TrimSpace(user.ClientKeyData) == "" {
			return nil, contexts, selectedContext, errors.New("kubeconfig requires both client-certificate-data and client-key-data")
		}
		certPEM, err := decodeB64("client-certificate-data", user.ClientCertData)
		if err != nil {
			return nil, contexts, selectedContext, err
		}
		keyPEM, err := decodeB64("client-key-data", user.ClientKeyData)
		if err != nil {
			return nil, contexts, selectedContext, err
		}
		cert, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, contexts, selectedContext, fmt.Errorf("invalid client cert/key pair: %w", err)
		}
		conn.ClientCert = &cert
	} else if strings.TrimSpace(user.ClientCertFile) != "" || strings.TrimSpace(user.ClientKeyFile) != "" {
		return nil, contexts, selectedContext, errors.New("kubeconfig uses client cert/key file paths; paste kubeconfig with inline client-certificate-data and client-key-data")
	}

	if strings.TrimSpace(conn.Token) == "" && conn.ClientCert == nil {
		return nil, contexts, selectedContext, errors.New("selected kubeconfig user has neither token nor client certificate credentials")
	}

	return conn, contexts, selectedContext, nil
}

func parseConnectionRequest(req ConnectionRequest) (*K8sConnection, []string, string, error) {
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "in-cluster"
	}
	switch mode {
	case "in-cluster":
		conn, err := buildInClusterConnection(req)
		return conn, nil, "", err
	case "kubeconfig":
		return buildKubeconfigConnection(req)
	default:
		return nil, nil, "", fmt.Errorf("unsupported mode %q", mode)
	}
}

func testConnection(conn *K8sConnection) (map[string]interface{}, error) {
	versionBody, _, err := k8sRequest(conn, http.MethodGet, "/version", nil)
	if err != nil {
		return nil, err
	}
	var version map[string]interface{}
	_ = json.Unmarshal(versionBody, &version)

	metaPath := fmt.Sprintf("/api/v1/namespaces/%s/configmaps/%s", conn.Targets.Namespace, conn.Targets.MetaConfigMap)
	dataPath := fmt.Sprintf("/api/v1/namespaces/%s/configmaps/%s", conn.Targets.Namespace, conn.Targets.DataConfigMap)
	metaSTSPath := fmt.Sprintf("/apis/apps/v1/namespaces/%s/statefulsets/%s", conn.Targets.Namespace, conn.Targets.MetaStatefulSet)
	dataSTSPath := fmt.Sprintf("/apis/apps/v1/namespaces/%s/statefulsets/%s", conn.Targets.Namespace, conn.Targets.DataStatefulSet)

	checks := []struct {
		Name string
		Path string
	}{
		{Name: "metaConfigMap", Path: metaPath},
		{Name: "dataConfigMap", Path: dataPath},
		{Name: "metaStatefulSet", Path: metaSTSPath},
		{Name: "dataStatefulSet", Path: dataSTSPath},
	}

	status := map[string]bool{}
	for _, c := range checks {
		_, _, err := k8sRequest(conn, http.MethodGet, c.Path, nil)
		status[c.Name] = err == nil
	}

	allCritical := status["metaConfigMap"] && status["dataConfigMap"] && status["metaStatefulSet"] && status["dataStatefulSet"]

	return map[string]interface{}{
		"serverVersion": version,
		"checks":        status,
		"ready":         allCritical,
	}, nil
}

func quoteValue(val string, original string) string {
	if strings.HasPrefix(val, "\"") && strings.HasSuffix(val, "\"") {
		return val
	}
	if strings.HasPrefix(strings.TrimSpace(original), "\"") {
		return "\"" + val + "\""
	}
	if isNumeric(val) || val == "true" || val == "false" || isDuration(val) {
		return val
	}
	return "\"" + val + "\""
}

func isNumeric(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return false
	}
	if s[0] == '-' || s[0] == '+' {
		s = s[1:]
	}
	if len(s) == 0 {
		return false
	}
	dot := false
	for i, c := range s {
		if c >= '0' && c <= '9' {
			continue
		}
		if c == '.' && !dot && i > 0 {
			dot = true
			continue
		}
		return false
	}
	return true
}

func isDuration(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return false
	}
	if s == "0" || s == "0s" {
		return true
	}
	hasUnit := false
	for _, c := range s {
		if (c >= '0' && c <= '9') || c == '.' {
			continue
		}
		if c == 'n' || c == 'u' || c == 'µ' || c == 'm' || c == 's' || c == 'h' || c == 'd' || c == 'w' {
			hasUnit = true
			continue
		}
		return false
	}
	return hasUnit
}

func corsMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, PUT, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(200)
			return
		}
		next(w, r)
	}
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func connectionStatusHandler(w http.ResponseWriter, r *http.Request) {
	connMu.RLock()
	defer connMu.RUnlock()
	if currentConn == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"configured": false})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"configured":  true,
		"mode":        currentConn.Mode,
		"apiServer":   currentConn.APIServer,
		"context":     currentConn.ContextName,
		"targets":     currentConn.Targets,
		"connected":   currentConn.Connected,
		"lastError":   currentConn.LastTestError,
		"insecureTLS": currentConn.InsecureTLS,
	})
}

func connectionContextsHandler(w http.ResponseWriter, r *http.Request) {
	var req ConnectionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	_, contexts, selected, err := buildKubeconfigConnection(req)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"contexts": contexts,
		"selected": selected,
	})
}

func connectionTestHandler(w http.ResponseWriter, r *http.Request) {
	var req ConnectionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	conn, contexts, selected, err := parseConnectionRequest(req)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	result, err := testConnection(conn)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":       true,
		"result":   result,
		"contexts": contexts,
		"selected": selected,
		"targets":  conn.Targets,
	})
}

func connectionConfigHandler(w http.ResponseWriter, r *http.Request) {
	var req ConnectionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	conn, contexts, selected, err := parseConnectionRequest(req)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	result, err := testConnection(conn)
	if err != nil {
		conn.LastTestError = err.Error()
		conn.Connected = false
		http.Error(w, err.Error(), 400)
		return
	}
	conn.Connected = true
	conn.LastTestError = ""
	saveConnection(conn)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":   "saved",
		"contexts": contexts,
		"selected": selected,
		"result":   result,
		"targets":  conn.Targets,
	})
}

func getConfigHandler(w http.ResponseWriter, configType string) {
	conn, err := getConnection()
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	cmName := conn.Targets.MetaConfigMap
	cmKey := conn.Targets.MetaConfigKey
	if configType == "data" {
		cmName = conn.Targets.DataConfigMap
		cmKey = conn.Targets.DataConfigKey
	}

	data, err := getConfigMap(conn, cmName)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	raw := data[cmKey]
	sections := parseINI(raw)

	pendingMu.Lock()
	if pendingChanges[configType] == nil {
		pendingChanges[configType] = map[string]string{}
	}
	for si := range sections {
		for i := range sections[si].Settings {
			lookupKey := sections[si].Name + "." + sections[si].Settings[i].Key
			if v, ok := pendingChanges[configType][lookupKey]; ok {
				sections[si].Settings[i].Value = v
			}
		}
	}
	changed := len(pendingChanges[configType]) > 0
	pendingMu.Unlock()

	json.NewEncoder(w).Encode(map[string]interface{}{
		"raw":      raw,
		"sections": sections,
		"changed":  changed,
		"schema":   listSchemaSettings(configType),
	})
}

func updateConfigHandler(w http.ResponseWriter, r *http.Request, configType string) {
	var req struct {
		Section string `json:"section"`
		Key     string `json:"key"`
		Value   string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	setting, err := validateSetting(configType, req.Section, req.Key, req.Value)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	pendingMu.Lock()
	if pendingChanges[configType] == nil {
		pendingChanges[configType] = map[string]string{}
	}
	lookupKey := req.Section + "." + req.Key
	pendingChanges[configType][lookupKey] = req.Value
	count := len(pendingChanges[configType])
	pendingMu.Unlock()

	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":     "staged",
		"section":    req.Section,
		"key":        req.Key,
		"value":      req.Value,
		"pending":    count,
		"type":       setting.Type,
		"highImpact": setting.HighImpact,
	})
}

func discardHandler(w http.ResponseWriter, r *http.Request, configType string) {
	var req struct {
		Section string `json:"section"`
		Key     string `json:"key"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	lookupKey := req.Section + "." + req.Key
	pendingMu.Lock()
	if pendingChanges[configType] != nil {
		delete(pendingChanges[configType], lookupKey)
	}
	remaining := len(pendingChanges[configType])
	pendingMu.Unlock()

	json.NewEncoder(w).Encode(map[string]interface{}{"status": "discarded", "pending": remaining})
}

func applyConfigHandler(w http.ResponseWriter, r *http.Request, configType string) {
	conn, err := getConnection()
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}

	pendingMu.Lock()
	changes := map[string]string{}
	for k, v := range pendingChanges[configType] {
		changes[k] = v
	}
	pendingMu.Unlock()

	for lookupKey, value := range changes {
		parts := strings.SplitN(lookupKey, ".", 2)
		if len(parts) != 2 {
			http.Error(w, "invalid staged key: "+lookupKey, 400)
			return
		}
		if _, err := validateSetting(configType, parts[0], parts[1], value); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}

	if len(changes) == 0 {
		json.NewEncoder(w).Encode(map[string]string{"status": "no changes to apply"})
		return
	}

	cmName := conn.Targets.MetaConfigMap
	cmKey := conn.Targets.MetaConfigKey
	if configType == "data" {
		cmName = conn.Targets.DataConfigMap
		cmKey = conn.Targets.DataConfigKey
	}

	data, err := getConfigMap(conn, cmName)
	if err != nil {
		http.Error(w, "failed to read ConfigMap: "+err.Error(), 500)
		return
	}

	raw := data[cmKey]
	lines := strings.Split(raw, "\n")
	currentSection := ""
	appliedChanges := map[string]bool{}

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			currentSection = trimmed[1 : len(trimmed)-1]
			continue
		}
		eqIdx := strings.Index(line, "=")
		if eqIdx < 0 {
			continue
		}
		key := strings.TrimSpace(line[:eqIdx])
		if currentSection == "" {
			currentSection = "global"
		}
		lookupKey := currentSection + "." + key
		if newVal, ok := changes[lookupKey]; ok {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			quoted := quoteValue(newVal, strings.TrimSpace(line[eqIdx+1:]))
			lines[i] = indent + key + " = " + quoted
			appliedChanges[lookupKey] = true
		}
	}

	for lookupKey, newVal := range changes {
		if appliedChanges[lookupKey] {
			continue
		}
		parts := strings.SplitN(lookupKey, ".", 2)
		if len(parts) != 2 {
			continue
		}
		section := parts[0]
		key := parts[1]
		quoted := quoteValue(newVal, "")
		newLine := "  " + key + " = " + quoted
		sectionHeader := "[" + section + "]"
		inserted := false

		if section == "global" {
			for i := len(lines) - 1; i >= 0; i-- {
				trim := strings.TrimSpace(lines[i])
				if trim == "" || strings.HasPrefix(trim, "[") || strings.HasPrefix(trim, "#") {
					continue
				}
				if strings.Contains(lines[i], "=") {
					lines = append(lines[:i+1], append([]string{newLine}, lines[i+1:]...)...)
					inserted = true
					break
				}
			}
		}

		if !inserted {
			sectionIdx := -1
			for i, line := range lines {
				if strings.TrimSpace(line) == sectionHeader {
					sectionIdx = i
				}
			}
			if sectionIdx >= 0 {
				insertAt := sectionIdx + 1
				for i := sectionIdx + 1; i < len(lines); i++ {
					trim := strings.TrimSpace(lines[i])
					if trim == "" || strings.HasPrefix(trim, "#") {
						continue
					}
					if strings.HasPrefix(trim, "[") {
						insertAt = i
						break
					}
					if strings.Contains(lines[i], "=") {
						insertAt = i + 1
					}
				}
				lines = append(lines[:insertAt], append([]string{newLine}, lines[insertAt:]...)...)
				inserted = true
			}
		}

		if !inserted {
			lines = append(lines, "", sectionHeader, newLine)
		}
	}

	newRaw := strings.Join(lines, "\n")
	if err := updateConfigMap(conn, cmName, map[string]string{cmKey: newRaw}); err != nil {
		http.Error(w, "failed to update ConfigMap: "+err.Error(), 500)
		return
	}

	pendingMu.Lock()
	pendingChanges[configType] = map[string]string{}
	pendingMu.Unlock()

	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":    "applied",
		"changes":   len(changes),
		"configMap": cmName,
		"note":      "ConfigMap updated. Pods will pick up changes on next restart.",
	})
}

func restartHandler(w http.ResponseWriter, r *http.Request, configType string) {
	conn, err := getConnection()
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	stsName := conn.Targets.MetaStatefulSet
	if configType == "data" {
		stsName = conn.Targets.DataStatefulSet
	}

	now := time.Now().UTC()
	annoVal := now.Format(time.RFC3339Nano)
	patchObj := map[string]interface{}{
		"spec": map[string]interface{}{
			"template": map[string]interface{}{
				"metadata": map[string]interface{}{
					"annotations": map[string]string{
						"kubectl.kubernetes.io/restartedAt": annoVal,
						"config-v1/restarted":               fmt.Sprintf("%d", now.UnixNano()),
					},
				},
			},
		},
	}
	body, _ := json.Marshal(patchObj)
	path := fmt.Sprintf("/apis/apps/v1/namespaces/%s/statefulsets/%s", conn.Targets.Namespace, stsName)
	_, code, err := k8sRequest(conn, http.MethodPatch, path, body)
	if err != nil {
		http.Error(w, "restart failed: "+err.Error(), 500)
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":      "restarting",
		"statefulSet": stsName,
		"httpStatus":  code,
		"note":        "Rolling restart initiated.",
	})
}

func preflightHandler(w http.ResponseWriter, r *http.Request, configType string) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	var req struct {
		Changes []struct {
			Section string `json:"section"`
			Key     string `json:"key"`
			Value   string `json:"value"`
		} `json:"changes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	findings := []PreflightFinding{}
	validated := 0
	for _, c := range req.Changes {
		set, err := validateSetting(configType, c.Section, c.Key, c.Value)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		validated++
		if set.HighImpact {
			findings = append(findings, buildHighImpactFinding(set, c.Value))
		}
	}
	warnings := []string{}
	criticalCount := 0
	warnCount := 0
	for _, f := range findings {
		warnings = append(warnings, f.Message) // backward compatibility
		if f.Severity == "critical" {
			criticalCount++
		} else if f.Severity == "warn" {
			warnCount++
		}
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":        true,
		"validated": validated,
		"warnings":  warnings,
		"findings":  findings,
		"summary": map[string]int{
			"critical": criticalCount,
			"warn":     warnCount,
		},
	})
}

func getPendingHandler(w http.ResponseWriter, r *http.Request) {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	if pendingChanges == nil {
		pendingChanges = map[string]map[string]string{}
	}
	type Change struct {
		ConfigType string `json:"type"`
		Section    string `json:"section"`
		Key        string `json:"key"`
		Value      string `json:"value"`
	}
	all := []Change{}
	for configType, changes := range pendingChanges {
		for lookupKey, value := range changes {
			parts := strings.SplitN(lookupKey, ".", 2)
			section := ""
			key := lookupKey
			if len(parts) == 2 {
				section, key = parts[0], parts[1]
			}
			all = append(all, Change{ConfigType: configType, Section: section, Key: key, Value: value})
		}
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"changes": all, "count": len(all)})
}

func discardAllHandler(w http.ResponseWriter, r *http.Request) {
	pendingMu.Lock()
	pendingChanges = map[string]map[string]string{}
	pendingMu.Unlock()
	json.NewEncoder(w).Encode(map[string]string{"status": "all changes discarded"})
}

func normalizedKey(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	k = strings.ReplaceAll(k, "-", "")
	k = strings.ReplaceAll(k, "_", "")
	return k
}

func isSensitiveLicenseField(k string) bool {
	n := normalizedKey(k)
	if n == "signature" || n == "licensekey" || n == "key" {
		return true
	}
	return false
}

func sanitizeLicenseValue(v interface{}) interface{} {
	switch val := v.(type) {
	case map[string]interface{}:
		out := map[string]interface{}{}
		for k, child := range val {
			if isSensitiveLicenseField(k) {
				continue
			}
			out[k] = sanitizeLicenseValue(child)
		}
		return out
	case []interface{}:
		out := make([]interface{}, 0, len(val))
		for _, child := range val {
			out = append(out, sanitizeLicenseValue(child))
		}
		return out
	default:
		return v
	}
}

func licenseInfoHandler(w http.ResponseWriter, r *http.Request) {
	conn, err := getConnection()
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}

	secretName := os.Getenv("INFLUXDB_LICENSE_SECRET")
	if strings.TrimSpace(secretName) == "" {
		secretName = defaultLicenseSecret
	}

	path := fmt.Sprintf("/api/v1/namespaces/%s/secrets/%s", conn.Targets.Namespace, secretName)
	body, _, err := k8sRequest(conn, http.MethodGet, path, nil)
	if err != nil {
		http.Error(w, "failed to read license secret: "+err.Error(), 500)
		return
	}

	var sec struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(body, &sec); err != nil {
		http.Error(w, "failed to parse secret JSON: "+err.Error(), 500)
		return
	}

	b64 := sec.Data["license.json"]
	if strings.TrimSpace(b64) == "" {
		http.Error(w, "license.json key missing in secret", 500)
		return
	}

	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		http.Error(w, "failed to decode license.json: "+err.Error(), 500)
		return
	}

	var raw interface{}
	if err := json.Unmarshal(decoded, &raw); err != nil {
		http.Error(w, "failed to parse license.json: "+err.Error(), 500)
		return
	}

	sanitized := sanitizeLicenseValue(raw)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"secret":  secretName,
		"license": sanitized,
	})
}

type k8sReindexStatefulSet struct {
	Spec struct {
		Replicas int `json:"replicas"`
		Selector struct {
			MatchLabels map[string]string `json:"matchLabels"`
		} `json:"selector"`
		Template struct {
			Spec struct {
				Containers []struct {
					Image        string `json:"image"`
					VolumeMounts []struct {
						Name      string `json:"name"`
						MountPath string `json:"mountPath"`
					} `json:"volumeMounts"`
				} `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
		VolumeClaimTemplates []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"volumeClaimTemplates"`
	} `json:"spec"`
	Status struct {
		ReadyReplicas int `json:"readyReplicas"`
	} `json:"status"`
}

type k8sReindexPod struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Spec struct {
		NodeName string `json:"nodeName"`
	} `json:"spec"`
	Status struct {
		Phase      string `json:"phase"`
		Conditions []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"conditions"`
	} `json:"status"`
}

type k8sReindexPodList struct {
	Items []k8sReindexPod `json:"items"`
}

type k8sReindexPVCList struct {
	Items []struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
	} `json:"items"`
}

func reindexLabelSelector(labels map[string]string) string {
	parts := make([]string, 0, len(labels))
	for key, value := range labels {
		parts = append(parts, key+"="+value)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func reindexConfigValues(raw string) map[string]string {
	values := map[string]string{}
	for _, section := range parseINI(raw) {
		if section.Name != "data" {
			continue
		}
		for _, setting := range section.Settings {
			values[setting.Key] = setting.Value
		}
	}
	return values
}

func reindexRelativePath(path, mountPath string) string {
	path = strings.TrimRight(strings.TrimSpace(path), "/")
	mountPath = strings.TrimRight(strings.TrimSpace(mountPath), "/")
	if path == "" || mountPath == "" {
		return ""
	}
	if path == mountPath {
		return "."
	}
	if strings.HasPrefix(path, mountPath+"/") {
		return strings.TrimPrefix(path, mountPath+"/")
	}
	return ""
}

func findReindexPVC(pvcNames []string, statefulSet string, ordinal int) string {
	suffix := fmt.Sprintf("-%s-%d", statefulSet, ordinal)
	for _, name := range pvcNames {
		if strings.HasSuffix(name, suffix) {
			return name
		}
	}
	return ""
}

func buildReindexStatus(conn *K8sConnection) (ReindexStatus, error) {
	namespace := conn.Targets.Namespace
	statefulSet := conn.Targets.DataStatefulSet
	path := fmt.Sprintf("/apis/apps/v1/namespaces/%s/statefulsets/%s", namespace, statefulSet)
	body, _, err := k8sRequest(conn, http.MethodGet, path, nil)
	if err != nil {
		return ReindexStatus{}, fmt.Errorf("failed to read data StatefulSet: %w", err)
	}

	var sts k8sReindexStatefulSet
	if err := json.Unmarshal(body, &sts); err != nil {
		return ReindexStatus{}, fmt.Errorf("failed to parse data StatefulSet: %w", err)
	}

	status := ReindexStatus{
		Namespace:     namespace,
		StatefulSet:   statefulSet,
		Replicas:      sts.Spec.Replicas,
		ReadyReplicas: sts.Status.ReadyReplicas,
		Config:        map[string]string{},
		Nodes:         []ReindexNode{},
		Checks:        []ReindexCheck{},
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	status.Checks = append(status.Checks, ReindexCheck{
		ID: "statefulset", Label: "Data StatefulSet", Status: "ok",
		Detail: fmt.Sprintf("Found %s with %d replica(s).", statefulSet, status.Replicas),
	})

	scalePath := fmt.Sprintf(
		"/apis/apps/v1/namespaces/%s/statefulsets/%s/scale",
		namespace,
		statefulSet,
	)
	if _, _, err := k8sRequest(conn, http.MethodGet, scalePath, nil); err != nil {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "scale-permission", Label: "Scale permission", Status: "error",
			Detail: "Cannot read the data StatefulSet scale subresource: " + err.Error(),
		})
	} else {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "scale-permission", Label: "Scale permission", Status: "ok",
			Detail: "The service account can access the data StatefulSet scale subresource.",
		})
	}

	volumeClaimTemplate := ""
	if len(sts.Spec.VolumeClaimTemplates) > 0 {
		volumeClaimTemplate = sts.Spec.VolumeClaimTemplates[0].Metadata.Name
	}
	for _, container := range sts.Spec.Template.Spec.Containers {
		if status.Image == "" {
			status.Image = container.Image
		}
		for _, mount := range container.VolumeMounts {
			if mount.Name == volumeClaimTemplate {
				status.VolumeMountPath = mount.MountPath
			}
		}
	}
	if status.VolumeMountPath == "" {
		status.VolumeMountPath = "/var/lib/influxdb"
	}

	if data, err := getConfigMap(conn, conn.Targets.DataConfigMap); err == nil {
		status.Config = reindexConfigValues(data[conn.Targets.DataConfigKey])
	} else {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "config", Label: "Data configuration", Status: "error",
			Detail: "Could not read data ConfigMap: " + err.Error(),
		})
	}
	status.DataDir = firstNonEmpty(status.Config["dir"], "/var/lib/influxdb/data")
	status.WalDir = firstNonEmpty(status.Config["wal-dir"], "/var/lib/influxdb/wal")
	status.DataRelativePath = reindexRelativePath(status.DataDir, status.VolumeMountPath)
	status.WalRelativePath = reindexRelativePath(status.WalDir, status.VolumeMountPath)

	selector := reindexLabelSelector(sts.Spec.Selector.MatchLabels)
	podsPath := fmt.Sprintf("/api/v1/namespaces/%s/pods", namespace)
	if selector != "" {
		podsPath += "?labelSelector=" + url.QueryEscape(selector)
	}
	podsBody, _, podsErr := k8sRequest(conn, http.MethodGet, podsPath, nil)
	var pods k8sReindexPodList
	if podsErr == nil {
		if err := json.Unmarshal(podsBody, &pods); err != nil {
			podsErr = err
		}
	}

	pvcBody, _, pvcErr := k8sRequest(
		conn,
		http.MethodGet,
		fmt.Sprintf("/api/v1/namespaces/%s/persistentvolumeclaims", namespace),
		nil,
	)
	var pvcs k8sReindexPVCList
	if pvcErr == nil {
		if err := json.Unmarshal(pvcBody, &pvcs); err != nil {
			pvcErr = err
		}
	}

	pvcNames := make([]string, 0, len(pvcs.Items))
	for _, pvc := range pvcs.Items {
		pvcNames = append(pvcNames, pvc.Metadata.Name)
	}

	podMap := map[string]struct {
		phase string
		node  string
		ready bool
	}{}
	for _, pod := range pods.Items {
		ready := false
		for _, condition := range pod.Status.Conditions {
			if condition.Type == "Ready" && condition.Status == "True" {
				ready = true
			}
		}
		podMap[pod.Metadata.Name] = struct {
			phase string
			node  string
			ready bool
		}{phase: pod.Status.Phase, node: pod.Spec.NodeName, ready: ready}
	}

	missingPVCs := 0
	for ordinal := 0; ordinal < status.Replicas; ordinal++ {
		podName := fmt.Sprintf("%s-%d", statefulSet, ordinal)
		node := ReindexNode{
			Ordinal: ordinal,
			PodName: podName,
			Phase:   "Missing",
			PVC:     findReindexPVC(pvcNames, statefulSet, ordinal),
		}
		node.PVCFound = node.PVC != ""
		if !node.PVCFound {
			missingPVCs++
		}
		if pod, ok := podMap[podName]; ok {
			node.Phase = pod.phase
			node.Node = pod.node
			node.Ready = pod.ready
		}
		status.Nodes = append(status.Nodes, node)
	}

	if status.Replicas > 0 && status.ReadyReplicas == status.Replicas {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "replicas", Label: "Data pods ready", Status: "ok",
			Detail: fmt.Sprintf("%d/%d replicas are ready.", status.ReadyReplicas, status.Replicas),
		})
	} else {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "replicas", Label: "Data pods ready", Status: "warn",
			Detail: fmt.Sprintf("%d/%d replicas are ready. Resolve rollout issues before maintenance.", status.ReadyReplicas, status.Replicas),
		})
	}
	if podsErr != nil {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "pods", Label: "Pod discovery", Status: "error",
			Detail: "Could not list data pods: " + podsErr.Error(),
		})
	}
	if pvcErr != nil {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "pvcs", Label: "Persistent volume claims", Status: "error",
			Detail: "Could not list PVCs: " + pvcErr.Error(),
		})
	} else if missingPVCs > 0 {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "pvcs", Label: "Persistent volume claims", Status: "warn",
			Detail: fmt.Sprintf("%d data PVC(s) could not be matched to a StatefulSet ordinal.", missingPVCs),
		})
	} else {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "pvcs", Label: "Persistent volume claims", Status: "ok",
			Detail: fmt.Sprintf("Matched %d data PVC(s) to StatefulSet ordinals.", status.Replicas),
		})
	}

	if status.Config["index-version"] == "tsi1" {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "index-version", Label: "TSI index version", Status: "ok",
			Detail: "index-version is already tsi1.",
		})
	} else if status.Config["index-version"] == "" {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "index-version", Label: "TSI index version", Status: "warn",
			Detail: "index-version is not set. Stage index-version = \"tsi1\" before reindexing.",
		})
	} else {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "index-version", Label: "TSI index version", Status: "warn",
			Detail: fmt.Sprintf("index-version is %q. Reindexing to TSI requires tsi1.", status.Config["index-version"]),
		})
	}

	missingCacheSettings := []string{}
	for _, key := range []string{"cache-max-memory-size", "cache-snapshot-memory-size", "max-index-log-file-size"} {
		if strings.TrimSpace(status.Config[key]) == "" {
			missingCacheSettings = append(missingCacheSettings, key)
		}
	}
	if len(missingCacheSettings) == 0 {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "cache-settings", Label: "Build cache settings", Status: "ok",
			Detail: "Cache and index log settings are present in the data config.",
		})
	} else {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "cache-settings", Label: "Build cache settings", Status: "warn",
			Detail: "Not set in data config: " + strings.Join(missingCacheSettings, ", ") + ".",
		})
	}

	if status.DataRelativePath == "" || status.WalRelativePath == "" {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "paths", Label: "Data/WAL paths", Status: "warn",
			Detail: fmt.Sprintf(
				"Could not map %s and %s under the %s volume mount. Verify the maintenance manifest paths.",
				status.DataDir, status.WalDir, status.VolumeMountPath,
			),
		})
	} else {
		status.Checks = append(status.Checks, ReindexCheck{
			ID: "paths", Label: "Data/WAL paths", Status: "ok",
			Detail: fmt.Sprintf("Maintenance paths map to /data/%s and /data/%s.", status.DataRelativePath, status.WalRelativePath),
		})
	}

	status.Checks = append(status.Checks, ReindexCheck{
		ID: "downtime", Label: "Maintenance impact", Status: "warn",
		Detail: "The Kubernetes draft scales the data StatefulSet to zero. This stops all data nodes and causes write/query downtime.",
	})

	return status, nil
}

func reindexStatusHandler(w http.ResponseWriter, r *http.Request) {
	conn, err := getConnection()
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	status, err := buildReindexStatus(conn)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	json.NewEncoder(w).Encode(status)
}

func reindexJobSnapshot() *ReindexJob {
	reindexJobMu.Lock()
	defer reindexJobMu.Unlock()
	if reindexJob == nil {
		return nil
	}
	copyJob := *reindexJob
	copyJob.Nodes = append([]ReindexJobNode(nil), reindexJob.Nodes...)
	return &copyJob
}

func updateReindexJob(fn func(*ReindexJob)) {
	reindexJobMu.Lock()
	defer reindexJobMu.Unlock()
	if reindexJob != nil {
		fn(reindexJob)
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func setINIValue(raw, section, key, value string) string {
	lines := strings.Split(raw, "\n")
	sectionHeader := "[" + section + "]"
	sectionStart := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == sectionHeader {
			sectionStart = i
			break
		}
	}

	if sectionStart < 0 {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, sectionHeader, "  "+key+" = "+quoteValue(value, ""))
		return strings.Join(lines, "\n")
	}

	insertAt := sectionStart + 1
	for i := sectionStart + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "[") {
			break
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.Index(lines[i], "=")
		if eq < 0 {
			continue
		}
		if strings.TrimSpace(lines[i][:eq]) == key {
			indent := lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " \t"))]
			lines[i] = indent + key + " = " + quoteValue(value, strings.TrimSpace(lines[i][eq+1:]))
			return strings.Join(lines, "\n")
		}
		insertAt = i + 1
	}

	newLine := "  " + key + " = " + quoteValue(value, "")
	lines = append(lines[:insertAt], append([]string{newLine}, lines[insertAt:]...)...)
	return strings.Join(lines, "\n")
}

var reindexBytePattern = regexp.MustCompile(`(?i)^\s*([0-9]+(?:\.[0-9]+)?)\s*([kmgt]?i?b?)?\s*$`)

func parseReindexBytes(value string) (int64, bool) {
	match := reindexBytePattern.FindStringSubmatch(value)
	if match == nil {
		return 0, false
	}
	amount, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, false
	}
	unit := strings.ToLower(match[2])
	power := 0
	switch {
	case strings.HasPrefix(unit, "k"):
		power = 1
	case strings.HasPrefix(unit, "m"):
		power = 2
	case strings.HasPrefix(unit, "g"):
		power = 3
	case strings.HasPrefix(unit, "t"):
		power = 4
	}
	multiplier := int64(1)
	for i := 0; i < power; i++ {
		multiplier *= 1024
	}
	return int64(amount * float64(multiplier)), true
}

func applyReindexConfig(conn *K8sConnection) error {
	data, err := getConfigMap(conn, conn.Targets.DataConfigMap)
	if err != nil {
		return fmt.Errorf("read data ConfigMap: %w", err)
	}
	raw := data[conn.Targets.DataConfigKey]
	current := reindexConfigValues(raw)
	settings := []struct {
		key   string
		value string
	}{
		{"index-version", "tsi1"},
		{"cache-max-memory-size", firstNonEmpty(current["cache-max-memory-size"], "1000000000")},
		{"cache-snapshot-memory-size", firstNonEmpty(current["cache-snapshot-memory-size"], "26214400")},
		{"max-index-log-file-size", firstNonEmpty(current["max-index-log-file-size"], "128k")},
	}
	for _, setting := range settings {
		raw = setINIValue(raw, "data", setting.key, setting.value)
	}
	if err := updateConfigMap(conn, conn.Targets.DataConfigMap, map[string]string{
		conn.Targets.DataConfigKey: raw,
	}); err != nil {
		return fmt.Errorf("update data ConfigMap: %w", err)
	}
	return nil
}

func scaleReindexStatefulSet(conn *K8sConnection, name string, replicas int) error {
	payload, _ := json.Marshal(map[string]interface{}{
		"spec": map[string]interface{}{"replicas": replicas},
	})
	path := fmt.Sprintf(
		"/apis/apps/v1/namespaces/%s/statefulsets/%s/scale",
		conn.Targets.Namespace,
		name,
	)
	_, _, err := k8sRequest(conn, http.MethodPatch, path, payload)
	return err
}

func listReindexPods(conn *K8sConnection) (k8sReindexPodList, error) {
	body, _, err := k8sRequest(
		conn,
		http.MethodGet,
		fmt.Sprintf("/api/v1/namespaces/%s/pods", conn.Targets.Namespace),
		nil,
	)
	var pods k8sReindexPodList
	if err != nil {
		return pods, err
	}
	if err := json.Unmarshal(body, &pods); err != nil {
		return pods, err
	}
	return pods, nil
}

func waitForReindexPodsGone(conn *K8sConnection, statefulSet string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		pods, err := listReindexPods(conn)
		if err != nil {
			return err
		}
		remaining := 0
		for _, pod := range pods.Items {
			if strings.HasPrefix(pod.Metadata.Name, statefulSet+"-") {
				remaining++
			}
		}
		if remaining == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %d data pod(s) to stop", remaining)
		}
		time.Sleep(5 * time.Second)
	}
}

func waitForReindexStatefulSetReady(
	conn *K8sConnection,
	name string,
	replicas int,
	timeout time.Duration,
) error {
	if replicas == 0 {
		return nil
	}
	deadline := time.Now().Add(timeout)
	for {
		body, _, err := k8sRequest(
			conn,
			http.MethodGet,
			fmt.Sprintf("/apis/apps/v1/namespaces/%s/statefulsets/%s", conn.Targets.Namespace, name),
			nil,
		)
		if err == nil {
			var sts k8sReindexStatefulSet
			if json.Unmarshal(body, &sts) == nil && sts.Status.ReadyReplicas >= replicas {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s to become ready", name)
		}
		time.Sleep(5 * time.Second)
	}
}

func reindexMountPath(relativePath string) string {
	relativePath = strings.Trim(relativePath, "/")
	if relativePath == "" || relativePath == "." {
		return "/data"
	}
	return "/data/" + relativePath
}

func createReindexMaintenancePod(
	conn *K8sConnection,
	plan ReindexStatus,
	node ReindexNode,
	podName string,
	cleanIndexes bool,
) error {
	dataPath := reindexMountPath(plan.DataRelativePath)
	walPath := reindexMountPath(plan.WalRelativePath)
	cacheSize := int64(1000000000)
	if value, ok := parseReindexBytes(plan.Config["cache-max-memory-size"]); ok {
		cacheSize = value
	}
	logSize := int64(131072)
	if value, ok := parseReindexBytes(plan.Config["max-index-log-file-size"]); ok {
		logSize = value
	}

	script := "set -e\n"
	if cleanIndexes {
		script += fmt.Sprintf("find %s -type d -name _series -prune -exec rm -rf {} +\n", shellQuote(dataPath))
		script += fmt.Sprintf("find %s -type d -name index -prune -exec rm -rf {} +\n", shellQuote(dataPath))
	}
	script += fmt.Sprintf(
		"echo y | influx_inspect buildtsi -max-cache-size %d -max-log-file-size %d -datadir %s -waldir %s\n",
		cacheSize,
		logSize,
		shellQuote(dataPath),
		shellQuote(walPath),
	)

	pod := map[string]interface{}{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata": map[string]interface{}{
			"name":      podName,
			"namespace": conn.Targets.Namespace,
			"labels": map[string]string{
				"app":           "config-v1-reindex",
				"reindex-owner": "config-v1",
			},
		},
		"spec": map[string]interface{}{
			"restartPolicy":                "Never",
			"automountServiceAccountToken": false,
			"securityContext": map[string]interface{}{
				"runAsUser": 0,
			},
			"containers": []map[string]interface{}{
				{
					"name":            "maintenance",
					"image":           plan.Image,
					"imagePullPolicy": "IfNotPresent",
					"command":         []string{"/bin/sh", "-c"},
					"args":            []string{script},
					"volumeMounts": []map[string]string{
						{"name": "data", "mountPath": "/data"},
					},
				},
			},
			"volumes": []map[string]interface{}{
				{
					"name": "data",
					"persistentVolumeClaim": map[string]string{
						"claimName": node.PVC,
					},
				},
			},
		},
	}
	payload, _ := json.Marshal(pod)
	_, _, err := k8sRequest(
		conn,
		http.MethodPost,
		fmt.Sprintf("/api/v1/namespaces/%s/pods", conn.Targets.Namespace),
		payload,
	)
	return err
}

func waitForReindexMaintenancePod(
	conn *K8sConnection,
	name string,
	timeout time.Duration,
	onPhase func(string),
) error {
	deadline := time.Now().Add(timeout)
	lastPhase := ""
	for {
		body, _, err := k8sRequest(
			conn,
			http.MethodGet,
			fmt.Sprintf("/api/v1/namespaces/%s/pods/%s", conn.Targets.Namespace, name),
			nil,
		)
		if err != nil {
			return err
		}
		var pod k8sReindexPod
		if err := json.Unmarshal(body, &pod); err != nil {
			return err
		}
		if pod.Status.Phase != lastPhase {
			lastPhase = pod.Status.Phase
			if onPhase != nil {
				onPhase(lastPhase)
			}
		}
		switch pod.Status.Phase {
		case "Succeeded":
			return nil
		case "Failed":
			return fmt.Errorf("maintenance pod %s failed", name)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s (last phase %s)", name, lastPhase)
		}
		time.Sleep(5 * time.Second)
	}
}

func reindexPodLogs(conn *K8sConnection, name string) string {
	body, _, err := k8sRequest(
		conn,
		http.MethodGet,
		fmt.Sprintf("/api/v1/namespaces/%s/pods/%s/log?tailLines=200", conn.Targets.Namespace, name),
		nil,
	)
	if err != nil {
		return "Unable to read maintenance logs: " + err.Error()
	}
	if len(body) > 65536 {
		body = body[len(body)-65536:]
	}
	return string(body)
}

func deleteReindexPod(conn *K8sConnection, name string) error {
	_, status, err := k8sRequest(
		conn,
		http.MethodDelete,
		fmt.Sprintf("/api/v1/namespaces/%s/pods/%s", conn.Targets.Namespace, name),
		nil,
	)
	if status == http.StatusNotFound {
		return nil
	}
	return err
}

func executeReindex(conn *K8sConnection, plan ReindexStatus, cleanIndexes bool, jobID string) {
	activePod := ""
	defer func() {
		if activePod != "" {
			_ = deleteReindexPod(conn, activePod)
		}
	}()

	var runErr error
	defer func() {
		if recovered := recover(); recovered != nil {
			runErr = fmt.Errorf("reindex panic: %v", recovered)
		}
		if runErr == nil {
			return
		}
		if activePod != "" {
			_ = deleteReindexPod(conn, activePod)
			activePod = ""
		}
		updateReindexJob(func(job *ReindexJob) {
			job.Phase = "rollback"
			job.Message = "Restoring the data StatefulSet after a failure."
			job.Error = runErr.Error()
		})
		restoreErr := scaleReindexStatefulSet(conn, plan.StatefulSet, plan.Replicas)
		if restoreErr == nil {
			restoreErr = waitForReindexStatefulSetReady(conn, plan.StatefulSet, plan.Replicas, 10*time.Minute)
		}
		updateReindexJob(func(job *ReindexJob) {
			job.State = "failed"
			job.Phase = "failed"
			job.FinishedAt = time.Now().UTC().Format(time.RFC3339)
			if restoreErr != nil {
				job.Message = "Reindex failed and automatic scale-up failed: " + restoreErr.Error()
			} else {
				job.Message = "Reindex failed; the data StatefulSet was restored."
			}
		})
	}()

	updateReindexJob(func(job *ReindexJob) {
		job.Phase = "config"
		job.Message = "Applying TSI and cache settings to the data ConfigMap."
	})
	if runErr = applyReindexConfig(conn); runErr != nil {
		return
	}

	updateReindexJob(func(job *ReindexJob) {
		job.Phase = "scaling-down"
		job.Message = fmt.Sprintf("Scaling %s to zero for maintenance.", plan.StatefulSet)
	})
	if runErr = scaleReindexStatefulSet(conn, plan.StatefulSet, 0); runErr != nil {
		return
	}
	if runErr = waitForReindexPodsGone(conn, plan.StatefulSet, 10*time.Minute); runErr != nil {
		return
	}

	for i, node := range plan.Nodes {
		podName := fmt.Sprintf("influx-maintenance-%d-%s", node.Ordinal, jobID)
		activePod = podName
		updateReindexJob(func(job *ReindexJob) {
			job.Phase = "maintenance"
			job.Message = fmt.Sprintf("Reindexing %s (%d/%d).", node.PodName, i+1, len(plan.Nodes))
			job.Nodes[i].State = "running"
			job.Nodes[i].PodName = podName
			job.Nodes[i].Message = "Creating maintenance pod."
		})

		if runErr = createReindexMaintenancePod(conn, plan, node, podName, cleanIndexes); runErr != nil {
			updateReindexJob(func(job *ReindexJob) {
				job.Nodes[i].State = "failed"
				job.Nodes[i].Message = runErr.Error()
			})
			return
		}

		runErr = waitForReindexMaintenancePod(conn, podName, 6*time.Hour, func(phase string) {
			updateReindexJob(func(job *ReindexJob) {
				job.Nodes[i].Message = "Maintenance pod phase: " + phase
			})
		})
		logs := reindexPodLogs(conn, podName)
		updateReindexJob(func(job *ReindexJob) {
			job.Nodes[i].Logs = logs
		})
		deleteErr := deleteReindexPod(conn, podName)
		activePod = ""
		if runErr != nil {
			updateReindexJob(func(job *ReindexJob) {
				job.Nodes[i].State = "failed"
				job.Nodes[i].Message = runErr.Error()
			})
			return
		}
		if deleteErr != nil {
			runErr = deleteErr
			updateReindexJob(func(job *ReindexJob) {
				job.Nodes[i].State = "failed"
				job.Nodes[i].Message = "Could not delete maintenance pod: " + deleteErr.Error()
			})
			return
		}
		updateReindexJob(func(job *ReindexJob) {
			job.Nodes[i].State = "succeeded"
			job.Nodes[i].Message = "Reindex completed."
		})
	}

	updateReindexJob(func(job *ReindexJob) {
		job.Phase = "scaling-up"
		job.Message = fmt.Sprintf("Scaling %s back to %d replica(s).", plan.StatefulSet, plan.Replicas)
	})
	if runErr = scaleReindexStatefulSet(conn, plan.StatefulSet, plan.Replicas); runErr != nil {
		return
	}
	updateReindexJob(func(job *ReindexJob) {
		job.Phase = "verifying"
		job.Message = "Waiting for data pods to become ready."
	})
	if runErr = waitForReindexStatefulSetReady(conn, plan.StatefulSet, plan.Replicas, 15*time.Minute); runErr != nil {
		return
	}

	updateReindexJob(func(job *ReindexJob) {
		job.State = "succeeded"
		job.Phase = "done"
		job.Message = "Reindex completed and data pods are ready."
		job.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	})
}

func reindexRunHandler(w http.ResponseWriter, r *http.Request) {
	var req ReindexRunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	if strings.TrimSpace(req.Confirmation) != "REINDEX" {
		http.Error(w, "confirmation must be the exact word REINDEX", 400)
		return
	}

	reindexJobMu.Lock()
	running := reindexJob != nil && reindexJob.State == "running"
	reindexJobMu.Unlock()
	if running {
		http.Error(w, "a reindex job is already running", http.StatusConflict)
		return
	}

	pendingMu.Lock()
	pendingDataChanges := len(pendingChanges["data"])
	pendingMu.Unlock()
	if pendingDataChanges > 0 {
		http.Error(w, "apply or discard staged data config changes before reindexing", http.StatusConflict)
		return
	}

	conn, err := getConnection()
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	plan, err := buildReindexStatus(conn)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if plan.Replicas < 1 {
		http.Error(w, "data StatefulSet has no replicas; nothing to reindex", 400)
		return
	}
	if plan.ReadyReplicas < plan.Replicas {
		http.Error(w, "not all data pods are ready; resolve the rollout before reindexing", http.StatusConflict)
		return
	}
	if plan.Image == "" {
		http.Error(w, "could not determine the data node image", 500)
		return
	}
	if plan.DataRelativePath == "" || plan.WalRelativePath == "" {
		http.Error(w, "data/WAL paths are not under the data volume mount", 400)
		return
	}
	for _, check := range plan.Checks {
		if check.Status == "error" {
			http.Error(w, check.Detail, http.StatusConflict)
			return
		}
	}
	for _, node := range plan.Nodes {
		if !node.PVCFound {
			http.Error(w, fmt.Sprintf("no PVC found for %s", node.PodName), http.StatusConflict)
			return
		}
	}

	jobID := time.Now().UTC().Format("20060102-150405")
	job := &ReindexJob{
		ID:               jobID,
		State:            "running",
		Phase:            "starting",
		Message:          "Starting reindex.",
		StartedAt:        time.Now().UTC().Format(time.RFC3339),
		OriginalReplicas: plan.Replicas,
		CleanIndexes:     req.CleanIndexes,
		Nodes:            []ReindexJobNode{},
	}
	for _, node := range plan.Nodes {
		job.Nodes = append(job.Nodes, ReindexJobNode{
			Ordinal: node.Ordinal,
			PVC:     node.PVC,
			State:   "pending",
			Message: "Waiting for its turn.",
		})
	}
	reindexJobMu.Lock()
	reindexJob = job
	reindexJobMu.Unlock()

	go executeReindex(conn, plan, req.CleanIndexes, jobID)

	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "started",
		"job":    reindexJobSnapshot(),
	})
}

func reindexJobHandler(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(reindexJobSnapshot())
}

func loadInClusterMaterial() {
	tokenBytes, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/token")
	if err == nil {
		inClusterToken = strings.TrimSpace(string(tokenBytes))
	} else {
		log.Printf("warning: in-cluster token unavailable: %v", err)
	}
	caBytes, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/ca.crt")
	if err == nil {
		inClusterCAData = caBytes
	} else {
		log.Printf("warning: in-cluster CA unavailable: %v", err)
	}
}

func initDefaultConnection() {
	conn, err := buildInClusterConnection(ConnectionRequest{
		Mode:            "in-cluster",
		Namespace:       os.Getenv("INFLUXDB_NAMESPACE"),
		MetaConfigMap:   os.Getenv("INFLUXDB_META_CONFIGMAP"),
		DataConfigMap:   os.Getenv("INFLUXDB_DATA_CONFIGMAP"),
		MetaConfigKey:   os.Getenv("INFLUXDB_META_CONFIG_KEY"),
		DataConfigKey:   os.Getenv("INFLUXDB_DATA_CONFIG_KEY"),
		MetaStatefulSet: os.Getenv("INFLUXDB_META_STATEFULSET"),
		DataStatefulSet: os.Getenv("INFLUXDB_DATA_STATEFULSET"),
	})
	if err != nil {
		log.Printf("warning: default in-cluster connection not initialized: %v", err)
		return
	}
	result, err := testConnection(conn)
	if err != nil {
		conn.Connected = false
		conn.LastTestError = err.Error()
		log.Printf("warning: initial connection test failed: %v", err)
	} else {
		_ = result
		conn.Connected = true
	}
	saveConnection(conn)
}

func main() {
	loadInClusterMaterial()
	if err := loadSettingsSchema(); err != nil {
		log.Fatalf("failed to load settings schema: %v", err)
	}
	initDefaultConnection()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", corsMiddleware(healthHandler))

	mux.HandleFunc("/api/connection/status", corsMiddleware(connectionStatusHandler))
	mux.HandleFunc("/api/connection/contexts", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		connectionContextsHandler(w, r)
	}))
	mux.HandleFunc("/api/connection/test", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		connectionTestHandler(w, r)
	}))
	mux.HandleFunc("/api/connection/config", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		connectionConfigHandler(w, r)
	}))
	mux.HandleFunc("/api/schema/meta", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"settings": listSchemaSettings("meta"),
		})
	}))
	mux.HandleFunc("/api/schema/data", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"settings": listSchemaSettings("data"),
		})
	}))
	mux.HandleFunc("/api/license", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "GET required", 405)
			return
		}
		licenseInfoHandler(w, r)
	}))

	mux.HandleFunc("/api/reindex/status", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "GET required", 405)
			return
		}
		reindexStatusHandler(w, r)
	}))

	mux.HandleFunc("/api/reindex/run", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		reindexRunHandler(w, r)
	}))

	mux.HandleFunc("/api/reindex/job", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "GET required", 405)
			return
		}
		reindexJobHandler(w, r)
	}))

	mux.HandleFunc("/api/config/meta", corsMiddleware(func(w http.ResponseWriter, r *http.Request) { getConfigHandler(w, "meta") }))
	mux.HandleFunc("/api/config/data", corsMiddleware(func(w http.ResponseWriter, r *http.Request) { getConfigHandler(w, "data") }))

	mux.HandleFunc("/api/config/meta/update", corsMiddleware(func(w http.ResponseWriter, r *http.Request) { updateConfigHandler(w, r, "meta") }))
	mux.HandleFunc("/api/config/data/update", corsMiddleware(func(w http.ResponseWriter, r *http.Request) { updateConfigHandler(w, r, "data") }))

	mux.HandleFunc("/api/config/meta/discard", corsMiddleware(func(w http.ResponseWriter, r *http.Request) { discardHandler(w, r, "meta") }))
	mux.HandleFunc("/api/config/data/discard", corsMiddleware(func(w http.ResponseWriter, r *http.Request) { discardHandler(w, r, "data") }))

	mux.HandleFunc("/api/config/meta/preflight", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		preflightHandler(w, r, "meta")
	}))
	mux.HandleFunc("/api/config/data/preflight", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		preflightHandler(w, r, "data")
	}))

	mux.HandleFunc("/api/config/meta/apply", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		applyConfigHandler(w, r, "meta")
	}))
	mux.HandleFunc("/api/config/data/apply", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		applyConfigHandler(w, r, "data")
	}))

	mux.HandleFunc("/api/restart/meta", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		restartHandler(w, r, "meta")
	}))
	mux.HandleFunc("/api/restart/data", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		restartHandler(w, r, "data")
	}))

	mux.HandleFunc("/api/pending", corsMiddleware(getPendingHandler))
	mux.HandleFunc("/api/pending/discard", corsMiddleware(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		discardAllHandler(w, r)
	}))

	port := os.Getenv("PORT")
	if port == "" {
		port = "7701"
	}
	log.Printf("Config Editor API starting on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}
