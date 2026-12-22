# Proposal

## Why

Windows SDK materialization still refuses stale-output pruning. Discovery and revalidation also compare metadata-only identities that are not comparable with handle identities on Windows, so a later prune implementation would be unsafe.

## What Changes

Compare handle-derived identities throughout stale discovery, revalidation, and empty-parent cleanup. Enable Windows SDK pruning through the same captured-directory quarantine protocol used on Unix, with no-replace restoration. Extend the native contribution gate with prune success and safety witnesses. Keep Unix prune behavior. Do not claim Windows CLI or release parity.

## Capabilities

### Modified Capabilities

- `harness-compilation`: Windows SDK stale-output pruning with comparable identities and safety refusals.

## Release note

none — extends source-only Windows contributor coverage; it does not enable Windows releases.
