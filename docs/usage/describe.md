# oc aibomrun describe

```sh
oc aibomrun describe <name>
```

Prints a human-readable summary of a single AIBOM instead of a raw YAML dump:

- job, intent, runtime, status, and signature and telemetry-series checks
- model
- dataset, declared versus auto-detected, flagging mismatches
- source provenance
- training, fine-tuning or inference settings, where present
- environment
- pods and their container images
- hardware performance (GPU, CPU, memory, network and storage)
- AIBOM metadata

`-b`/`--brief` leaves out the pod list, the performance detail tables (showing only each metric's average) and the AIBOM metadata.

## Performance detail

The "Hardware Performance" section shows each metric's min, avg, max, limit and p95, and its first, middle and last-third breakdown across the run. MAX is yellow within 10% of the limit and red at or above it. Use `oc aibomrun graph` to see the full time series.

## Inference performance

For an inference AIBOM whose serving engine has its own telemetry (vLLM, TGI, SGLang or LMDeploy), an "Inference Performance" section shows the serving-level metrics: time to first token, inter-token latency, queue depth, KV-cache usage and throughput. It uses the same min, avg, max, p95 and segment detail. Engines export different subsets: TGI has no time to first token or KV-cache metric.

This section is separate from Hardware Performance because it describes the serving application's behavior, not the hardware underneath. It's absent on an AIBOM that predates the field, or whose serving engine isn't covered yet.

## Pre-pulled models

For a KServe model pre-pulled onto a PVC, the Model section also shows how the name was determined (`via: model_files_readme` means it came from the model's own README rather than the PVC folder name), plus the pinned `Revision`, `Base Model` and `Size` read from the model's files.

This is identification, not verification: nothing checks the files against the weights. `diff` flags a changed `model.revision`.

## Signature

A `Signature:` line reports whether the AIBOM's Ed25519 signature checks out:

| Status | Meaning |
|--------|---------|
| `✓ Verified` (green) | The signature matches the AIBOM's data, and the embedded public key matches the one the cluster currently publishes. The only status to read as "trust this". |
| `not signed` | No signature present, for example an AIBOM created before signing shipped, or in a namespace with no signing key. Not itself a bad sign. |
| `signed (unconfirmed)` (yellow) | The signature is internally consistent, but the cluster's published key couldn't be checked (no RBAC, no network, or the ConfigMap doesn't exist yet). It proves the signature matches some key, not that the key is the cluster's real one. |
| `⚠ KEY MISMATCH` (yellow) | The signature is valid, but the embedded key doesn't match the cluster's current published key. This can follow a legitimate key rotation, or mean the embedded key was forged. |
| `✗ INVALID SIGNATURE` (red) | The signature does not match the data: tampering or corruption. |

## Telemetry series

When the AIBOM has a persisted telemetry time series, a `Telemetry Series:` line reports whether that object's `spec.seriesJson` still hashes to the sha256 recorded in the signed data. AIBOMs without a stored series print no such line. To chart the series, see [graph](graph.md).

## In-pod data

An `In-pod Data:` line (records from aibom-operator 1.2.0 format on) reports the watcher's HMAC check of each pod's discovery, storage and dataset data, from the record's `data_integrity`. It reads `✓ Verified` (green) when every source checked out, and otherwise lists each one that didn't, in yellow, as `<pod> <source> <status>`:

| Status | Meaning |
|--------|---------|
| `unverified` | The namespace had no key to check against, so the data is in the record unchecked. |
| `dropped` | The signature was missing or didn't match, so the data was left out and that pod's hardware, storage or dataset fields are empty. This follows a key change for pods that were already running, or a forged write. |

The record's own `Signature:` stays valid either way: it covers the data that was kept. A `verified` source came from something holding the namespace's key, which anyone who can create pods there can arrange. The CycloneDX export carries these as `aibomrun:integrity:<pod>:<source>` properties.

## Warnings

A yellow `Warning:` line appears for each entry in the AIBOM's `warnings` (records from aibom-operator 1.1.0 format on): metrics the run should have had but Prometheus didn't return, such as GPU utilization for a pod with GPUs, or any of its serving engine's metrics. The usual cause is an exporter or engine that renamed its metrics. The CycloneDX export carries them as `aibomrun:warning:<i>` properties.

| Status | Meaning |
|--------|---------|
| `✓ Verified` (green) | The content matches the digest, and the AIBOM's own signature is `✓ Verified`, so the digest itself is authenticated. |
| `digest matches (AIBOM not verified)` (yellow) | The content matches, but the AIBOM's signature isn't verified. The digest lives inside the AIBOM's data, so this only shows the series wasn't changed independently of the AIBOM. |
| `✗ DIGEST MISMATCH` (red) | The object's content or size no longer matches the signed digest: it was altered or replaced afterward. |
| `missing` (yellow) | The referenced object no longer exists. |
| `unconfirmed` (yellow) | It couldn't be checked: no RBAC to read `aibomtelemetries`, no cluster, or a reference shape this version doesn't understand. |
