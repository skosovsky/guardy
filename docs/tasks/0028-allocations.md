---
id: 0028
title: "Снизить число аллокаций Pipeline.Run и JSON Bind"
status: done
priority: low
created: 2026-10-12
---

## Зачем

Чтобы не создавать лишние структуры при повторном вызове и привязке JSON.

## Что сделать

Снизить число аллокаций Pipeline.Run и JSON Bind. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [06b20d1](https://github.com/skosovsky/guardy/commit/06b20d14a7c7c18a77b178e3662f659128d3cde5).

## Заметки

Архив. Источник — `.cursor/tasks/performance-memory-2026-10-12.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

### Как повторить исходный замер

[Проверка фаз и замеры Pipeline и Bind](testdata/0028/audit_performance_test.go) и [контрольные замеры JSON](testdata/0028/audit_json_control_test.go) относятся к исходной ревизии до оптимизации. Для сравнения с историческими числами нужны Go 1.27.1, Darwin arm64 и прежние условия измерения. Запускайте из корня репозитория с полной историей, без параллельной нагрузки.

```sh
set -e
baseline=$(mktemp -d)
git -c commit.gpgSign=false -c tag.gpgSign=false -c push.gpgSign=false archive 0a99ffbd296c281b25da7a34acaeb3a029936f0a > "$baseline/source.tar"
tar -xf "$baseline/source.tar" -C "$baseline"
cp docs/tasks/testdata/0028/audit_*_test.go "$baseline/"
GOWORK=off go test -C "$baseline" -run '^TestAudit' -bench '^BenchmarkAudit' -benchmem -benchtime=100ms -count=3 .
```

В текущей версии постоянные проверки находятся в [pipeline_performance_test.go](../../pipeline_performance_test.go) и [internal/jsondoc/bind_performance_test.go](../../internal/jsondoc/bind_performance_test.go).

~~~~~~text
# Снизить временные allocations в guardy Pipeline.Run и JSON Bind

Статус: выполнено и принято 2026-10-12. Candidate `06b20d14a7c7c18a77b178e3662f659128d3cde5`: Reviewer A 26/26 = 100% APPROVE; Reviewer B APPROVE, найденных неисправленных ошибок нет. Scope только guardy и его модули; без consumer/dependency/release изменений.

## Цель задачи
Снизить стоимость повторных guardy-вызовов: избежать построения неиспользуемых фаз pipeline и временного дерева JSON при typed binding. Сохранить контракт безопасности, BYOT, наблюдаемость, изоляцию scope и поведение ошибок. Это оптимизация подтверждённых allocations, не заявление о memory leak.

## Подтверждённая исходная точка
Исследован HEAD `0a99ffbd296c281b25da7a34acaeb3a029936f0a`, чистый checkout. Исходники библиотеки не менялись; probes выполнялись в `git archive HEAD` `[временный путь]`. Darwin arm64, Apple M1 Max, GOMAXPROCS по benchmark suffix = 10, go.mod Go 1.27.1; фактическую версию см. environment.log. Cache `[временный путь]`, GOWORK=off. Все Go-команды сериализованы общим audit lock; внешняя нагрузка машины не контролировалась, latency не является SLA.

Evidence: `ai-libs/reviews/library-performance-2026-10-12/guardy/` (в соседнем ai-libs; исходники probes и raw logs сохранены). Benchmark выполняет assertions результата, construction вне таймера, три независимых sample. Таблица allocation одинакова во всех трёх samples (bytes JSON могут отличаться на несколько байт из-за runtime allocation accounting).

| Workload | allocs/op | B/op |
|---|---:|---:|
| Pipeline.Run, no policies | 4 | 128 |
| Pipeline.Run, 1 no-op policy | 6 | 176 |
| Pipeline.Run, 8 no-op policies | 13 | 512 |
| Pipeline.Run, 64 no-op policies | 69 | 3328 |
| jsondoc.Bind, []int 16 | 40 | 2217 |
| jsondoc.Bind, []int 256 | 294 | 21042 |
| jsondoc.Bind, []int 4096 | 4155 | ~475936 |
| jsondoc.Decode tree only, 4096 | 4124 | ~314193 |

### F1: конструкции фаз и policy adapters создаются на каждый Run
`pipeline.go:Run` безусловно создаёт sequential и policy phase contexts даже для пустых фаз. `buildPolicyChain` каждый раз выделяет slice и boxing adapter на каждый policy, включая путь без middleware. Наклон allocations на 1/8/64 policies подтверждён benchmark. Это временная память, а не удержание между запросами.

Оптимизировать пустые фазы и путь без middleware. Не кешировать request scope в общей pipeline. Для middleware действует явный CONTRACTS.md: scoped wrapper factory реконструируется на invocation и должен быть детерминирован. Изменять это обязательство нельзя под видом cache optimization.

### F2: typed JSON Bind строит и выбрасывает полное дерево
`internal/jsondoc/decode.go:Bind` сначала вызывает `Decode` (Token traversal, maps/slices/json.Number), выбрасывает результат и затем снова разбирает исходную строку в BYOT через encoding/json. `args.go` использует этот Bind. На массиве 4096 чисел из 4155 allocations около 4124 воспроизводятся отдельно в Decode tree (это диагностическое сравнение, не точное профилирование включённых стеков).

Устранить ненужную materialization для typed Bind и/или allocation per token с сохранением syntax contract. `TypedOnlyNotContractEquivalent` в probe — только контроль стоимости, НЕ допустимая замена: стандартный Decoder сам по себе не отвергает duplicate keys и trailing values. Один проход — возможный вариант реализации, а не требование ломать encoding/json compatibility.

## Что не подтверждено как дефект
- JSON schema компилируется при NewJSONSchemaValidator, а не на Validate. Не добавлять глобальный schema cache.
- Streaming уже имеет incremental scanner, bounded ring capacity и детерминированные work tests. Не отменять limits/representation checks ради скорости.
- InMemoryTokenVault документирован как request/session scoped, с lifetime у host. Накопление mappings в живой session не объявлено утечкой.
- Не доказана утечка goroutine или heap retention; B/op измеряет суммарные allocations, не retained heap.

## План и границы
1. Перенести воспроизводимые probes в библиотечные performance tests, поддержать AAA и измерять cold construction отдельно от warm invocation.
2. Оптимизировать F1, сохраняя scope-check-before-validation, callback ordering, middleware factories, phases in context, short circuit, cancellation, panic recovery, observer и completed evidence.
3. Оптимизировать F2, сохраняя duplicate keys (включая escaped-key collision), ровно одно значение, malformed JSON, числа без потери точности, null/scalars, глубину и typed/custom UnmarshalJSON semantics. При неверном syntax не вызывать custom binding callbacks раньше прежней границы допуска.
4. Прогнать root race/contracts и затронутые jsonschema/jsonredact/build modules; streaming deterministic bounds обязателен как regression guard. Доказать scoped reuse с разными concurrent requests.
5. Повторить baseline/candidate на одинаковом toolchain, hardware, GOMAXPROCS, serial runs, count >= 3 (для оценки timing >= 5 и benchstat). Сохранить raw outputs и exact candidate SHA.

## Приёмка
- F1: в same-run сравнении allocs/op пустого Run строго ниже 4, а 64-policy no-middleware ниже 69; B/op не выше baseline на 0/1/8/64. Показать удаление per-rule adapter allocations структурным тестом/профилем. Не обещать абсолютный latency SLA.
- F2: Bind на 256/4096 чисел имеет строго меньше allocations и B/op исходных 294/~21042 и 4155/~475936; malformed/duplicate/escaped keys/deep nesting/custom typed binding regression tests проходят. Добавить object/mixed/nested payloads; не переносить затраты в неограниченный cache или retained buffers.
- На смежных валидных/ошибочных workload нет подтверждённой статистически значимой деградации; при спорном timing увеличить samples, не ослаблять safety checks.
- Root и затронутые модули проходят `go test -race ./...`; корректность stream work/capacity, cancellation и isolation сохранена.
- Эти thresholds — минимальные критерии уменьшения измеренного overhead, а не прогноз достижимого production throughput; более строгие budgets согласовываются по candidate evidence.
- Два независимых субагента проверяют один и тот же final candidate SHA. Reviewer A: полнота каждого пункта, evidence и итог **100%**. Reviewer B: ошибки/регрессии, safety contracts, races и memory lifetime; **нет найденных неисправленных ошибок**. Это результат ревью, не математическая гарантия отсутствия багов. После правок оба повторяют приёмку relevant diff; findings не скрываются процентом.

## Результаты проверки исходной точки
- `baseline.log`: PASS, benchmarks count=3 и TestAuditPolicyPhasesAndScope.
- `decode-controls.log`: PASS, повторный независимый запуск controls count=3.
- `root-race.log`: PASS для root/ext/guardytest/internal/jsondoc, включая существующие stream work/capacity tests.
- `jsonschema-race.log`: PASS. Другие nested modules в этом исследовании отдельно не запускались; они перечислены в приёмке будущей реализации.

## Команды воспроизведения
После `git archive <SHA>` скопировать `audit_performance_test.go` и `audit_json_control_test.go` из evidence в root isolated checkout.

```sh
python3 [временный путь] go test -C [временный путь] -run TestAudit -bench '^BenchmarkAudit' -benchmem -benchtime=100ms -count=3
python3 [временный путь] go test -C [временный путь] -run '^$' -bench '^BenchmarkAuditDecodeControls' -benchmem -benchtime=100ms -count=3
python3 [временный путь] go test -C [временный путь] -race ./...
python3 [временный путь] go test -C [временный путь] -race ./...
```


## Локальный пакет доказательств и правила завершения

Самодостаточный пакет исходного аудита расположен рядом с задачей: `.cursor/tasks/evidence/performance-memory-2026-10-12/` от корня этой библиотеки. Он содержит probes, raw logs и описание исследования; упоминания `ai-libs` и `/tmp` выше обозначают исходное место аудита, а не обязательные зависимости будущих проверок. Репозиторий библиотеки является единственным scope реализации.

Для воспроизведения создать изолированный checkout указанного baseline SHA, перенести probe-файлы в пакеты, указанные в report/README, и выполнить сохранённые команды с `GOWORK=off` и writable `GOCACHE`. Сохранённый `audit-run.py` сериализует Go-процессы, если воспроизводятся несколько аудитов: вызвать `python3 <путь-к-evidence>/audit-run.py go test ...` из нужного пакета/модуля. Установки cache/lock сами по себе не влияют на контракты библиотеки. Benchmark запускать отдельно от компиляции/race/другой тяжёлой нагрузки. Если baseline требует свою Go toolchain, сохранить её для candidate comparison.

Исходные characterization tests намеренно фиксируют старую неэффективность/retention. Их PASS подтверждает finding, а не завершение задачи; после исправления создать regression assertions на целевой контракт, не сохранять ожидание старого дефекта. Перенести постоянные regression tests/benchmarks в обычные test packages библиотеки. Не переносить затраты measured invocation в fixture setup ради gate.

Для окончательной приёмки заранее зафиксировать атомарный список обязательных требований. Reviewer A считает `100 × PASS / total`; FAIL, NOT RUN и частичные результаты не засчитываются. Reviewer B независимо ищет correctness/concurrency/compatibility ошибки и контрпримеры. DONE требует 100%/APPROVE A, APPROVE B без найденных неисправленных ошибок, все обязательные gates/checks PASS на одном final commit/tree. Новые изменения после verdict требуют повторной проверки затронутых требований обоими. Не менять знаменатель/пороги задним числом ради приёмки. Указать ограничения проверки: отсутствие найденных ошибок не является абсолютной гарантией.

Эта постановка не разрешает публикацию релиза, обновление consumer pins, изменения соседних библиотек или ослабление защит ради производительности. На момент исходной постановки результатом были исследование и задача; выполнение и приёмка описаны ниже.

## Goal

```text
Выполни .cursor/tasks/performance-memory-2026-10-12.md. Доведи до приёмки двумя независимыми субагентами: полнота 100%, отсутствие найденных неисправленных ошибок.
```

## Выполнение и приёмка

Задача выполнена на candidate `06b20d14a7c7c18a77b178e3662f659128d3cde5`, ветка `codex/performance-memory-2026-10-12`. Два независимых reviewer subagents приняли один SHA: A — 26/26 = 100% APPROVE, B — APPROVE без найденных неисправленных ошибок. Все обязательные race gates повторены на exact SHA; strict fuzz и lint PASS.

Полный результат, raw outputs, замеры count10/ABBA20, frozen checklist, история исправлений, SHA-bound verification и verdicts сохранены в `.cursor/tasks/evidence/performance-memory-2026-10-12/implementation/`; итог — `acceptance.md`. Основные allocation results: Run0 4→2, Run64 69→3, Bind256 294→21, Bind4096 4155→32. Пороги bytes соблюдены; подтверждённой статистически значимой деградации в проверенных adjacent workloads нет. Обнаруженные регрессии исправлены и повторно проверены обоими ревьюерами. Исходные thresholds и denominator не ослаблялись.

Локальные sidecars с SHA и verdicts сохраняют неизменным принятый candidate commit. Конечное ревью не является абсолютной гарантией отсутствия неизвестных ошибок; latency SLA и memory leak не заявляются.
~~~~~~
