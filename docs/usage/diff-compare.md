# oc aibomrun compare and diff

## compare

```sh
oc aibomrun compare <name> <name> [<name>...]
oc aibomrun compare <name> <name> --changed
```

A side-by-side comparison of two or more AIBOMs, matching the console plugin's
compare view. It prints two tables:

- **Fields** — one row per compared field (job and intent, model config,
  dataset declaration and drift, git provenance, training setup,
  hardware/driver/library environment, record format), one column per run.
  Fields whose values aren't identical across every run are marked with `*`.
  Libraries are shown as a count when every run imported the same versions;
  otherwise only the libraries that differ are listed, one per line, with how
  many others match.
- **Hardware Performance** — a Runtime row, then one row per metric (GPU
  utilization, memory and power, CPU and memory usage, network RX/TX, storage
  read/write), one column per run. When exactly two AIBOMs are compared,
  `DELTA` and `CHANGE` columns quantify the second relative to the first
  (sign-colored).

When any run has serving-engine telemetry, a third **Inference Performance**
table follows, laid out the same way.

`--changed` hides the field rows that are identical across runs, leaving only
what differs.

## diff

```sh
oc aibomrun diff <name-a> <name-b>
```

A convenience alias for `compare <name-a> <name-b> --changed`: the same two
tables, but the Fields table shows only the fields that differ.
