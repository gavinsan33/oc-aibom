package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gavinsan33/oc-aibomrun/internal/aibom"
)

func describeOutput(t *testing.T, raw string) string {
	t.Helper()
	var data aibom.Data
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	printDescribe(&buf, aibom.AIBOM{Name: "a", Data: data}, aibom.VerifyResult{}, aibom.SeriesResult{}, true)
	return buf.String()
}

func TestDescribeShowsNoDatasetMessage(t *testing.T) {
	// Inference AIBOMs have no dataset block at all.
	out := describeOutput(t, `{"experiment_intent": "inference"}`)
	if !strings.Contains(out, "Dataset:\n  No dataset was detected for this workload.\n") {
		t.Fatalf("missing empty-dataset message:\n%s", out)
	}
	if strings.Contains(out, "Declared:") {
		t.Fatalf("an empty Declared line was printed:\n%s", out)
	}
}

func TestDescribeShowsDataIntegrity(t *testing.T) {
	out := describeOutput(t, `{"data_integrity": {"p2": {"dataset": "dropped", "discovery": "verified"}, "p1": {"discovery": "unverified"}}}`)
	if !strings.Contains(out, "In-pod Data:       p1 discovery unverified; p2 dataset dropped\n") {
		t.Fatalf("integrity issues not shown:\n%s", out)
	}
	out = describeOutput(t, `{"data_integrity": {"p1": {"discovery": "verified", "dataset": "verified"}}}`)
	if !strings.Contains(out, "In-pod Data:       ✓ Verified (2 sources, 1 pods)\n") {
		t.Fatalf("all-verified line not shown:\n%s", out)
	}
	if strings.Contains(describeOutput(t, `{}`), "In-pod Data:") {
		t.Fatal("an In-pod Data line was printed for a record without data_integrity")
	}
}

func TestDescribeShowsWarnings(t *testing.T) {
	out := describeOutput(t, `{"warnings": ["GPUs were allocated but Prometheus returned no gpu_utilization"]}`)
	if !strings.Contains(out, "Warning:           GPUs were allocated but Prometheus returned no gpu_utilization\n") {
		t.Fatalf("warning not shown:\n%s", out)
	}
	if strings.Contains(describeOutput(t, `{}`), "Warning:") {
		t.Fatal("a Warning line was printed for a record without warnings")
	}
}

func TestDescribeKeepsDeclaredDataset(t *testing.T) {
	out := describeOutput(t, `{"dataset": {"declared": {"name": "tatsu-lab/alpaca", "declared_via": "cli_arg"}}}`)
	if !strings.Contains(out, "Declared:      tatsu-lab/alpaca") || strings.Contains(out, "No dataset") {
		t.Fatalf("declared dataset not shown:\n%s", out)
	}
}

func TestDescribeShowsUnsetInferenceSettingsAsDash(t *testing.T) {
	// The webhook writes settings the server wasn't started with as JSON null;
	// they used to decode to 0/false and print as if they were set.
	out := describeOutput(t, `{"inference": {"serving_engine": "vllm", "max_model_len": 10000,
		"tensor_parallel_size": null, "pipeline_parallel_size": null, "data_parallel_size": null,
		"enable_expert_parallel": null, "temperature": 0.7, "top_p": 0.9, "top_k": "20", "max_tokens": null}}`)
	for _, want := range []string{
		"Max Model Len:        10000\n",
		"Tensor/Pipeline/Data Parallel: - / - / -\n",
		"Expert Parallel:      -\n",
		"Temperature/TopP/TopK: 0.7 / 0.9 / 20\n",
		"Max Tokens:           -\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestDescribeKeepsZeroSettings(t *testing.T) {
	out := describeOutput(t, `{"training": {"random_seed": 0, "learning_rate": null}}`)
	if !strings.Contains(out, "Random Seed:            0\n") || !strings.Contains(out, "Learning Rate:          -\n") {
		t.Fatalf("zero vs unset not distinguished:\n%s", out)
	}
}

func TestWithUnitUsesShortNames(t *testing.T) {
	for _, c := range []struct{ value, unit, want string }{
		{"12.00", "percent", "12.00%"},
		{"113.62", "watts", "113.62 W"},
		{"0.24", "seconds", "0.24 s"},
		{"172.06", "tokens_per_sec", "172.06 tok/s"},
		{"7.14", "MBps", "7.14 MB/s"},
		{"7.95", "Mbps", "7.95 Mbps"},
		{"3", "", "3"},
	} {
		if got := withUnit(c.value, c.unit); got != c.want {
			t.Errorf("withUnit(%q, %q) = %q, want %q", c.value, c.unit, got, c.want)
		}
	}
}

// aibom-webhook #115/#208: per-pod GPU counts, images and the node count.
func TestDescribeShowsPodGPUsImagesAndNodes(t *testing.T) {
	var data aibom.Data
	raw := `{"environment": {"gpu_type": "H100", "gpu_count": 16, "node_count": 2},
	  "execution_metadata": {"pods": [{"pod_name": "p0", "gpu_count": 8, "containers": [
	    {"name": "train", "image": "quay.io/x/train:v1", "image_id": "quay.io/x/train@sha256:abc"}]}]}}`
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	printDescribe(&buf, aibom.AIBOM{Name: "a", Data: data}, aibom.VerifyResult{}, aibom.SeriesResult{}, false)
	out := buf.String()
	for _, want := range []string{"H100 x16 (2 nodes)", "gpus=8", "    train  image=quay.io/x/train:v1  id=quay.io/x/train@sha256:abc"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}
