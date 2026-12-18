package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeReindexK8s struct {
	mu            sync.Mutex
	stsReplicas   int
	readyReplicas int
	rawConfig     string
	dataPods      []string
	maintenance   map[string]map[string]interface{}
	scripts       []string
	scaleCalls    []int
	deletedPods   []string
}

func newFakeReindexK8s() *fakeReindexK8s {
	return &fakeReindexK8s{
		stsReplicas:   2,
		readyReplicas: 2,
		rawConfig:     "[data]\n  dir = \"/var/lib/influxdb/data\"\n  wal-dir = \"/var/lib/influxdb/wal\"\n",
		dataPods:      []string{"data-0", "data-1"},
		maintenance:   map[string]map[string]interface{}{},
	}
}

func (f *fakeReindexK8s) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	path := r.URL.Path

	switch {
	case path == "/apis/apps/v1/namespaces/v1/statefulsets/data" && r.Method == http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{
			"spec": map[string]interface{}{
				"replicas": f.stsReplicas,
				"template": map[string]interface{}{
					"spec": map[string]interface{}{
						"containers": []map[string]interface{}{
							{
								"image": "influxdb:1.12.3-data",
								"volumeMounts": []map[string]string{
									{"name": "data-vol", "mountPath": "/var/lib/influxdb"},
								},
							},
						},
					},
				},
				"volumeClaimTemplates": []map[string]interface{}{
					{"metadata": map[string]string{"name": "data-vol"}},
				},
			},
			"status": map[string]int{"readyReplicas": f.readyReplicas},
		})
	case path == "/apis/apps/v1/namespaces/v1/statefulsets/data/scale" && r.Method == http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{
			"spec": map[string]int{"replicas": f.stsReplicas},
		})
	case path == "/apis/apps/v1/namespaces/v1/statefulsets/data/scale" && r.Method == http.MethodPatch:
		var payload struct {
			Spec struct {
				Replicas int `json:"replicas"`
			} `json:"spec"`
		}
		json.NewDecoder(r.Body).Decode(&payload)
		f.stsReplicas = payload.Spec.Replicas
		f.scaleCalls = append(f.scaleCalls, payload.Spec.Replicas)
		if payload.Spec.Replicas == 0 {
			f.readyReplicas = 0
			f.dataPods = nil
		} else {
			f.readyReplicas = payload.Spec.Replicas
			f.dataPods = []string{"data-0", "data-1"}
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"spec": map[string]int{"replicas": payload.Spec.Replicas}})
	case path == "/api/v1/namespaces/v1/configmaps/data-config" && r.Method == http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]string{"influxdb.conf": f.rawConfig},
		})
	case path == "/api/v1/namespaces/v1/configmaps/data-config" && r.Method == http.MethodPatch:
		var payload struct {
			Data map[string]string `json:"data"`
		}
		json.NewDecoder(r.Body).Decode(&payload)
		f.rawConfig = payload.Data["influxdb.conf"]
		json.NewEncoder(w).Encode(map[string]interface{}{"data": payload.Data})
	case path == "/api/v1/namespaces/v1/persistentvolumeclaims" && r.Method == http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{
			"items": []map[string]interface{}{
				{"metadata": map[string]string{"name": "data-vol-data-0"}},
				{"metadata": map[string]string{"name": "data-vol-data-1"}},
			},
		})
	case path == "/api/v1/namespaces/v1/pods" && r.Method == http.MethodGet:
		items := []map[string]interface{}{}
		for _, name := range f.dataPods {
			items = append(items, map[string]interface{}{
				"metadata": map[string]string{"name": name},
				"spec":     map[string]string{"nodeName": "node-a"},
				"status": map[string]interface{}{
					"phase":      "Running",
					"conditions": []map[string]string{{"type": "Ready", "status": "True"}},
				},
			})
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
	case path == "/api/v1/namespaces/v1/pods" && r.Method == http.MethodPost:
		var pod map[string]interface{}
		json.NewDecoder(r.Body).Decode(&pod)
		name := pod["metadata"].(map[string]interface{})["name"].(string)
		pod["status"] = map[string]interface{}{"phase": "Succeeded"}
		f.maintenance[name] = pod
		spec := pod["spec"].(map[string]interface{})
		container := spec["containers"].([]interface{})[0].(map[string]interface{})
		script := container["args"].([]interface{})[0].(string)
		f.scripts = append(f.scripts, script)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(pod)
	case strings.HasPrefix(path, "/api/v1/namespaces/v1/pods/") && strings.HasSuffix(path, "/log"):
		json.NewEncoder(w).Encode("build complete\n")
	case strings.HasPrefix(path, "/api/v1/namespaces/v1/pods/") && r.Method == http.MethodGet:
		name := strings.TrimPrefix(path, "/api/v1/namespaces/v1/pods/")
		pod, ok := f.maintenance[name]
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(pod)
	case strings.HasPrefix(path, "/api/v1/namespaces/v1/pods/") && r.Method == http.MethodDelete:
		name := strings.TrimPrefix(path, "/api/v1/namespaces/v1/pods/")
		delete(f.maintenance, name)
		f.deletedPods = append(f.deletedPods, name)
		json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
	default:
		http.Error(w, "unexpected "+r.Method+" "+path, http.StatusNotFound)
	}
}

func TestExecuteReindexAgainstFakeCluster(t *testing.T) {
	fake := newFakeReindexK8s()
	server := httptest.NewServer(fake)
	defer server.Close()

	conn := &K8sConnection{
		APIServer: server.URL,
		Targets: AppTargets{
			Namespace:       "v1",
			DataConfigMap:   "data-config",
			DataConfigKey:   "influxdb.conf",
			DataStatefulSet: "data",
		},
	}

	plan, err := buildReindexStatus(conn)
	if err != nil {
		t.Fatalf("buildReindexStatus() error: %v", err)
	}
	if len(plan.Nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(plan.Nodes))
	}
	for _, node := range plan.Nodes {
		if !node.PVCFound {
			t.Fatalf("PVC not found for node %d", node.Ordinal)
		}
	}

	reindexJobMu.Lock()
	reindexJob = &ReindexJob{
		ID:    "test-job",
		State: "running",
		Phase: "starting",
		Nodes: []ReindexJobNode{{Ordinal: 0, State: "pending"}, {Ordinal: 1, State: "pending"}},
	}
	reindexJobMu.Unlock()

	executeReindex(conn, plan, true, "test-job")

	job := reindexJobSnapshot()
	if job.State != "succeeded" {
		t.Fatalf("job state = %q, message = %q, error = %q", job.State, job.Message, job.Error)
	}
	for _, node := range job.Nodes {
		if node.State != "succeeded" {
			t.Errorf("node %d state = %q", node.Ordinal, node.State)
		}
	}
	if len(fake.scaleCalls) < 2 || fake.scaleCalls[0] != 0 || fake.scaleCalls[len(fake.scaleCalls)-1] != 2 {
		t.Errorf("unexpected scale calls: %v", fake.scaleCalls)
	}
	if len(fake.scripts) != 2 {
		t.Fatalf("expected 2 maintenance pods, got %d", len(fake.scripts))
	}
	for _, script := range fake.scripts {
		if !strings.Contains(script, "name _series") || !strings.Contains(script, "buildtsi") {
			t.Errorf("maintenance script missing expected commands:\n%s", script)
		}
	}
	if len(fake.deletedPods) != 2 {
		t.Errorf("expected 2 maintenance pod deletions, got %d", len(fake.deletedPods))
	}
	if !strings.Contains(fake.rawConfig, `index-version = "tsi1"`) {
		t.Errorf("TSI config was not applied:\n%s", fake.rawConfig)
	}
}

func TestReindexRunRequiresConfirmation(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/reindex/run", strings.NewReader(`{"confirmation":"nope"}`))
	recorder := httptest.NewRecorder()
	reindexRunHandler(recorder, req)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}
