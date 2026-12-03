// Package aibom contains types and Kubernetes API logic for the AIBOM
// custom resource (group aibom.io, kind AIBOM), produced by
// aibom-operator's postprocessing job for each instrumented
// training/fine-tuning/inference workload.
package aibom

import (
	"sort"
	"strings"
	"time"
)

// AIBOM mirrors the schema-enforced top-level fields of an AIBOM custom
// resource's spec, plus the free-form spec.data document (preserved
// unknown fields in the CRD, compiled by postprocess.py's compile_aibom()).
type AIBOM struct {
	Name             string
	Namespace        string
	JobName          string `json:"jobName"`
	ModelName        string `json:"modelName"`
	ExperimentIntent string `json:"experimentIntent"`
	CollectedAt      string `json:"collectedAt"`
	Data             Data   `json:"data"`

	// Signature and SignaturePublicKey are base64 Ed25519 values postprocess.py
	// writes at creation time (see aibom-operator's CLAUDE.md, "Compiled
	// AIBOM Signing"). Empty on an AIBOM created before that feature shipped, or
	// in a namespace with no aibom-compiled-signing-key Secret -- not itself a
	// sign of tampering, see Verify's Unsigned status.
	Signature          string `json:"signature,omitempty"`
	SignaturePublicKey string `json:"signaturePublicKey,omitempty"`

	// RawData is spec.data decoded as a generic JSON tree (not the typed Data
	// struct above), preserved specifically for Verify. The signature was
	// computed by RFC-8785-canonicalizing the *exact* JSON postprocess.py held
	// in memory; re-marshaling the typed Data struct would not reproduce that --
	// struct field order isn't alphabetical, omitempty can drop fields that were
	// present-but-empty in the original, and Data doesn't necessarily mirror
	// every key compile_aibom() ever emits. RawData sidesteps all of that by
	// never going through the typed struct at all.
	RawData map[string]any `json:"-"`
}

// Data mirrors the fields compile_aibom() writes into spec.data.
type Data struct {
	ExperimentIntent string `json:"experiment_intent"`
	// ExperimentIntentDeclaredVia is "annotation" or "inferred_from_model_detection"
	// (empty on an AIBOM predating this field, or when ExperimentIntent fell
	// through to "unknown" with nothing to attribute it to) -- see
	// aibom-operator's CLAUDE.md, "Experiment Intent Detection".
	ExperimentIntentDeclaredVia string              `json:"experiment_intent_declared_via"`
	ExperimentName              string              `json:"experiment_name"`
	ExperimentDescription       string              `json:"experiment_description"`
	SourceCode                  SourceCode          `json:"source_code"`
	ExecutionMetadata           ExecutionMetadata   `json:"execution_metadata"`
	Model                       Model               `json:"model"`
	Dataset                     Dataset             `json:"dataset"`
	Training                    *Training           `json:"training,omitempty"`
	FineTuning                  *FineTuning         `json:"fine_tuning,omitempty"`
	Inference                   *Inference          `json:"inference,omitempty"`
	Environment                 Environment         `json:"environment"`
	ResourceUtilization         ResourceUtilization `json:"resource_utilization"`
	// Metrics the run should have had but Prometheus didn't return, usually
	// an exporter that renamed its metrics. Record format 1.1.0+.
	Warnings []string `json:"warnings,omitempty"`
	// DataIntegrity maps a pod to the watcher's HMAC check of each of its
	// in-pod sources ("discovery", "storage", "dataset"): "verified",
	// "unverified" (no key) or "dropped". Record format 1.2.0+.
	DataIntegrity map[string]map[string]string `json:"data_integrity,omitempty"`
	Metadata      Metadata                     `json:"_metadata"`
}

type SourceCode struct {
	GitRepository string `json:"git_repository"`
	GitCommit     string `json:"git_commit"`
	GitBranch     string `json:"git_branch"`
	DeclaredVia   string `json:"declared_via"`
	Dirty         bool   `json:"dirty"`
}

// Status/ExitCode reflect how the pod's containers actually terminated (e.g.
// "OOMKilled"/137, "Completed"/0), read by the watcher from the live Pod
// object at postprocess time -- not something knowable at pod startup. Both
// are nil when no container ever reported a terminated state to the watcher.
type Pod struct {
	PodName      string `json:"pod_name"`
	PodUID       string `json:"pod_uid"`
	PodNamespace string `json:"pod_namespace"`
	PodIP        string `json:"pod_ip"`
	NodeName     string `json:"node_name"`
	StartTime    string `json:"start_time"`
	Status       string `json:"status"`
	ExitCode     *int   `json:"exit_code"`
	// The pod's own GPU count (its claim, else what discovery saw) and its
	// app containers' images, both absent on AIBOMs from before aibom-webhook
	// #115/#208. ImageID is the kubelet-reported image, with the digest.
	GPUCount   *int           `json:"gpu_count,omitempty"`
	Containers []PodContainer `json:"containers,omitempty"`
}

type PodContainer struct {
	Name    string `json:"name"`
	Image   string `json:"image"`
	ImageID string `json:"image_id"`
}

// ExecutionMetadata's DurationSeconds is a pointer since compile_aibom()
// omits it whenever no pod start_time was available to compute it from --
// not the same as a zero-second run. It's the only new value added on top
// of Pods; the start/end timestamps it's derived from (the earliest of
// Pods[].StartTime, and _metadata.generated_at) are deliberately not
// duplicated here, so there's a single source of truth for each timestamp.
type ExecutionMetadata struct {
	JobID           string   `json:"job_id"`
	Namespace       string   `json:"namespace"`
	Pods            []Pod    `json:"pods"`
	DurationSeconds *float64 `json:"duration_seconds"`
	// Status rolls up every pod's own Status (OOMKilled wins over any other
	// non-Completed status even if only one JobSet sibling hit it); "" if no
	// pod reported a status at all.
	Status string `json:"status"`
}

// Duration renders DurationSeconds as a compact human-readable string (e.g.
// "1h5m30s", "45s"), or "-" if it wasn't available. Keeping the raw seconds
// in the stored AIBOM data and doing this formatting here, at display time,
// means any future change to how duration is presented doesn't require
// re-collecting or reformatting already-created (immutable) AIBOMs.
func (e ExecutionMetadata) Duration() string {
	if e.DurationSeconds == nil {
		return "-"
	}
	d := time.Duration(*e.DurationSeconds) * time.Second
	return d.String()
}

// EarliestPodStart returns the start_time of whichever pod started first (a
// JobSet can have sibling pods that started at slightly different times), or
// "" if no pod reported one. Computed here at display time from Pods rather
// than stored separately, so there's one source of truth for pod start
// times. String comparison is sufficient since start_time is always
// ISO-8601 in the same format, where lexicographic order matches
// chronological order.
func (e ExecutionMetadata) EarliestPodStart() string {
	var earliest string
	for _, p := range e.Pods {
		if p.StartTime == "" {
			continue
		}
		if earliest == "" || p.StartTime < earliest {
			earliest = p.StartTime
		}
	}
	return earliest
}

type SpeculativeDecoding struct {
	Enabled              bool   `json:"enabled"`
	DraftModel           string `json:"draft_model"`
	NumSpeculativeTokens int    `json:"num_speculative_tokens"`
}

type Model struct {
	Name                string               `json:"name"`
	Version             string               `json:"version"`
	Architecture        string               `json:"architecture"`
	Framework           string               `json:"framework"`
	Quantization        string               `json:"quantization"`
	QuantizationBits    int                  `json:"quantization_bits"`
	Dtype               string               `json:"dtype"`
	SpeculativeDecoding *SpeculativeDecoding `json:"speculative_decoding,omitempty"`

	// Populated only when the webhook could read the model's own files
	// (a pre-pulled pvc:// model), see aibom-operator's
	// detect_model_from_storage. Identification, not verification.
	NameDeclaredVia string `json:"name_declared_via,omitempty"`
	Revision        string `json:"revision,omitempty"`
	BaseModel       string `json:"base_model,omitempty"`
	SizeBytes       int64  `json:"size_bytes,omitempty"`
}

type DeclaredDataset struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Source      string `json:"source"`
	License     string `json:"license"`
	DeclaredVia string `json:"declared_via"`
}

type AutoDetectedDataset struct {
	DatasetName string `json:"dataset_name"`
	Version     string `json:"version"`
	License     string `json:"license"`
	// Pointer so a JSON null (the detector's "not reconciled" -- declared was
	// itself inferred from runtime, so there's nothing independent to compare)
	// is distinct from false (a genuine declared-vs-detected mismatch).
	MatchesDeclared *bool    `json:"matches_declared"`
	SeenVia         []string `json:"seen_via"`
}

type Dataset struct {
	Declared     DeclaredDataset       `json:"declared"`
	AutoDetected []AutoDetectedDataset `json:"auto_detected"`
}

// Training's numeric fields use FlexInt/FlexFloat: postprocess.py's
// detect_trl_from_command falls back to the raw CLI string on a failed
// int()/float() conversion instead of dropping the field.
type Training struct {
	Optimizer string `json:"optimizer"`
	// Pointers so a JSON null (not recorded) stays distinguishable from 0.
	LearningRate            *FlexFloat `json:"learning_rate"`
	BatchSize               *FlexInt   `json:"batch_size"`
	Epochs                  *FlexInt   `json:"epochs"`
	RandomSeed              *FlexInt   `json:"random_seed"`
	ParallelizationStrategy string     `json:"parallelization_strategy"`
	MixedPrecision          string     `json:"mixed_precision,omitempty"`
	// How MixedPrecision was found: "accelerator", "deepspeed", "fsdp",
	// "training_arguments", "fp8_hook", "autocast", "accelerate_env" or
	// "cli_arg".
	MixedPrecisionDeclaredVia string       `json:"mixed_precision_declared_via,omitempty"`
	Precision                 *Precision   `json:"precision,omitempty"`
	Distributed               *Distributed `json:"distributed,omitempty"`
	// All nil on AIBOMs from before the webhook recorded them, and whenever
	// nothing was observed or declared.
	OptimizerConfig *OptimizerConfig `json:"optimizer_config,omitempty"`
	LRScheduler     *LRScheduler     `json:"lr_scheduler,omitempty"`
	Determinism     *Determinism     `json:"determinism,omitempty"`
}

// OptimizerConfig is the optimizer the run built (DeclaredVia
// "runtime_optimizer", from aibom-operator's torch.optim.Optimizer
// hook) or, failing that, the settings TrainingArguments or the training
// CLI declared for it ("training_arguments", "cli_arg"). Params holds the
// settings every param group shares, under torch's names (lr, betas, eps,
// weight_decay, ...); a setting that differs between groups is in
// ParamGroups instead, one map per group plus its "param_tensors" count.
// Loosely typed: the key set depends on the optimizer class.
type OptimizerConfig struct {
	Class       string           `json:"class,omitempty"`
	Params      map[string]any   `json:"params,omitempty"`
	ParamGroups []map[string]any `json:"param_groups,omitempty"`
	OptimArgs   string           `json:"optim_args,omitempty"`
	DeclaredVia string           `json:"declared_via,omitempty"`
}

// Precision is the numerical-precision detail aibom-operator's
// runtime hooks saw: the TF32 switches (nil when not captured, which isn't
// the same as false), each distinct enabled torch.autocast "device:dtype",
// FP8 training, an FSDP mixed-precision policy, and DeepSpeed's bf16/fp16.
type Precision struct {
	TF32Matmul             *bool               `json:"tf32_matmul,omitempty"`
	TF32Cudnn              *bool               `json:"tf32_cudnn,omitempty"`
	Float32MatmulPrecision string              `json:"float32_matmul_precision,omitempty"`
	Autocast               []string            `json:"autocast,omitempty"`
	FP8                    *FP8                `json:"fp8,omitempty"`
	FSDPMixedPrecision     *FSDPMixedPrecision `json:"fsdp_mixed_precision,omitempty"`
	DeepSpeed              string              `json:"deepspeed,omitempty"`
}

// FP8 is the FP8 training backend ("transformer_engine", "torchao",
// "msamp"; empty when accelerate reported fp8 without naming one) and, for
// Transformer Engine, its recipe class.
type FP8 struct {
	Backend string `json:"backend,omitempty"`
	Recipe  string `json:"recipe,omitempty"`
}

// FSDPMixedPrecision is an FSDP policy's dtypes: BufferDtype is FSDP1's
// MixedPrecision, OutputDtype FSDP2's MixedPrecisionPolicy.
type FSDPMixedPrecision struct {
	Policy      string `json:"policy,omitempty"`
	ParamDtype  string `json:"param_dtype,omitempty"`
	ReduceDtype string `json:"reduce_dtype,omitempty"`
	BufferDtype string `json:"buffer_dtype,omitempty"`
	OutputDtype string `json:"output_dtype,omitempty"`
}

// Distributed is the run's distributed topology. Each group says where it
// was found: WorldDeclaredVia is "environment", "accelerator",
// "accelerate_config" or "cli_arg"; ParallelSizesDeclaredVia "megatron",
// "device_mesh", "cli_arg" or "deepspeed_engine". Strategies lists every
// kind of parallelism seen ("data_parallel", "fsdp", "deepspeed",
// "tensor_parallel", "pipeline_parallel", "context_parallel",
// "expert_parallel"), so combinations like FSDP + TP are expressible.
type Distributed struct {
	WorldSize                *int                  `json:"world_size,omitempty"`
	Nodes                    *int                  `json:"nodes,omitempty"`
	ProcessesPerNode         *int                  `json:"processes_per_node,omitempty"`
	WorldDeclaredVia         string                `json:"world_declared_via,omitempty"`
	TensorParallelSize       *int                  `json:"tensor_parallel_size,omitempty"`
	PipelineParallelSize     *int                  `json:"pipeline_parallel_size,omitempty"`
	ContextParallelSize      *int                  `json:"context_parallel_size,omitempty"`
	ExpertParallelSize       *int                  `json:"expert_parallel_size,omitempty"`
	DataParallelSize         *int                  `json:"data_parallel_size,omitempty"`
	ParallelSizesDeclaredVia string                `json:"parallel_sizes_declared_via,omitempty"`
	DeviceMesh               map[string]int        `json:"device_mesh,omitempty"`
	FSDP                     *DistributedFSDP      `json:"fsdp,omitempty"`
	DeepSpeed                *DistributedDeepSpeed `json:"deepspeed,omitempty"`
	Strategies               []string              `json:"strategies,omitempty"`
}

// DistributedFSDP: ShardingStrategy is FSDP1's name (FULL_SHARD,
// HYBRID_SHARD, ...; HYBRID_SHARD also for FSDP2 on a 2-D mesh),
// ReshardAfterForward FSDP2's switch.
type DistributedFSDP struct {
	Version             *int   `json:"version,omitempty"`
	ShardingStrategy    string `json:"sharding_strategy,omitempty"`
	ReshardAfterForward *bool  `json:"reshard_after_forward,omitempty"`
	CPUOffload          *bool  `json:"cpu_offload,omitempty"`
	DeclaredVia         string `json:"declared_via,omitempty"`
}

// DistributedDeepSpeed: the offload devices are "none", "cpu" or "nvme".
type DistributedDeepSpeed struct {
	ZeroStage        *int   `json:"zero_stage,omitempty"`
	OffloadOptimizer string `json:"offload_optimizer,omitempty"`
	OffloadParam     string `json:"offload_param,omitempty"`
	DeclaredVia      string `json:"declared_via,omitempty"`
}

// LRScheduler comes from TrainingArguments or the training CLI. WarmupSteps
// is a float because transformers 5 accepts a fraction of training steps there.
type LRScheduler struct {
	Type        string   `json:"type,omitempty"`
	WarmupRatio *float64 `json:"warmup_ratio,omitempty"`
	WarmupSteps *float64 `json:"warmup_steps,omitempty"`
	DeclaredVia string   `json:"declared_via,omitempty"`
}

// Determinism is what the run's reproducibility depends on. Seeds maps a
// generator ("python", "numpy", "torch") to its most recent explicit seed,
// an int or (for a string seed, or an int past 2^53) a string, so values are
// `any`. SeedHistory lists a generator's distinct seeds in the order first
// seen, only when it was seeded with more than one. The flag pointers are
// nil when not captured, which isn't the same as false.
type Determinism struct {
	Seeds                           map[string]any   `json:"seeds,omitempty"`
	SeedHistory                     map[string][]any `json:"seed_history,omitempty"`
	DataSeed                        any              `json:"data_seed,omitempty"`
	FullDeterminism                 bool             `json:"full_determinism,omitempty"`
	CudnnDeterministic              *bool            `json:"cudnn_deterministic,omitempty"`
	CudnnBenchmark                  *bool            `json:"cudnn_benchmark,omitempty"`
	DeterministicAlgorithms         *bool            `json:"deterministic_algorithms,omitempty"`
	DeterministicAlgorithmsWarnOnly bool             `json:"deterministic_algorithms_warn_only,omitempty"`
	CublasWorkspaceConfig           string           `json:"cublas_workspace_config,omitempty"`
	PythonHashSeed                  string           `json:"python_hash_seed,omitempty"`
}

type FineTuning struct {
	AdaptationMethod string   `json:"adaptation_method"`
	LoRARank         *FlexInt `json:"lora_rank"`
	LoRAAlpha        *FlexInt `json:"lora_alpha"`
}

// Inference's numeric fields (other than MaxTokens, which is always parsed
// via _try_int from an annotation) use FlexInt/FlexFloat for the same
// reason as Training: detect_vllm_from_command falls back to the raw CLI
// string on a failed conversion.
type Inference struct {
	ServingEngine string `json:"serving_engine"`
	// Pointers so a JSON null (the setting wasn't passed) stays distinguishable
	// from a real 0/false -- describe prints "-" for nil instead of "0".
	MaxModelLen          *FlexInt   `json:"max_model_len"`
	TensorParallelSize   *FlexInt   `json:"tensor_parallel_size"`
	PipelineParallelSize *FlexInt   `json:"pipeline_parallel_size"`
	EnableExpertParallel *bool      `json:"enable_expert_parallel"`
	DataParallelSize     *FlexInt   `json:"data_parallel_size"`
	GPUMemoryUtilization *FlexFloat `json:"gpu_memory_utilization"`
	Temperature          *FlexFloat `json:"temperature"`
	TopP                 *FlexFloat `json:"top_p"`
	TopK                 *FlexInt   `json:"top_k"`
	MaxTokens            *FlexInt   `json:"max_tokens"`
	// Parsed from the vLLM command line; nil when the flag wasn't passed
	// (so seed 0 and "no seed" stay distinguishable).
	ServedModelName     string `json:"served_model_name,omitempty"`
	MaxNumSeqs          any    `json:"max_num_seqs,omitempty"`
	Seed                any    `json:"seed,omitempty"`
	TrustRemoteCode     any    `json:"trust_remote_code,omitempty"`
	EnforceEager        any    `json:"enforce_eager,omitempty"`
	EnablePrefixCaching any    `json:"enable_prefix_caching,omitempty"`
	// Performance is nil on an AIBOM predating this field, or whenever the
	// workload's serving_engine isn't one SERVING_TELEMETRY_QUERIES covers
	// (vLLM/llm-d, TGI, SGLang, LMDeploy) -- see aibom-operator's
	// CLAUDE.md, "Inference Performance Telemetry".
	Performance *InferencePerformance `json:"performance,omitempty"`
}

// InferencePerformance is the serving engine's own serving-level telemetry
// (TTFT, ITL, queue depth, KV-cache usage, throughput), under the same metric
// keys for every engine; an engine that doesn't export one (TGI has no TTFT,
// KV-cache or prompt throughput) just omits that key. A separate top-level concern
// from ResourceUtilization, which only covers hardware (GPU/CPU/network).
// Deliberately the same Metrics map[string]MetricStats shape as
// ResourceUtilization so the same min/max/avg/p95/segments rendering
// applies to both, just keyed by a different metric-name set. Has no Note
// field: postprocess.py's inference.performance never carries one.
type InferencePerformance struct {
	CollectedAt              string                 `json:"collected_at"`
	SummaryIncludesColdStart bool                   `json:"summary_includes_cold_start"`
	Metrics                  map[string]MetricStats `json:"metrics"`
}

// GPUCount, CPUCores, and NUMANodes use FlexInt: they're read straight from
// `grep`/`nproc`-style shell command stdout in generate_snapshot.py, with no
// int() cast applied before landing in spec.data.
type Environment struct {
	GPUType          string  `json:"gpu_type"`
	GPUCount         FlexInt `json:"gpu_count"`
	CPUModel         string  `json:"cpu_model"`
	CPUCores         FlexInt `json:"cpu_cores"`
	MemoryGB         float64 `json:"memory_gb"`
	NUMANodes        FlexInt `json:"numa_nodes"`
	CUDAVersion      string  `json:"cuda_version"`
	DriverVersion    string  `json:"driver_version"`
	FrameworkVersion string  `json:"framework_version"`
	KernelVersion    string  `json:"kernel_version"`
	// Distinct nodes of the GPU pods GPUCount adds up (aibom-webhook #115);
	// nil on older AIBOMs, whose GPUCount is the first pod's only.
	NodeCount *int `json:"node_count,omitempty"`
	// Optional sections from the discovery snapshot (all absent on older
	// AIBOMs). Values come straight from shell output, so they're loosely
	// typed and only ever displayed.
	GPUMemoryMB  []FlexInt      `json:"gpu_memory_mb,omitempty"`
	CPU          map[string]any `json:"cpu,omitempty"`
	Network      map[string]any `json:"network,omitempty"`
	Storage      map[string]any `json:"storage,omitempty"`
	KernelConfig map[string]any `json:"kernel_config,omitempty"`
	// From the workload's own Python process rather than discovery (also
	// absent on older AIBOMs). Libraries lists only what the process
	// imported. CUDAVersion above is the newest CUDA the driver supports;
	// TorchCUDAVersion is the toolkit torch was built against.
	PythonVersion    string            `json:"python_version,omitempty"`
	Libraries        map[string]string `json:"libraries,omitempty"`
	TorchCUDAVersion string            `json:"torch_cuda_version,omitempty"`
	TorchHIPVersion  string            `json:"torch_hip_version,omitempty"`
	CuDNNVersion     string            `json:"cudnn_version,omitempty"`
	NCCLVersion      string            `json:"nccl_version,omitempty"`
}

// LibraryList renders Libraries as "name version, ..." sorted by name, the
// same string the console plugin compares.
func (e Environment) LibraryList() string {
	names := make([]string, 0, len(e.Libraries))
	for n := range e.Libraries {
		names = append(names, n)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = n + " " + e.Libraries[n]
	}
	return strings.Join(parts, ", ")
}

type ResourceUtilization struct {
	CollectedAt              string                 `json:"collected_at"`
	SummaryIncludesColdStart bool                   `json:"summary_includes_cold_start"`
	Note                     string                 `json:"note"`
	Metrics                  map[string]MetricStats `json:"metrics"`
}

// MetricAvg returns the run-wide average for the named Metrics entry (e.g.
// "gpu_utilization"), or 0 if that metric wasn't collected. Replaces the
// flat avg_* fields the AIBOM used to carry directly on ResourceUtilization.
func (r ResourceUtilization) MetricAvg(key string) float64 {
	return r.Metrics[key].Avg
}

// MetricSegments is a first/middle/last-third breakdown of one telemetry
// metric's average across a run. A pointer is used because a segment can be
// legitimately absent (a run too short to fill three slices) rather than
// zero -- see compute_metric_stats() in aibom-operator's
// postprocess.py.
type MetricSegments struct {
	FirstThird  *float64 `json:"first_third"`
	MiddleThird *float64 `json:"middle_third"`
	LastThird   *float64 `json:"last_third"`
}

// MetricStats is the full min/max/avg/p95/segments breakdown of one
// telemetry metric across a run, as compiled by postprocess.py's
// compute_metric_stats(). Keyed in ResourceUtilization.Metrics by the same
// names as aibom-operator's TELEMETRY_QUERIES: gpu_utilization,
// gpu_memory_used, gpu_power, cpu_usage, memory_usage, network_receive,
// network_transmit.
// Limit is only present for memory_usage/cpu_usage (the only metrics with a
// Kubernetes resource-limit concept) and only when the workload's
// containers actually set one -- nil otherwise, not the same as a limit of
// 0. See CLAUDE.md's Segmented Performance Stats section for how it's
// resolved across a JobSet's sibling pods (the tightest limit wins).
type MetricStats struct {
	Unit     string         `json:"unit"`
	Min      float64        `json:"min"`
	Max      float64        `json:"max"`
	Avg      float64        `json:"avg"`
	P95      float64        `json:"p95"`
	Limit    *float64       `json:"limit"`
	Segments MetricSegments `json:"segments"`
}

type Metadata struct {
	AIBOMVersion string `json:"aibom_version"`
	GeneratedAt  string `json:"generated_at"`
	Generator    string `json:"generator"`
	// GeneratorVersion is the webhook release that built the record; empty
	// for records from before it was recorded.
	GeneratorVersion string `json:"generator_version"`
}
