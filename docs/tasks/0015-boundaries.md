---
id: 0015
title: "Согласовать границы независимых интеграций"
status: blocked
priority: low
created: 2026-06-19
---

## Зачем

Чтобы адаптеры одинаково интерпретировали результат проверки.

## Что сделать

Согласовать границы независимых интеграций. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task15.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 15: Canonical Boundary Contracts for Independent Guardy Integrations

## Source

GitHub issue: https://github.com/skosovsky/guardy/issues/1

## Context

Guardy is already used as a policy engine next to other libraries and host runtimes. The reported problem is not one missing helper. The problem is that host code has to build surrogate contracts around guardy: scope transport, typed argument validation, decision routing, error classification, and delivery safety.

Guardy must stay universal and independent. It must not import host runtime concepts, expose host-specific vocabulary, or make one neighboring library's model part of guardy's public API.

Backward compatibility is not required for this task. Prefer a clear break if it makes guardy's public contract smaller, stricter, and easier to reason about.

## Goal

Introduce canonical public contracts that let host code integrate guardy without:

- passing policy scope through string-keyed side channels;
- compiling a raw text pipeline and separately decoding typed arguments;
- mirroring guardy action, disposition, payload, and report types in application packages;
- deriving retry or hard-fail behavior from text fields;
- re-checking a supposedly guarded output at the delivery boundary.

## Non-Goals

- Do not add adapters tied to a specific neighboring library.
- Do not name external libraries in the public API, docs, tests, examples, or migration notes for this task.
- Do not preserve legacy API shape where it conflicts with the new contracts.
- Do not move application delivery formatting into guardy. Guardy decides safety and payload shape; transports still format bytes for their channel.

## Required API Changes

### 1. Typed Policy Scope Contract

Replace raw string-key scope as the primary integration path with typed scope requirements.

Required behavior:

- A pipeline can declare required scope fields as typed requirements at compile time.
- A run receives scope through an explicit scope provider/value object, not through hidden runtime state.
- Missing required scope fails closed before policy evaluation.
- Missing-scope errors expose machine-readable missing keys without requiring string parsing.
- A map-backed scope may remain as a low-level convenience, but examples and docs must teach the typed contract first.

The API must support Bring Your Own Types: host code can keep its own context structs and expose only the fields required by guardy policies.

### 2. Typed Arguments Pipeline

Add a first-class typed argument validation API.

Required behavior:

- Host code can compile an argument pipeline for `T` once and validate raw input into `T` through guardy.
- Raw validation always happens before decode/bind.
- The result includes the decoded value, sanitized raw payload when applicable, reports, output classification, and the final decision.
- Schema or shape metadata is accepted through a small provider interface. Guardy must not depend on a concrete schema generator.
- Decode failures and post-bind violations return retryable machine-readable decisions.
- Host code must not need to marshal a schema to a string, compile a separate text pipeline, then decode in a second local step.

Expected contract shape:

```go
type GuardedPayload[T any] struct {
    Value        T
    Raw          string
    SanitizedRaw string
    Reports      []Report
    Decision     Decision
    OutputKind   PayloadKind
}
```

The exact names may differ, but the contract must be one guardy-owned value object with typed payload plus policy decision.

### 3. Canonical Decision and Failure Contract

Create one canonical decision object for orchestration and host boundaries.

Required behavior:

- The decision object carries action, disposition, code, safe user message, retry feedback, payload kind, validator name, and severity.
- Host code can answer these questions without parsing strings:
  - should execution stop;
  - can the caller retry;
  - is this a system fault;
  - is the failure user-correctable;
  - what safe message can be shown externally.
- Guardy errors expose the decision through `errors.As`.
- Existing split errors may be replaced or made wrappers around the canonical failure type.
- Host code must never need to call a helper to re-derive disposition from a report after guardy has returned an error.

Expected contract shape:

```go
type Decision struct {
    Action          Action
    Disposition     FailureDisposition
    Code            string
    SafeMessage     string
    RetryFeedback   string
    PayloadKind     PayloadKind
    Validator       string
    Severity        Severity
    Retryable       bool
    Terminal        bool
    SystemFault     bool
    UserCorrectable bool
}

type PolicyFailure struct {
    Decision Decision
    Cause    error
}
```

The exact field names may differ, but the behavior must be equivalent.

### 4. Guarded Output Contract

Add a sealed output value for guarded model/application output.

Required behavior:

- Output guard returns a guardy-owned value object, not a plain string plus out-of-band kind flag.
- The value object includes payload kind, decision, reports, and provenance sufficient for host logs.
- For user-channel mode, guardy must only expose deliverable content when the payload is safe for the user channel.
- If output is internal or technical, guardy blocks or substitutes the configured fallback inside the output contract.
- Host transport code should only need to format the already-guarded value for its channel.

Expected contract shape:

```go
type GuardedOutput[T any] struct {
    Value      T
    Kind       PayloadKind
    Decision   Decision
    Reports    []Report
    Deliverable bool
}
```

The exact names may differ, but the output must be a single authoritative object from guardy.

### 5. Generic Integration Adapters

Provide adapter points, not host-specific adapters.

Required behavior:

- Adapter APIs are expressed as small guardy interfaces.
- Guardy can wrap any host function or tool-like call that accepts typed input and returns typed output.
- Adapters must not import or mention neighboring libraries.
- Examples must use minimal local sample types.

## Acceptance Criteria

1. Typed scope requirements are available in public API and covered by unit tests for success, missing scope, and missing-scope metadata.
2. A typed arguments pipeline validates raw input, decodes into a caller-owned type, returns `GuardedPayload[T]`, and exposes retryable decisions for invalid input without string parsing.
3. A canonical decision/failure contract is used by pipeline, decode, interceptors, stream, and output guard paths. `errors.As` can retrieve the decision from all guardy decision errors.
4. Guarded output API returns one authoritative value object. User-channel delivery does not require host code to re-classify or re-gate the payload.
5. Public docs and examples show guardy used next to generic host code without naming other libraries.
6. Legacy helpers that encourage hidden scope state, report mirroring, or plain string delivery are removed or clearly replaced as part of the clear break.
7. Tests follow Arrange-Act-Assert structure for new behavior.
8. `make test` and `make lint` pass.

## Release Guidance

Use `make release-break` for the expected implementation, because this task changes public contracts and intentionally allows a clear break.

Use `make release-patch` only if the final implementation is limited to documentation or additive helpers that do not change or remove existing public behavior.

## Issue Closeout Requirement

After implementation lands, close the GitHub issue.

The closing comment must include:

- a link to this task file;
- a concise summary of the new guardy contracts;
- what issue authors must now change in their code:
  - replace string-keyed policy scope plumbing with typed guardy scope requirements;
  - replace local mirrored action, disposition, payload, and report types with guardy's canonical decision contract;
  - replace raw validation plus separate local decode with guardy's typed arguments pipeline;
  - replace local retry/hard-fail derivation with `errors.As` into guardy's canonical policy failure;
  - replace plain output strings and delivery flags with guardy's guarded output value.

## Implementation Notes

Existing task14 already introduced the first version of scope, disposition, payload kind, and raw-first decode. This task should not duplicate that work mechanically. Treat task14 as the baseline and close the remaining integration gaps with one coherent public contract layer.

The design should be strict enough for production host code and small enough that guardy remains a universal library, not an application framework in disguise.
~~~~~~
