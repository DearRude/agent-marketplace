## REMOVED Requirements

### Requirement: Windows compiler builds without enabling pruning

**Reason**: Windows SDK materialization now prunes stale outputs with handle-derived identities instead of refusing every pruning request.

**Migration**: Callers that previously received an unsupported-platform error for Windows pruning can request sync or explicit stale pruning. Changed, hard-linked, or replaced payloads are preserved and reported.

## ADDED Requirements

### Requirement: Windows compiler builds and prunes stale SDK output

The harness compiler package SHALL support native Windows source builds and preserve the existing in-memory conversion contract. On Windows, SDK materialization that enables stale-output pruning, including sync write mode, SHALL remove stale regular files through a captured-directory quarantine. At discovery, revalidation, quarantine, and empty-parent cleanup it MUST compare compatible filesystem identities. A payload whose identity or bytes changed after discovery MUST be preserved and reported. Multiply linked stale payloads and an empty parent directory replaced after pruning MUST refuse without deleting foreign bytes. These checks do not exclude concurrent writers or guarantee detection of changes between checks. This does not claim Windows CLI or release parity.

#### Scenario: Windows in-memory conversion preserves expected artifacts

- **WHEN** native Windows Go tests convert a valid Devin converted-command skill in memory
- **THEN** the compiler returns the expected artifact path and exact bytes without error diagnostics

#### Scenario: Windows SDK prunes stale output

- **WHEN** a Windows output root contains a compiled skill and an unrelated stale file, and a caller materializes the skill in sync prune mode
- **THEN** the skill bytes remain, the stale file is removed, and no staging or quarantine entry remains

#### Scenario: Windows SDK prune preserves a replaced stale payload

- **WHEN** a Windows stale file selected for pruning is replaced after discovery and before quarantine verification
- **THEN** pruning returns a stale-prune conflict, preserves the observed replacement bytes, and leaves no staging entry

#### Scenario: Windows SDK prune refuses multiply linked payloads

- **WHEN** a Windows stale file selected for pruning has another hard link outside the output root
- **THEN** pruning returns an unsafe-file error, preserves both links and their bytes, and leaves no staging or quarantine entry

#### Scenario: Windows SDK prune preserves a replaced empty parent directory

- **WHEN** a Windows empty parent directory captured during stale discovery is replaced after the stale file is removed and before the parent is deleted
- **THEN** pruning returns a generation conflict and preserves both the original parent directory and the replacement directory
